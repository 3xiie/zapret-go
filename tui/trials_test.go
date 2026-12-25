package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestSelection(t *testing.T) {
	for s, n := range map[string]int{"1,3-4,3": 3, "0": 4, "2": 1} {
		b, err := parseRange(s, 4)
		if err != nil || len(slices.DeleteFunc(b, func(v bool) bool { return !v })) != n {
			t.Fatal(s, b, err)
		}
	}
	for _, s := range []string{"", "0,1", "3-2", "5", "a", "1,", "-1"} {
		if _, err := parseRange(s, 4); err == nil {
			t.Fatal(s)
		}
	}
}
func TestVerdicts(t *testing.T) {
	for _, tc := range []struct {
		exit       int
		data, want string
	}{{0, "403 0 0 0.1", "OK"}, {28, "000 65536 0 5.1", "LIKELY_BLOCKED"}, {28, "000 0 0 5.1", "FAIL"}, {60, "", "DNS/SSL"}, {35, "", "UNSUPPORTED"}} {
		if got := verdict(tc.exit, tc.data, true); got != tc.want {
			t.Error(got, tc)
		}
	}
}
func TestLoopbackHTTPS(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// curl --range describes the upload with Content-Range on POST.
		if r.Method != "HEAD" && (r.Method != "POST" || r.ContentLength != 65536 || r.Header.Get("Content-Range") != "bytes 0-65535/65536") {
			t.Errorf("unexpected %s %d", r.Method, r.ContentLength)
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	cert := filepath.Join(t.TempDir(), "tls.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CURL_CA_BUNDLE", cert)
	for _, payload := range [][]byte{nil, make([]byte, 65536)} {
		obs := probe(t.Context(), endpoint{"loopback", server.URL, ""}, payload)
		if obs.score() != 3 {
			t.Fatal(obs.line)
		}
	}
}

type fakeController struct {
	active         bool
	calls, configs []string
	restoreErr     error
}

func (d *fakeController) running() bool { return d.active }
func (d *fakeController) run(args ...string) error {
	d.calls = append(d.calls, args[0])
	switch args[0] {
	case "test-stop":
		d.active = false
	case "test-restore":
		if d.restoreErr != nil {
			return d.restoreErr
		}
		d.active = true
	case "test-start":
		b, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		d.configs = append(d.configs, string(b))
		d.active = true
	}
	return nil
}
func TestComparison(t *testing.T) {
	for _, interrupt := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		d := &fakeController{active: interrupt}
		var p progress
		var log bytes.Buffer
		w := bufio.NewWriter(&log)
		tr := trial{profiles: []string{"first", "second"}, dpi: interrupt, daemon: d, notify: func(s progress) { p = s }, measure: func(ctx context.Context, e endpoint, payload []byte) observation {
			if interrupt {
				cancel()
			}
			c := counts{ok: [4]int{1, 1, 1}, total: [4]int{1, 1, 1, 1}}
			if len(d.configs) == 2 {
				c.ok[3] = 1
			}
			return observation{c, "test"}
		}}
		err := tr.compare(ctx, []endpoint{{name: "demo"}}, "IPSET_MODE=none", "report", w)
		w.Flush()
		if interrupt {
			if !errors.Is(err, context.Canceled) || !d.active || !slices.Equal(d.calls, []string{"test-backup", "test-stop", "test-start", "test-stop", "test-restore"}) || !strings.HasSuffix(d.configs[0], "IPSET_MODE=any\n") {
				t.Fatal(d, err)
			}
		} else if err != nil || d.active || p.done != 2 || p.rows[0].name != "second" || !strings.Contains(log.String(), "Лучшая стратегия: second") {
			t.Fatal(err, p, log.String())
		}
	}
}
func TestRestoreFailure(t *testing.T) {
	d := &fakeController{active: true, restoreErr: errors.New("restore failed")}
	tr := trial{daemon: d, notify: func(progress) {}}
	err := tr.compare(t.Context(), nil, "", "", bufio.NewWriter(&bytes.Buffer{}))
	if !errors.Is(err, d.restoreErr) {
		t.Fatal(err)
	}
}
func TestScreens(t *testing.T) {
	rows := []setting{{values: []string{"general", "general (ALT)"}}, {values: []string{"all"}}, {values: []string{"loaded"}}, {values: []string{"disabled"}}}
	m := newModel(rows)
	m.goTo(tests)
	m.Update(tea.MouseClickMsg{X: 25, Y: 7, Button: tea.MouseLeft})
	if len(m.picks()) != 1 {
		t.Fatal(m.selected)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyF5})
	if m.stage != confirm || m.pos != 0 {
		t.Fatal("confirmation required")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.stage != setup {
		t.Fatal("unsafe default")
	}
	for _, size := range [][2]int{{38, 14}, {76, 19}, {80, 24}, {120, 30}} {
		m.w, m.h = size[0], size[1]
		for page := range sections {
			m.goTo(page)
			for stage := setup; stage <= finished; stage++ {
				m.stage = stage
				m.progress = progress{rows: []result{{name: "general (ALT)"}}, done: 12, total: 24}
				lines := strings.Split(m.View().Content, "\n")
				if len(lines) != m.h {
					t.Fatal(len(lines))
				}
				for _, line := range lines {
					if ansi.StringWidth(line) > m.w {
						t.Fatal(fmt.Sprintf("%dx%d: %q", m.w, m.h, line))
					}
				}
			}
		}
	}
}
