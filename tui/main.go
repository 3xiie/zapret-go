package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

const (
	home = iota
	profiles
	tests
	history
	options
	diagnostics
	lists
)
const (
	setup = iota
	confirm
	running
	finished
)

var sections = []string{"Overview", "Strategies", "Testing", "History", "Settings", "Diagnostics", "Lists"}

type diagnostic struct{ command, label string }

var commands = []diagnostic{{"check", checkLabel}, {"diag", "System diagnostics"}, {"ipset", "Update IPSet list"}, {"hosts", "Download hosts for review"}}

type pulse time.Time
type authorized struct{ err error }
type output struct {
	body string
	err  error
}
type complete struct{ err error }
type hostsChecked struct {
	ips    map[string]string
	report string
}
type model struct {
	checkedHosts                         map[string]string
	detail                               *result
	editor                               *listEditor
	compare, recoverable                 bool
	rows                                 []setting
	w, h, page, pos, stage               int
	selected                             []bool
	testMode                             testMode
	dirty, active, busy                  bool
	notice, document, caption, rangeText string
	editing                              bool
	reports                              []string
	spin                                 spinner.Model
	progress
	events  chan tea.Msg
	cancel  context.CancelFunc
	stopped chan struct{}
	started time.Time
}

func newModel(rows []setting) *model {
	m := &model{rows: rows, w: 88, h: 24, selected: make([]bool, len(rows[0].values)), spin: spinner.New(spinner.WithSpinner(spinner.Dot)), active: localDaemon{}.running()}
	for i := range m.selected {
		m.selected[i] = true
	}
	m.compare = true
	m.recoverable = recoveryAvailable()
	return m
}
func (m *model) goTo(page int) {
	m.checkedHosts = nil
	m.detail = nil
	m.editor = nil
	m.page = page
	m.pos = 0
	m.notice = ""
	m.document = ""
	m.editing = false
	if page == profiles {
		m.pos = m.rows[0].index
	}
	if page == history {
		m.reports, _ = filepath.Glob("test results/*.txt")
		slices.Reverse(m.reports)
	}
	if page == tests && m.stage == confirm {
		m.stage = setup
	}
}
func (m *model) picks() []string {
	var names []string
	for i, b := range m.selected {
		if b {
			names = append(names, m.rows[0].values[i])
		}
	}
	return names
}
func parseRange(s string, n int) ([]bool, error) {
	b := make([]bool, n)
	if s == "0" {
		for i := range b {
			b[i] = true
		}
		return b, nil
	}
	for _, p := range strings.Split(s, ",") {
		l, r, ok := strings.Cut(p, "-")
		if !ok {
			r = l
		}
		a, e := strconv.Atoi(l)
		z, f := strconv.Atoi(r)
		if e != nil || f != nil || a < 1 || z < a || z > n {
			return nil, fmt.Errorf(tr("Enter numbers from 1 to %d, e.g. 1,3-5"), n)
		}
		for i := a - 1; i < z; i++ {
			b[i] = true
		}
	}
	return b, nil
}
func refresh() tea.Cmd         { return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return pulse(t) }) }
func (m *model) Init() tea.Cmd { return refresh() }
func (m *model) save() bool {
	if err := save(m.rows); err != nil {
		m.notice = err.Error()
		return false
	}
	m.dirty = false
	m.notice = tr("Saved · changes apply on next start")
	return true
}
func (m *model) command(name string) tea.Cmd {
	if m.dirty && (name == "start" || name == "restart" || name == "check") && !m.save() {
		return nil
	}
	m.busy = true
	m.caption = tr(name)
	m.notice = tr("Running · ") + tr(name)
	if name == "dns-check" {
		return tea.Batch(m.spin.Tick, func() tea.Msg {
			ips, report := checkDNS()
			return hostsChecked{ips, report}
		})
	}
	return m.platformCommand(name)
}
func (m *model) open(title, text string) {
	m.checkedHosts = nil
	m.detail = nil
	m.caption = title
	m.document = strings.TrimSpace(text)
	if m.document == "" {
		m.document = tr("No data")
	}
	m.pos = 0
	m.notice = ""
}
func (m *model) report(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		m.notice = err.Error()
		return
	}
	m.open(filepath.Base(path), string(data))
}
func waitForEvent(ch <-chan tea.Msg) tea.Cmd { return func() tea.Msg { return <-ch } }
func (m *model) start() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan tea.Msg, 32)
	stopped := make(chan struct{})
	m.cancel = cancel
	m.events = events
	m.stopped = stopped
	m.stage = running
	m.pos = 0
	m.started = time.Now()
	m.progress = progress{phase: tr("Preparing tests…")}
	m.notice = ""
	t := trial{profiles: m.picks(), mode: m.testMode, baseline: m.compare, daemon: localDaemon{}, measure: probe, notify: func(p progress) {
		select {
		case events <- p:
		case <-ctx.Done():
		}
	}}
	go func() {
		defer close(stopped)
		err := t.run(ctx)
		select {
		case events <- complete{err}:
		case <-ctx.Done():
		}
	}()
	return tea.Batch(m.spin.Tick, waitForEvent(events))
}
func (m *model) ask() {
	if m.dirty {
		m.notice = tr("Save settings first (s)")
		return
	}
	if len(m.picks()) == 0 {
		m.notice = tr("Select at least one strategy")
		return
	}
	m.stage = confirm
	m.pos = 0
	m.notice = ""
}
func (m *model) activate(k string) tea.Cmd {
	switch m.page {
	case lists:
		l, err := loadList(m.pos)
		if err != nil {
			m.notice = err.Error()
		} else {
			m.editor = l
			m.pos = 0
		}
	case home:
		if m.recoverable {
			if m.pos == 1 {
				return m.command("recover")
			}
			m.goTo(diagnostics)
			return nil
		}
		switch m.pos {
		case 0:
			if m.active {
				return m.command("stop")
			}
			return m.command("start")
		case 1:
			return m.command("restart")
		case 2:
			m.goTo(tests)
		case 3:
			m.goTo(profiles)
		}
	case profiles:
		m.rows[0].index = m.pos
		m.dirty = true
		m.save()
	case options:
		if m.pos == len(m.rows)-1 {
			m.toggleLanguage()
			return nil
		}
		if m.pos == len(m.rows) {
			m.save()
			break
		}
		r := &m.rows[m.pos+1]
		step := 1
		if k == "left" {
			step = -1
		}
		r.index = (r.index + step + len(r.values)) % len(r.values)
		m.dirty = true
		m.notice = tr("Modified · s to save")
	case diagnostics:
		return m.command(commands[m.pos].command)
	case history:
		if m.pos < len(m.reports) {
			m.report(m.reports[m.pos])
		}
	case tests:
		switch m.stage {
		case setup:
			switch m.pos {
			case 0:
				if k == "left" {
					m.testMode = (m.testMode + 2) % 3
				} else {
					m.testMode = (m.testMode + 1) % 3
				}
			case 1:
				m.ask()
			case 2:
				all := len(m.picks()) == len(m.selected)
				for i := range m.selected {
					m.selected[i] = !all
				}
			case 3:
				m.compare = !m.compare
			default:
				i := m.pos - 4
				m.selected[i] = !m.selected[i]
			}
		case confirm:
			if m.pos == 0 {
				m.stage = setup
				return nil
			}
			return m.authorize()
		case finished:
			if m.detail != nil {
				return nil
			}
			if m.detail == nil && m.pos < len(m.progress.rows) {
				detail := m.progress.rows[m.pos]
				m.detail = &detail
				m.pos = 0
				return nil
			}
			if m.detail == nil && m.path != "" {
				m.report(m.path)
			} else {
				m.stage = setup
				m.pos = 0
			}
		}
	}
	return nil
}
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var k, text string
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.w = v.Width
		m.h = v.Height
	case pulse:
		if m.stage != running {
			recoverable := recoveryAvailable()
			if recoverable != m.recoverable && m.page == home {
				m.pos = 0
			}
			m.recoverable = recoverable
		}
		m.active = localDaemon{}.running()
		return m, refresh()
	case spinner.TickMsg:
		if m.busy || m.stage == running {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(v)
			return m, cmd
		}
	case hostsChecked:
		m.busy = false
		m.open(tr("HOSTS: Check services"), v.report)
		m.checkedHosts = v.ips
	case output:
		m.recoverable = recoveryAvailable()
		m.busy = false
		m.active = localDaemon{}.running()
		if v.err != nil {
			v.body += tr("\nError: ") + v.err.Error()
		}
		m.open(m.caption, v.body)
	case authorized:
		m.busy = false
		if v.err != nil {
			m.notice = v.err.Error()
			m.stage = setup
		} else {
			return m, m.start()
		}
	case progress:
		m.progress = v
		m.pos = max(0, len(v.rows)-1)
		return m, waitForEvent(m.events)
	case complete:
		m.recoverable = recoveryAvailable()
		cancelled := m.notice == tr("Cancelling…")
		m.cancel()
		m.cancel = nil
		m.active = localDaemon{}.running()
		m.stage = finished
		m.pos = 0
		m.notice = ""
		rank(m.progress.rows)
		if v.err != nil {
			m.notice = v.err.Error()
			if cancelled && v.err.Error() == context.Canceled.Error() {
				m.notice = tr("Cancelled · previous state restored")
			}
		} else {
			m.notice = tr("Done · previous state restored")
		}
	case tea.KeyPressMsg:
		k = v.String()
		text = v.Text
	case tea.PasteMsg:
		k = "paste"
		text = strings.TrimSpace(v.Content)
	case tea.MouseWheelMsg:
		if v.Button == tea.MouseWheelUp {
			k = "up"
		} else {
			k = "down"
		}
	case tea.MouseClickMsg:
		if v.Button != tea.MouseLeft || m.busy || m.stage == running || m.editing || m.editor != nil && m.editor.action != "" {
			return m, nil
		}
		if m.side() > 0 && v.X < m.side() {
			if i := v.Y - 3; i >= 0 && i < len(sections) {
				m.goTo(i)
			}
			return m, nil
		}
		if v.Y == 0 && m.side() == 0 {
			m.goTo((m.page + 1) % len(sections))
			return m, nil
		}
		s := m.screen()
		i := v.Y - 3 - len(s.intro) + m.offset(s)
		if i < 0 || i >= len(s.items) || v.Y >= m.h-3 {
			return m, nil
		}
		m.pos = i
		if m.document == "" {
			k = "enter"
		}
	}
	if k == "" || m.busy {
		return m, nil
	}
	if m.stage == running {
		if k == "esc" || k == "q" || k == "ctrl+c" {
			m.notice = tr("Cancelling…")
			m.cancel()
		}
		return m, nil
	}
	if (m.w < 38 || m.h < 14) && k != "ctrl+c" && k != "q" {
		return m, nil
	}
	if k == "f2" {
		m.toggleLanguage()
		return m, nil
	}
	if m.page == lists && m.editor != nil && m.listKey(k, text) {
		return m, nil
	}
	if m.editing {
		switch k {
		case "esc":
			m.editing = false
		case "backspace":
			if len(m.rangeText) > 0 {
				m.rangeText = m.rangeText[:len(m.rangeText)-1]
			}
		case "enter":
			b, err := parseRange(m.rangeText, len(m.selected))
			if err != nil {
				m.notice = err.Error()
			} else {
				m.selected = b
				m.editing = false
				m.pos = 1
				m.notice = ""
			}
		default:
			if len(k) == 1 && strings.Contains("0123456789,-", k) {
				m.rangeText += k
			}
		}
		return m, nil
	}
	if k == "ctrl+c" || k == "q" {
		return m, tea.Quit
	}
	if k == "esc" {
		if m.document != "" {
			m.checkedHosts = nil
			m.document = ""
			m.pos = 0
		} else if m.detail != nil {
			m.detail = nil
			m.pos = 0
		} else if m.page == tests && m.stage != setup {
			m.stage = setup
			m.pos = 0
			m.notice = ""
		} else {
			m.goTo(home)
		}
		return m, nil
	}
	if k == "tab" || k == "shift+tab" {
		step := 1
		if k != "tab" {
			step = -1
		}
		m.goTo((m.page + len(sections) + step) % len(sections))
		return m, nil
	}
	if len(k) == 1 && k >= "1" && k <= "7" {
		m.goTo(int(k[0] - '1'))
		return m, nil
	}
	s := m.screen()
	n := len(s.items)
	switch k {
	case "up", "k":
		m.pos--
	case "down", "j":
		m.pos++
	case "pgup":
		m.pos -= m.capacity(s)
	case "pgdown":
		m.pos += m.capacity(s)
	case "home":
		m.pos = 0
	case "end":
		m.pos = n - 1
	}
	m.pos = max(0, min(n-1, m.pos))
	if m.document != "" {
		if k == "s" && len(m.checkedHosts) > 0 {
			return m, m.command("dns-save")
		}
		m.pos = min(m.pos, max(0, n-m.capacity(s)))
		return m, nil
	}
	switch k {
	case "s":
		m.save()
	case "t":
		m.goTo(tests)
	case "r":
		if m.page == home {
			return m, m.command("restart")
		}
	case "a", "/", "f5":
		if m.page == tests && m.stage == setup {
			switch k {
			case "a":
				m.pos = 2
				return m, m.activate(k)
			case "/":
				m.editing = true
				m.rangeText = ""
			case "f5":
				m.ask()
			}
		}
	case "left", "right":
		if m.page == options && m.pos < len(m.rows) || m.page == tests && m.stage == setup && m.pos == 0 {
			return m, m.activate(k)
		}
	case "space", " ":
		if m.page == tests && m.stage == setup && m.pos >= 2 {
			return m, m.activate(k)
		}
	case "enter":
		if n > 0 {
			return m, m.activate(k)
		}
	}
	return m, nil
}
func run() error {
	if handled, err := platformCLI(); handled || err != nil {
		return err
	}
	rows, err := settings()
	if err != nil {
		return err
	}
	m := newModel(rows)
	if len(os.Args) > 1 && os.Args[1] == "test" {
		m.goTo(tests)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP)
	defer stop()
	_, err = tea.NewProgram(m, tea.WithContext(ctx)).Run()
	if m.cancel != nil {
		m.cancel()
		for {
			select {
			case <-m.events:
			case <-m.stopped:
				return err
			}
		}
	}
	return err
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
