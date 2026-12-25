package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type result struct {
	name string
	counts
	failed bool
}

func (r result) percent() int { return 100 * r.score() / max(1, r.total[0]+r.total[1]+r.total[2]) }
func rank(rows []result) {
	slices.SortStableFunc(rows, func(a, b result) int {
		if a.failed != b.failed {
			if a.failed {
				return 1
			}
			return -1
		}
		if a.score() != b.score() {
			return b.score() - a.score()
		}
		return b.ok[3] - a.ok[3]
	})
}

type progress struct {
	baseline    counts
	measured    bool
	rows        []result
	done, total int
	phase, path string
}
type controller interface {
	run(...string) error
	running() bool
}
type localDaemon struct{}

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

type trial struct {
	baseline bool
	profiles []string
	dpi      bool
	daemon   controller
	notify   func(progress)
	measure  func(context.Context, endpoint, []byte) observation
}

func lockProject() (*os.File, error) {
	f, err := os.Open(".")
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("выполняется другая операция")
	}
	return f, nil
}
func interrupted() bool {
	for _, name := range []string{".state/pre-test.env", ".state/pre-test.stopped"} {
		if _, err := os.Stat(name); err == nil {
			return true
		}
	}
	return false
}
func recoveryAvailable() bool {
	if !interrupted() {
		return false
	}
	f, err := lockProject()
	if err != nil {
		return false
	}
	f.Close()
	return true
}
func (t trial) run(ctx context.Context) error {
	tools := []string{"curl"}
	if !t.dpi {
		tools = append(tools, "ping")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			return err
		}
	}
	list, err := targets(ctx, t.dpi)
	if err != nil {
		return err
	}
	if err = os.MkdirAll("test results", 0700); err != nil {
		return err
	}
	lock, err := lockProject()
	if err != nil {
		return err
	}
	defer lock.Close()
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "zapret-linux.service").Run() == nil {
		return errors.New("сначала остановите zapret-linux.service")
	}
	if interrupted() {
		return errors.New("прерванный тест: Обзор → Восстановить состояние")
	}
	if _, err = os.Stat(".state/applied.fwtype"); err == nil && !t.daemon.running() {
		return errors.New("остались правила без процесса: sudo ./zapret.sh stop")
	}
	base, err := os.ReadFile("config.env")
	if os.IsNotExist(err) {
		base, err = os.ReadFile("config.default.env")
	}
	if err != nil {
		return err
	}
	path := "test results/" + time.Now().Format("2006-01-02_15-04-05.000000") + ".txt"
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	err = t.compare(ctx, list, string(base), path, w)
	if err != nil {
		fmt.Fprintln(w, "Прервано:", err)
	}
	return errors.Join(err, w.Flush())
}

