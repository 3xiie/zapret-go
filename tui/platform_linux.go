package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
)

const platformName = "Linux"
const privilegeHint = "sudo required"
const checkLabel = "Check profile without starting"

func platformCLI() (bool, error) { loadLanguage(); return false, nil }
func (localDaemon) running() bool {
	data, err := os.ReadFile(".state/nfqws2.pid")
	if err != nil {
		return false
	}
	var pid int
	if _, err = fmt.Sscan(string(data), &pid); err != nil || pid <= 0 {
		return false
	}
	name, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	return strings.TrimSpace(string(name)) == "nfqws2"
}
func (localDaemon) run(args ...string) error {
	argv := append([]string{"./scripts/daemon.sh"}, args...)
	if os.Geteuid() != 0 {
		argv = append([]string{"sudo", "-n"}, argv...)
	}
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w — %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

func lockProject() (*os.File, error) {
	f, err := os.Open(".")
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New(tr("Another operation is in progress"))
	}
	return f, nil
}
func processInfo() string {
	data, err := os.ReadFile(".state/nfqws2.pid")
	if err != nil {
		return ""
	}
	var pid int
	if _, err = fmt.Sscan(string(data), &pid); err != nil || pid < 1 {
		return ""
	}
	info := fmt.Sprintf("PID %d", pid)
	if stat, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err == nil {
		info += " · " + time.Since(stat.ModTime()).Round(time.Second).String()
	}
	if mem, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid)); err == nil {
		var total, rss int64
		if _, err = fmt.Sscan(string(mem), &total, &rss); err == nil {
			info += fmt.Sprintf(tr(" · %.1f MiB"), float64(rss)*float64(os.Getpagesize())/(1<<20))
		}
	}
	return info
}
func engineLabel() string {
	fw := "auto"
	if data, err := os.ReadFile(".state/applied.fwtype"); err == nil {
		fw = clean(strings.TrimSpace(string(data)))
	}
	return "nfqws2 · " + fw
}
func preflight(ctx context.Context, d controller) error {
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "zapret-linux.service").Run() == nil {
		return errors.New(tr("Stop zapret-linux.service first"))
	}
	if _, err := os.Stat(".state/applied.fwtype"); err == nil && !d.running() {
		return errors.New(tr("Orphaned rules: sudo ./zapret.sh stop"))
	}
	return nil
}
func (m *model) platformCommand(name string) tea.Cmd {
	if name == "start" || name == "stop" || name == "restart" || name == "recover" {
		args := []string{"./zapret.sh", name}
		if os.Geteuid() != 0 {
			args = append([]string{"sudo"}, args...)
		}
		c := exec.Command(args[0], args[1:]...)
		var buf bytes.Buffer
		c.Stdout = &buf
		c.Stderr = &buf
		return tea.ExecProcess(c, func(err error) tea.Msg { return output{buf.String(), err} })
	}
	return tea.Batch(m.spin.Tick, func() tea.Msg {
		out, err := exec.Command("./zapret.sh", name).CombinedOutput()
		return output{string(out), err}
	})
}
func (m *model) authorize() tea.Cmd {
	if os.Geteuid() == 0 {
		return m.start()
	}
	m.busy = true
	return tea.ExecProcess(exec.Command("sudo", "-v"), func(err error) tea.Msg { return authorized{err} })
}
