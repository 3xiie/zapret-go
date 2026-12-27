package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	winExe      = `bin\winws2.exe`
	winPID      = ".state/winws2.pid"
	winLog      = ".state/winws2.log"
	winActive   = ".state/active.env"
	winBackup   = ".state/pre-test.env"
	winInactive = ".state/pre-test.stopped"
)

type winIdentity struct {
	PID     uint32
	Created int64
}

func inspectWinProcess(h windows.Handle, root string) (winIdentity, error) {
	pid, err := windows.GetProcessId(h)
	if err != nil {
		return winIdentity{}, err
	}
	var created, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exit, &kernel, &user); err != nil {
		return winIdentity{}, err
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return winIdentity{}, err
	}
	want, err := filepath.Abs(filepath.Join(root, winExe))
	if err != nil {
		return winIdentity{}, err
	}
	if !strings.EqualFold(windows.UTF16ToString(buf[:n]), want) {
		return winIdentity{}, fmt.Errorf(tr("PID %d belongs to another program"), pid)
	}
	return winIdentity{PID: pid, Created: created.Nanoseconds()}, nil
}

// A stale PID may have been reused. Keep the verified handle open through termination.
func openWinProcess(root string, access uint32) (windows.Handle, winIdentity, error) {
	var id winIdentity
	data, err := os.ReadFile(filepath.Join(root, winPID))
	if os.IsNotExist(err) {
		return 0, id, nil
	}
	if err != nil {
		return 0, id, err
	}
	if json.Unmarshal(data, &id) != nil || id.PID == 0 || id.Created <= 0 {
		return 0, winIdentity{}, fmt.Errorf(tr("Corrupt file: %s"), winPID)
	}
	h, err := windows.OpenProcess(access|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, id.PID)
	if err == windows.ERROR_INVALID_PARAMETER {
		return 0, id, nil
	}
	if err != nil {
		return 0, id, err
	}
	status, err := windows.WaitForSingleObject(h, 0)
	if err == nil && status == uint32(windows.WAIT_TIMEOUT) {
		var actual winIdentity
		actual, err = inspectWinProcess(h, root)
		if err == nil && actual == id {
			return h, id, nil
		}
		if err == nil {
			err = fmt.Errorf(tr("PID %d is already in use by another process"), id.PID)
		}
	}
	windows.CloseHandle(h)
	return 0, id, err
}

func (localDaemon) running() bool {
	return processInfo() != ""
}

func winProcessInfo(root string) string {
	h, id, _ := openWinProcess(root, 0)
	if h == 0 {
		return ""
	}
	windows.CloseHandle(h)
	return fmt.Sprintf("PID %d · %s", id.PID, time.Since(time.Unix(0, id.Created)).Round(time.Second))
}

func installedProcessInfo() string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return ""
	}
	root := filepath.Join(dir, "zapret-go")
	if cwd, err := os.Getwd(); err != nil || strings.EqualFold(cwd, root) {
		return ""
	}
	if info := winProcessInfo(root); info != "" {
		return "zapret-go · " + info + " · " + root
	}
	return ""
}

func processInfo() string {
	if info := winProcessInfo(""); info != "" {
		return info
	}
	return installedProcessInfo()
}

func rejectForeignWinws(allowed uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if entry.ProcessID != allowed && strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "winws2.exe") {
			return fmt.Errorf(tr("Another winws2.exe is running (PID %d)"), entry.ProcessID)
		}
	}
	if err == windows.ERROR_NO_MORE_FILES {
		return nil
	}
	return err
}