func (t trial) compare(ctx context.Context, list []endpoint, base, path string, w *bufio.Writer) (err error) {
	tmp, err := os.MkdirTemp("", "zapret-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	config := filepath.Join(tmp, "trial.env")
	var payload []byte
	mode := "HTTP + ping"
	if t.dpi {
		payload = make([]byte, 65536)
		rand.Read(payload)
		mode = "DPI · IPSet=any"
	}
	fmt.Fprintf(w, "%s | %s | узлов: %d\n", time.Now().Format(time.DateTime), mode, len(list))
	p := progress{total: len(t.profiles) * len(list), path: path}
	if t.baseline {
		p.total += len(list)
	}
	send := func(phase string) {
		snapshot := p
		snapshot.rows = slices.Clone(p.rows)
		snapshot.phase = phase
		t.notify(snapshot)
	}
	d := t.daemon
	restore := d.running()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if restore {
		if err = d.run("test-backup"); err != nil {
			return err
		}
	} else if err = d.run("test-inactive"); err != nil {
		return err
	}
	defer func() {
		send("Восстанавливаем состояние…")
		e := d.run("test-stop")
		if e == nil && restore {
			e = d.run("test-restore")
		} else if e == nil {
			e = d.run("test-finish")
		}
		if e == nil && d.running() != restore {
			e = errors.New("состояние процесса изменилось")
		}
		if e != nil {
			err = errors.Join(err, fmt.Errorf("ошибка восстановления: %w", e))
			return
		}
		fmt.Fprintln(w, "Исходное состояние восстановлено.")
	}()
	if t.baseline {
		send("Останавливаем zapret для сравнения…")
		if err = d.run("test-stop"); err != nil {
			return err
		}
		if d.running() {
			return errors.New("не удалось остановить zapret")
		}
		fmt.Fprintln(w, "\nКонтрольный замер без zapret")
		for obs := range t.probes(ctx, list, payload) {
			if ctx.Err() != nil {
				continue
			}
			p.baseline.add(obs.counts)
			p.done++
			fmt.Fprintln(w, obs.line)
			send("Без zapret · контрольный замер")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.running() {
			return errors.New("во время контрольного замера запустился zapret")
		}
		p.measured = true
		fmt.Fprintln(w, baselineLabel(p.baseline))
		if err = w.Flush(); err != nil {
			return err
		}
	}
	for i, name := range t.profiles {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.ContainsAny(name, "\r\n\"/") {
			return errors.New("недопустимое имя профиля")
		}
		cfg := base + "\nSTRATEGY=\"" + name + "\"\n"
		if t.dpi {
			cfg += "IPSET_MODE=any\n"
		}
		if err = os.WriteFile(config, []byte(cfg), 0600); err != nil {
			return err
		}
		p.rows = append(p.rows, result{name: name})
		r := &p.rows[i]
		fmt.Fprintf(w, "\n[%d/%d] %s\n", i+1, len(t.profiles), name)
		send("Запуск · " + name)
		if err = d.run("test-stop"); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if startErr := d.run("test-start", config); startErr != nil || !d.running() {
			r.failed = true
			fmt.Fprintln(w, "Ошибка запуска:", startErr)
			p.done += len(list)
			send("Пропуск · " + name)
			continue
		}
		for obs := range t.probes(ctx, list, payload) {
			if ctx.Err() != nil {
				continue
			}
			r.add(obs.counts)
			p.done++
			fmt.Fprintln(w, obs.line)
			send(fmt.Sprintf("%d/%d · %s", i+1, len(t.profiles), name))
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !d.running() {
			r.failed = true
			fmt.Fprintln(w, "Процесс завершился во время проверки")
		}
		if err = w.Flush(); err != nil {
			return err
		}
	}
	rank(p.rows)
	fmt.Fprintln(w, "\nРейтинг стратегий:")
	for _, r := range p.rows {
		if r.failed {
			fmt.Fprintln(w, r.name, "— ошибка запуска или остановка процесса")
			continue
		}
		fmt.Fprintf(w, "%s · %d%% · HTTP %d/%d · TLS1.2 %d/%d · TLS1.3 %d/%d · ping %d/%d · BLOCKED %d\n", r.name, r.percent(), r.ok[0], r.total[0], r.ok[1], r.total[1], r.ok[2], r.total[2], r.ok[3], r.total[3], r.blocked)
		if p.measured {
			fmt.Fprintf(w, "  Δ без zapret: HTTP %+d · TLS1.2 %+d · TLS1.3 %+d · ping %+d · всего HTTP/TLS %+d\n", r.ok[0]-p.baseline.ok[0], r.ok[1]-p.baseline.ok[1], r.ok[2]-p.baseline.ok[2], r.ok[3]-p.baseline.ok[3], r.score()-p.baseline.score())
		}
	}
	if len(p.rows) == 0 || p.rows[0].failed {
		return errors.New("нет завершённых проверок")
	}
	if p.rows[0].score() > 0 {
		fmt.Fprintln(w, "Лучшая стратегия:", p.rows[0].name)
	} else {
		fmt.Fprintln(w, "Нет успешных HTTP-проверок.")
	}
	return nil
}

func baselineLabel(c counts) string {
	return fmt.Sprintf("Без zapret: %d/%d HTTP/TLS · ping %d/%d", c.score(), c.total[0]+c.total[1]+c.total[2], c.ok[3], c.total[3])
}

func (t trial) probes(ctx context.Context, list []endpoint, payload []byte) <-chan observation {
	jobs := make(chan endpoint, len(list))
	for _, e := range list {
		jobs <- e
	}
	close(jobs)
	out := make(chan observation)
	var wg sync.WaitGroup
	for range min(len(list), 16, max(8, runtime.NumCPU()*2)) {
		wg.Go(func() {
			for e := range jobs {
				if ctx.Err() != nil {
					return
				}
				out <- t.measure(ctx, e, payload)
			}
		})
	}
	go func() { wg.Wait(); close(out) }()
	return out
}
