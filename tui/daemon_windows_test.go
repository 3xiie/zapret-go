package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWinProcessIdentity(t *testing.T) {
	if os.Getenv("ZAPRET_IDENTITY_HELPER") == "1" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	t.Chdir(t.TempDir())
	for _, dir := range []string{"bin", ".state"} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := inspectWinProcess(windows.CurrentProcess()); err == nil {
		t.Fatal("accepted a different executable")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(winExe, image, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, winExe, "-test.run=^TestWinProcessIdentity$")
	cmd.Env = append(os.Environ(), "ZAPRET_IDENTITY_HELPER=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	if err := rejectForeignWinws(0); err == nil {
		t.Fatal("ignored unmanaged winws2")
	}
	var id winIdentity
	if handleErr := cmd.Process.WithHandle(func(h uintptr) {
		id, err = inspectWinProcess(windows.Handle(h))
	}); handleErr != nil {
		t.Fatal(handleErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	d := localDaemon{}
	for _, valid := range []bool{true, false} {
		if !valid {
			id.Created++
		}
		data, err := json.Marshal(id)
		if err != nil {
			t.Fatal(err)
		}
		if err = writeWinState(winPID, data); err != nil {
			t.Fatal(err)
		}
		if d.running() != valid || (processInfo() != "") != valid {
			t.Fatalf("wrong process status for valid=%t", valid)
		}
	}
}