func writeWinState(name string, data []byte) error {
	f, err := os.CreateTemp(".state", "daemon-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

func removeWinState(name string) error {
	err := os.Remove(name)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func startWinProcess(config string) error {
	data, err := os.ReadFile(config)
	if config == "config.env" && os.IsNotExist(err) {
		data, err = os.ReadFile("config.default.env")
	}
	if err != nil {
		return err
	}
	args, err := windowsArgs(data)
	if err != nil {
		return err
	}
	exe, err := filepath.Abs(winExe)
	if err != nil {
		return err
	}
	if err = removeWinState(winLog); err != nil {
		return err
	}
	log, err := os.OpenFile(winLog, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, exe, append(args, "--dry-run")...)
	check.Dir, check.Stdout, check.Stderr = filepath.Dir(exe), log, log
	check.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err = check.Run(); err != nil {
		return fmt.Errorf(tr("winws2 --dry-run: %w (see %s)"), err, winLog)
	}
	if err = writeWinState(winActive, data); err != nil {
		return err
	}
	if err = rejectForeignWinws(0); err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = check.Dir, log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer cmd.Process.Release()
	// Roll back only our original child handle if publishing its identity fails.
	var startup error
	err = cmd.Process.WithHandle(func(raw uintptr) {
		h := windows.Handle(raw)
		startup = registerWinProcess(h)
		if startup != nil {
			startup = errors.Join(startup, stopWinProcess(h))
		}
	})
	return errors.Join(err, startup)
}

func registerWinProcess(h windows.Handle) error {
	id, err := inspectWinProcess(h, "")
	if err != nil {
		return err
	}
	record, err := json.Marshal(id)
	if err != nil {
		return err
	}
	if err = writeWinState(winPID, record); err != nil {
		return err
	}
	status, err := windows.WaitForSingleObject(h, 300)
	if err != nil {
		return err
	}
	if status != uint32(windows.WAIT_TIMEOUT) {
		return fmt.Errorf(tr("winws2 exited; see %s"), winLog)
	}
	return rejectForeignWinws(id.PID)
}

func stopWinProcess(h windows.Handle) error {
	if h != 0 {
		if err := windows.TerminateProcess(h, 1); err != nil {
			// The child may have already exited during the startup check.
			if status, waitErr := windows.WaitForSingleObject(h, 0); waitErr != nil || status != windows.WAIT_OBJECT_0 {
				return err
			}
		}
		status, err := windows.WaitForSingleObject(h, 5000)
		if err != nil {
			return err
		}
		if status != windows.WAIT_OBJECT_0 {
			return errors.New(tr("winws2 did not stop"))
		}
	}
	return removeWinState(winPID)
}

// The caller holds lockProject for the whole operation or trial.
func (localDaemon) run(args ...string) error {
	if len(args) == 0 || (args[0] == "test-start" && (len(args) != 2 || args[1] == "")) || (args[0] != "test-start" && len(args) != 1) {
		return errors.New(tr("Invalid winws2 command arguments"))
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	member, err := windows.Token(0).IsMember(admins)
	if err != nil {
		return err
	}
	if !member || !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New(tr(elevationMessage))
	}
	if err := os.MkdirAll(".state", 0700); err != nil {
		return err
	}
	var backup, inactive bool
	for _, path := range []string{".state", winPID, winActive, winBackup, winInactive, winLog} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) && path != ".state" {
			continue
		}
		if err != nil {
			return err
		}
		if info.Sys().(*syscall.Win32FileAttributeData).FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (path != ".state" && !info.Mode().IsRegular()) {
			return fmt.Errorf(tr("Unsafe path: %s"), path)
		}
		switch path {
		case winBackup:
			backup = true
		case winInactive:
			inactive = true
		}
	}
	h, id, err := openWinProcess("", windows.PROCESS_TERMINATE)
	// After a reboot the saved PID may already belong to another program.
	// Only start fresh if there is no engine, and never terminate a reused PID.
	if err != nil && args[0] == "start" && id.PID != 0 && id.Created > 0 && rejectForeignWinws(0) == nil {
		err = nil
	}
	if err != nil {
		return err
	}
	if h != 0 {
		defer windows.CloseHandle(h)
	} else {
		id.PID = 0
	}
	if err = rejectForeignWinws(id.PID); err != nil {
		return err
	}
	pending := backup || inactive
	switch args[0] {
	case "start", "restart":
		if pending {
			return errors.New(tr("Restore the previous state after testing first"))
		}
		if args[0] == "start" && h != 0 {
			return nil
		}
		if err = stopWinProcess(h); err != nil {
			return err
		}
		return startWinProcess("config.env")
	case "stop":
		return stopWinProcess(h)
	case "test-backup":
		if pending || h == 0 {
			return errors.New(tr("State changed"))
		}
		data, err := os.ReadFile(winActive)
		if err != nil {
			return err
		}
		return writeWinState(winBackup, data)
	case "test-inactive":
		if pending || h != 0 {
			return errors.New(tr("State changed"))
		}
		return writeWinState(winInactive, nil)
	case "test-stop", "test-start", "test-restore", "test-finish", "recover":
		if !pending {
			return errors.New(tr("No active test"))
		}
	default:
		return fmt.Errorf(tr("Unknown command: %s"), args[0])
	}
	switch args[0] {
	case "test-stop":
		return stopWinProcess(h)
	case "recover":
		if err = stopWinProcess(h); err != nil {
			return err
		}
	default:
		if h != 0 {
			return errors.New(tr("winws2 is still running"))
		}
	}
	if args[0] == "test-start" {
		return startWinProcess(args[1])
	}
	if args[0] == "test-restore" && !backup || args[0] == "test-finish" && backup {
		return errors.New(tr("Invalid test state"))
	}
	if backup {
		if err = startWinProcess(winBackup); err != nil {
			return err
		}
		if err = os.Remove(winBackup); err != nil {
			return err
		}
	}
	return removeWinState(winInactive)
}
