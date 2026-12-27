package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
)

const privilegeHint = "sudo required"
const checkLabel = "Check profile without starting"

func init() {
	commands = append(commands, diagnostic{"dns-check", "HOSTS: Check services"}, diagnostic{"dns-clear", "HOSTS: Remove zapret-go entries (sudo)"})
}

func platformCLI() (bool, error) {
	loadLanguage()
	if len(os.Args) != 2 {
		return false, nil
	}
	action := os.Args[1]
	switch action {
	case "dns-check", "dns-apply", "dns-clear", "dns-save":
	default:
		return false, nil
	}
	if action != "dns-check" && os.Geteuid() != 0 {
		return true, errors.New(tr(privilegeHint))
	}
	var ips map[string]string
	if action == "dns-save" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 16385))
		if err != nil || len(data) > 16384 || json.Unmarshal(data, &ips) != nil {
			return true, errors.New(tr("Invalid hosts entry"))
		}
	} else if action != "dns-clear" {
		fmt.Println(tr("Checking HTTPS · Roblox: Quad9 only"))
		var report string
		ips, report = checkDNS()
		fmt.Print(report)
		if len(ips) == 0 {
			return true, errors.New(tr("No verified addresses; hosts unchanged"))
		}
		if action == "dns-check" {
			return true, nil
		}
	}
	report, err := editDNSHosts("/etc/hosts", ips, action == "dns-clear")
	fmt.Println(report)
	return true, err
}
const serviceState = "/opt/zapret-linux/.state"

func (localDaemon) running() bool {
	return daemonPID(".state") != 0 || daemonPID(serviceState) != 0
}

func daemonPID(dir string) int {
	data, err := os.ReadFile(filepath.Join(dir, "nfqws2.pid"))
	if err != nil {
		return 0
	}
	var pid int
	if _, err = fmt.Sscan(string(data), &pid); err != nil || pid <= 0 {
		return 0
	}
	start, markerErr := os.ReadFile(filepath.Join(dir, "nfqws2.start"))
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	if markerErr != nil || strings.TrimSpace(string(start)) == "" {
		if dir != ".state" {
			return 0
		}
		exe, exeErr := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if exeErr != nil {
			cmdline, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
			if readErr == nil {
				exe = strings.Split(string(cmdline), "\x00")[0]
				exeErr = nil
			}
		}
		want, wantErr := filepath.EvalSymlinks(filepath.Join("bin", "nfqws2"))
		if exeErr != nil || wantErr != nil || exe != want {
			return 0
		}
	} else {
		fields := strings.Fields(string(stat[strings.LastIndex(string(stat), ")")+1:]))
		if len(fields) < 20 || fields[19] != strings.TrimSpace(string(start)) {
			return 0
		}
	}
	name, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if strings.TrimSpace(string(name)) != "nfqws2" {
		return 0
	}
	return pid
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
	pid := daemonPID(serviceState)
	prefix := "systemd · "
	if pid == 0 {
		pid = daemonPID(".state")
		prefix = ""
	}
	if pid == 0 {
		return ""
	}
	info := fmt.Sprintf("%sPID %d", prefix, pid)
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
	dir := ".state"
	if daemonPID(serviceState) != 0 {
		dir = serviceState
	}
	if data, err := os.ReadFile(filepath.Join(dir, "applied.fwtype")); err == nil {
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
	if name == "dns-check" {
		return tea.Batch(m.spin.Tick, func() tea.Msg {
			ips, report := checkDNS()
			return hostsChecked{ips, report}
		})
	}
	if name == "start" || name == "stop" || name == "restart" || name == "recover" || name == "dns-save" || name == "dns-clear" {
		args := []string{"./zapret.sh", name}
		if name == "dns-save" {
			args[0] = "./bin/zapret-tui"
		}
		if os.Geteuid() != 0 {
			args = append([]string{"sudo"}, args...)
		}
		c := exec.Command(args[0], args[1:]...)
		var buf bytes.Buffer
		c.Stdout = &buf
		if name == "dns-save" {
			data, _ := json.Marshal(m.checkedHosts)
			c.Stdin = bytes.NewReader(data)
		}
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
