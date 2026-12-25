package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/windows"
)

const platformName = "Windows"
const privilegeHint = "нужны права администратора"
const checkLabel = "Проверить все профили без запуска"
const elevationMessage = "Откройте терминал от имени администратора и запустите zapret.cmd"

func engineLabel() string { return "winws2 · WinDivert" }

func lockProject() (*os.File, error) {
	if err := os.MkdirAll(".state", 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(".state/project.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if err != nil {
		f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errors.New("выполняется другая операция")
		}
		return nil, err
	}
	return f, nil
}

func (m *model) authorize() tea.Cmd {
	if !windows.GetCurrentProcessToken().IsElevated() {
		m.notice = elevationMessage
		m.stage = setup
		return nil
	}
	return m.start()
}

func preflight(_ context.Context, _ controller) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New(elevationMessage)
	}
	return checkRuntime()
}

func checkRuntime() error {
	for _, name := range []string{"winws2.exe", "cygwin1.dll", "WinDivert.dll", "WinDivert64.sys"} {
		info, err := os.Stat(filepath.Join("bin", name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("проверьте bin/%s или повторите install.ps1", name)
		}
	}
	return nil
}

func platformCLI() (bool, error) {
	// Elevated launches must use the executable's checkout, regardless of the caller's CWD.
	exe, err := os.Executable()
	if err != nil {
		return true, err
	}
	if err = os.Chdir(filepath.Dir(filepath.Dir(exe))); err != nil {
		return true, err
	}
	if len(os.Args) < 2 || os.Args[1] == "test" || os.Args[1] == "tui" {
		return false, nil
	}
	result := windowsCommand(os.Args[1])
	if result.body != "" {
		fmt.Println(result.body)
	}
	return true, result.err
}

func (m *model) platformCommand(name string) tea.Cmd {
	return tea.Batch(m.spin.Tick, func() tea.Msg { return windowsCommand(name) })
}

func windowsCommand(name string) output {
	d := localDaemon{}
	if name == "status" || name == "diag" {
		state := "остановлен"
		if d.running() {
			state = "работает · " + processInfo()
		}
		text := engineLabel() + " · " + state
		if name == "status" {
			return output{body: text}
		}
		text += fmt.Sprintf("\nПрава администратора: %t", windows.GetCurrentProcessToken().IsElevated())
		for _, tool := range []string{"curl.exe", "ping.exe"} {
			p, err := exec.LookPath(tool)
			if err != nil {
				p = err.Error()
			}
			text += "\n" + tool + ": " + p
		}
		return output{text, checkRuntime()}
	}
	lock, err := lockProject()
	if err != nil {
		return output{err: err}
	}
	defer lock.Close()
	switch name {
	case "check":
		if err := checkRuntime(); err != nil {
			return output{err: err}
		}
		if err := windowsCheck(); err != nil {
			return output{err: err}
		}
		return output{body: "Профили проверены без запуска WinDivert"}
	case "ipset", "hosts":
		return windowsUpdate(name)
	case "start", "stop", "restart", "recover":
		if !windows.GetCurrentProcessToken().IsElevated() {
			return output{err: errors.New(elevationMessage)}
		}
		if err := d.run(name); err != nil {
			return output{err: err}
		}
		return windowsCommand("status")
	default:
		return output{err: fmt.Errorf("неизвестная команда: %s", name)}
	}
}

func windowsUpdate(name string) output {
	const base = "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/refs/heads/main/.service/"
	remote, target := "hosts", filepath.Join(".state", "hosts.remote")
	if name == "ipset" {
		remote, target = "ipset-service.txt", filepath.Join("lists", "ipset-all.txt")
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+".tmp.*")
	if err != nil {
		return output{err: err}
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Close(); err != nil {
		return output{err: err}
	}
	msg, err := exec.Command("curl.exe", "-q", "-fsS", "--max-time", "45", "--max-filesize", "16777216", "-o", tmp.Name(), base+remote).CombinedOutput()
	if err != nil {
		return output{strings.TrimSpace(string(msg)), err}
	}
	info, err := os.Stat(tmp.Name())
	if err != nil {
		return output{err: err}
	}
	if info.Size() == 0 {
		return output{err: errors.New("получен пустой список")}
	}
	if err = os.Rename(tmp.Name(), target); err != nil {
		return output{err: err}
	}
	return output{body: "Сохранено: " + target}
}
