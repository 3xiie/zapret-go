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

const privilegeHint = "Administrator required"
const checkLabel = "Check all profiles without starting"
const elevationMessage = "Open a terminal as Administrator and run zapret.cmd"

func init() {
	russian[stopInstalledHint] = `Сначала остановите установленную копию: "%ProgramFiles%\zapret-go\zapret.cmd" stop`
	commands = append(commands, diagnostic{"dns-check", "HOSTS: Check services"}, diagnostic{"dns-clear", "HOSTS: Remove zapret-go entries (Administrator)"})
}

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
			return nil, errors.New(tr("Another operation is in progress"))
		}
		return nil, err
	}
	return f, nil
}

func (m *model) authorize() tea.Cmd {
	if !windows.GetCurrentProcessToken().IsElevated() {
		m.notice = tr(elevationMessage)
		m.stage = setup
		return nil
	}
	return m.start()
}

func preflight(_ context.Context, _ controller) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New(tr(elevationMessage))
	}
	if installedProcessInfo() != "" {
		return errors.New(tr(stopInstalledHint))
	}
	return checkRuntime()
}

const stopInstalledHint = `Stop the installed copy first: "%ProgramFiles%\zapret-go\zapret.cmd" stop`

func checkRuntime() error {
	for _, name := range []string{"winws2.exe", "cygwin1.dll", "WinDivert.dll", "WinDivert64.sys"} {
		info, err := os.Stat(filepath.Join("bin", name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf(tr("Check bin/%s or rerun install.ps1"), name)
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
	loadLanguage()
	if len(os.Args) < 2 || os.Args[1] == "test" || os.Args[1] == "tui" {
		return false, nil
	}
	name := os.Args[1]
	switch name {
	case "dns-check", "dns-apply", "dns-clear", "autostart":
		if len(os.Args) != 2 {
			return true, fmt.Errorf(tr("Unknown command: %s"), strings.Join(os.Args[1:], " "))
		}
		if name != "dns-check" && !windows.GetCurrentProcessToken().IsElevated() {
			return true, errors.New(tr(elevationMessage))
		}
		if name != "autostart" {
			return true, dnsCLI(name, nil)
		}
	}
	result := windowsCommand(name)
	if result.body != "" {
		fmt.Println(result.body)
	}
	return true, result.err
}

func (m *model) platformCommand(name string) tea.Cmd {
	if name == "dns-save" || name == "dns-clear" {
		ips := m.checkedHosts
		return tea.Batch(m.spin.Tick, func() tea.Msg {
			if !windows.GetCurrentProcessToken().IsElevated() {
				return output{err: errors.New(tr(elevationMessage))}
			}
			body, err := editDNSHosts(systemHostsPath(), ips, name == "dns-clear")
			return output{body, err}
		})
	}
	return tea.Batch(m.spin.Tick, func() tea.Msg { return windowsCommand(name) })
}

func windowsCommand(name string) output {
	d := localDaemon{}
	if name == "status" || name == "diag" {
		state := tr("stopped")
		if info := processInfo(); info != "" {
			state = tr("running · ") + info
		}
		text := engineLabel() + " · " + state
		if name == "status" {
			return output{body: text}
		}
		text += fmt.Sprintf(tr("\nAdministrator privileges: %s"), tr(map[bool]string{true: "yes", false: "no"}[windows.GetCurrentProcessToken().IsElevated()]))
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
	case "autostart":
		if !windows.GetCurrentProcessToken().IsElevated() {
			return output{err: errors.New(tr(elevationMessage))}
		}
		dir, err := windows.GetSystemDirectory()
		if err != nil {
			return output{err: err}
		}
		cmd := exec.Command(filepath.Join(dir, `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-File", `scripts\autostart.ps1`)
		data, err := cmd.CombinedOutput()
		return output{string(data), err}
	case "check":
		if err := checkRuntime(); err != nil {
			return output{err: err}
		}
		if err := windowsCheck(); err != nil {
			return output{err: err}
		}
		return output{body: tr("Profiles checked without starting WinDivert")}
	case "ipset", "hosts":
		return windowsUpdate(name)
	case "start", "stop", "restart", "recover":
		if installedProcessInfo() != "" {
			return output{err: errors.New(tr(stopInstalledHint))}
		}
		if !windows.GetCurrentProcessToken().IsElevated() {
			return output{err: errors.New(tr(elevationMessage))}
		}
		if err := d.run(name); err != nil {
			return output{err: err}
		}
		return windowsCommand("status")
	default:
		return output{err: fmt.Errorf(tr("Unknown command: %s"), name)}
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
		return output{err: errors.New(tr("Received an empty list"))}
	}
	if name == "ipset" {
		data, err := os.ReadFile(tmp.Name())
		if err != nil {
			return output{err: err}
		}
		if err = validateIPSet(string(data)); err != nil {
			return output{err: err}
		}
	}
	if err = os.Rename(tmp.Name(), target); err != nil {
		return output{err: err}
	}
	return output{body: tr("Saved: ") + target}
}
