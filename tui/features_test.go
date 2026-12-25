package main

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestBaseline(t *testing.T) {
	d := &fakeController{active: true}
	var last progress
	var report bytes.Buffer
	w := bufio.NewWriter(&report)
	tr := trial{baseline: true, profiles: []string{"general"}, daemon: d, notify: func(p progress) { last = p }, measure: func(context.Context, endpoint, []byte) observation {
		c := counts{ok: [4]int{1, 0, 1, 1}, total: [4]int{1, 1, 1, 1}}
		if d.active {
			c.ok[1] = 1
		}
		return observation{c, "endpoint"}
	}}
	err := tr.compare(t.Context(), []endpoint{{name: "one"}}, "", "report", w)
	w.Flush()
	if err != nil || !d.active || !last.measured || last.baseline.score() != 2 || last.done != 2 || last.total != 2 || len(last.rows) != 1 || !strings.Contains(report.String(), "total HTTP/TLS +1") {
		t.Fatal(err, last, report.String())
	}
}
func TestLists(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("lists", 0755); err != nil {
		t.Fatal(err)
	}
	l, err := loadList(0)
	if err != nil {
		t.Fatal(err)
	}
	l.input = "Example.ORG."
	l.action = "add"
	if err = l.commit(0); err != nil {
		t.Fatal(err)
	}
	l.input = "example.org"
	l.action = "add"
	if l.commit(0) == nil {
		t.Fatal("duplicate")
	}
	l.input = "https://example.org"
	if l.commit(0) == nil {
		t.Fatal("url")
	}
	l.input = "another.org"
	if err = l.commit(0); err != nil {
		t.Fatal(err)
	}
	l.query = "another"
	l.filter()
	l.action = "delete"
	if err = l.commit(0); err != nil || l.original != "example.org\n" {
		t.Fatal(err, l.original)
	}
	if err = os.WriteFile(userLists[0].path, []byte("external.org\n"), 0644); err != nil {
		t.Fatal(err)
	}
	l.action = "delete"
	if l.commit(0) == nil {
		t.Fatal("overwrote external change")
	}
	for _, ip := range []string{"192.0.2.0/24", "2001:db8::/32", "::1"} {
		if _, err := normalizeEntry(ip, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := normalizeEntry("192.0.2.10/24", true); err == nil {
		t.Fatal("unintended network")
	}
}
func TestProjectLockAndCrashMarker(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(".state", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".state/pre-test.stopped", nil, 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := lockProject()
	if err != nil {
		t.Fatal(err)
	}
	if recoveryAvailable() {
		t.Fatal("live test")
	}
	if second, err := lockProject(); err == nil {
		second.Close()
		t.Fatal("second project lock succeeded")
	}
	if runtime.GOOS == "linux" && exec.Command("flock", "-n", ".", "true").Run() == nil {
		t.Fatal("shell did not respect lock")
	}
	lock.Close()
	if !recoveryAvailable() {
		t.Fatal("no recovery after lock release")
	}
}
