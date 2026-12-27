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
	"time"
)

type result struct {
	name string
	counts
	failed  bool
	details []string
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

type testMode int

const (
	httpMode testMode = iota
	dpiMode
	bothMode
)

type trial struct {
	baseline     bool
	profiles     []string
	mode         testMode
	finalTargets []endpoint
	daemon       controller
	notify       func(progress)
	measure      func(context.Context, endpoint, []byte) observation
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
	if t.mode != dpiMode {
		tools = append(tools, "ping")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			return err
		}
	}
	list, err := targets(ctx, t.mode == dpiMode)
	if err != nil {
		return err
	}
	if t.mode == bothMode {
		t.finalTargets, err = targets(ctx, true)
		if err != nil {
			return err
		}
	}
	if err = os.MkdirAll("test results", 0700); err != nil {
		return err
	}
	lock, err := lockProject()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := preflight(ctx, t.daemon); err != nil {
		return err
	}
	if interrupted() {
		return errors.New(tr("Interrupted test: Overview → Restore state"))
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
		fmt.Fprintln(w, tr("Interrupted:"), err)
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
	baselineRuns := 0
	if t.baseline {
		baselineRuns = 1
	}
	p := progress{total: (len(t.profiles) + baselineRuns) * len(list), path: path}
	prefix := ""
	if t.mode == bothMode {
		p.total += (min(10, len(t.profiles)) + baselineRuns) * len(t.finalTargets)
		prefix = "1/2 · HTTP/TLS + ping · "
	}
	send := func(phase string) {
		snapshot := p
		snapshot.rows = slices.Clone(p.rows)
		snapshot.phase = prefix + phase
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
		send(tr("Restoring previous state…"))
		e := d.run("test-stop")
		if e == nil && restore {
			e = d.run("test-restore")
		} else if e == nil {
			e = d.run("test-finish")
		}
		if e == nil && d.running() != restore {
			e = errors.New(tr("Process state changed"))
		}
		if e != nil {
			err = errors.Join(err, fmt.Errorf(tr("Recovery failed: %w"), e))
			return
		}
		fmt.Fprintln(w, tr("Previous state restored."))
	}()
	if err = t.round(ctx, list, base, config, w, &p, send); err != nil || t.mode != bothMode {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	var finalists []string
	for _, r := range p.rows {
		if r.failed || len(finalists) == 10 {
			break
		}
		finalists = append(finalists, r.name)
	}
	t.profiles, t.mode = finalists, dpiMode
	prefix = "2/2 · DPI · "
	p = progress{path: path, done: p.done, total: p.done + (len(finalists)+baselineRuns)*len(t.finalTargets)}
	fmt.Fprintln(w)
	return t.round(ctx, t.finalTargets, base, config, w, &p, send)
}

func (t trial) round(ctx context.Context, list []endpoint, base, config string, w *bufio.Writer, p *progress, send func(string)) (err error) {
	d := t.daemon
	var payload []byte
	label := "HTTP + ping"
	if t.mode == dpiMode {
		payload = make([]byte, 65536)
		if _, err = rand.Read(payload); err != nil {
			return err
		}
		label = "DPI · IPSet=any"
	}
	fmt.Fprintf(w, tr("%s | %s | targets: %d\n"), time.Now().Format(time.DateTime), label, len(list))
	if t.baseline {
		send(tr("Stopping zapret for baseline…"))
		if err = d.run("test-stop"); err != nil {
			return err
		}
		if d.running() {
			return errors.New(tr("Could not stop zapret"))
		}
		fmt.Fprintln(w, tr("\nBaseline without zapret"))
		for obs := range t.probes(ctx, list, payload) {
			if ctx.Err() != nil {
				continue
			}
			if d.running() {
				return errors.New(tr("zapret started during the baseline test"))
			}
			p.baseline.add(obs.counts)
			p.done++
			fmt.Fprintln(w, obs.line)
			send(tr("Without zapret · baseline"))
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.running() {
			return errors.New(tr("zapret started during the baseline test"))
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
			return errors.New(tr("Invalid profile name"))
		}
		cfg := base + "\nSTRATEGY=\"" + name + "\"\n"
		if t.mode == dpiMode {
			cfg += "IPSET_MODE=any\n"
		}
		if err = os.WriteFile(config, []byte(cfg), 0600); err != nil {
			return err
		}
		p.rows = append(p.rows, result{name: name})
		r := &p.rows[i]
		fmt.Fprintf(w, "\n[%d/%d] %s\n", i+1, len(t.profiles), name)
		send(tr("Starting · ") + name)
		if err = d.run("test-stop"); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if startErr := d.run("test-start", config); startErr != nil || !d.running() {
			r.failed = true
			fmt.Fprintln(w, tr("Start failed:"), startErr)
			p.done += len(list)
			send(tr("Skipping · ") + name)
			continue
		}
		for obs := range t.probes(ctx, list, payload) {
			if ctx.Err() != nil {
				continue
			}
			r.add(obs.counts)
			r.details = append(r.details, obs.line)
			p.done++
			fmt.Fprintln(w, obs.line)
			send(fmt.Sprintf("%d/%d · %s", i+1, len(t.profiles), name))
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !d.running() {
			r.failed = true
			fmt.Fprintln(w, tr("Process exited during testing"))
		}
		if err = w.Flush(); err != nil {
			return err
		}
	}
	rank(p.rows)
	fmt.Fprintln(w, tr("\nStrategy ranking:"))
	for _, r := range p.rows {
		if r.failed {
			fmt.Fprintln(w, r.name, tr("— failed to start or process exited"))
			continue
		}
		fmt.Fprintf(w, "%s · %d%% · HTTP %d/%d · TLS1.2 %d/%d · TLS1.3 %d/%d · ping %d/%d · BLOCKED %d\n", r.name, r.percent(), r.ok[0], r.total[0], r.ok[1], r.total[1], r.ok[2], r.total[2], r.ok[3], r.total[3], r.blocked)
		if p.measured {
			fmt.Fprintf(w, tr("  Δ vs baseline: HTTP %+d · TLS1.2 %+d · TLS1.3 %+d · ping %+d · total HTTP/TLS %+d\n"), r.ok[0]-p.baseline.ok[0], r.ok[1]-p.baseline.ok[1], r.ok[2]-p.baseline.ok[2], r.ok[3]-p.baseline.ok[3], r.score()-p.baseline.score())
		}
	}
	if len(p.rows) == 0 || p.rows[0].failed {
		return errors.New(tr("No completed tests"))
	}
	if p.rows[0].score() > 0 {
		fmt.Fprintln(w, tr("Best strategy:"), p.rows[0].name)
	} else {
		fmt.Fprintln(w, tr("No successful HTTP checks."))
	}
	return nil
}

func baselineLabel(c counts) string {
	return fmt.Sprintf(tr("Without zapret: %d/%d HTTP/TLS · ping %d/%d"), c.score(), c.total[0]+c.total[1]+c.total[2], c.ok[3], c.total[3])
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
