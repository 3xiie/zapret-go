package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func profileFixture(t *testing.T) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Путь с пробелами")
	for _, sub := range []string{"profiles", "lua"} {
		if err := os.CopyFS(filepath.Join(dir, sub), os.DirFS(filepath.Join("..", sub))); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "lists"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"list-general", "list-google", "list-exclude", "ipset-all", "ipset-exclude", "list-general-user", "list-exclude-user", "ipset-exclude-user"} {
		if err := os.WriteFile(filepath.Join(dir, "lists", name+".txt"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
}

func TestWindowsProfiles(t *testing.T) {
	profileFixture(t)
	files, err := filepath.Glob("profiles/*.conf")
	if err != nil || len(files) != 24 {
		t.Fatalf("profiles: %d, %v", len(files), err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".conf")
		t.Run(name, func(t *testing.T) {
			args, err := windowsArgs([]byte("STRATEGY=\"" + name + "\"\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			for _, arg := range []string{"--wf-tcp-out=80,443,2053,2083,2087,2096,8443,12", "--wf-udp-out=443,19294-19344,50000-50100,12", "--name=Domain Quic", "--ipset=" + filepath.FromSlash("../lists/ipset-all.txt")} {
				if !slices.Contains(args, arg) {
					t.Errorf("missing %s", arg)
				}
			}
			if slices.Contains(args, "--wf-tcp-empty=1") {
				t.Error("WS enabled by default")
			}
			// Optional parity check against a separate checkout of the upstream BAT files.
			if src := os.Getenv("ZAPRET_BAT_DIR"); src != "" {
				data, err := os.ReadFile(filepath.Join(src, name+".bat"))
				if err != nil {
					t.Fatal(err)
				}
				_, body, ok := strings.Cut(string(data), `%BIN%winws2.exe"`)
				if !ok {
					t.Fatal("missing winws2 invocation")
				}
				body = strings.NewReplacer("^", "", "%GameFilterTCP%", "12", "%GameFilterUDP%", "12", "%YoutubeWSOptions%", "", "%YoutubeWSProfile%", "", "%LUA%", filepath.FromSlash("../lua/"), "%LISTS%", filepath.FromSlash("../lists/")).Replace(body)
				want, err := profileWords(body)
				if err != nil || !slices.Equal(args, want) {
					t.Fatalf("BAT mismatch: %v\ngot %q\nwant %q", err, args, want)
				}
			}
		})
	}
}

func TestWindowsModes(t *testing.T) {
	profileFixture(t)
	for _, tc := range []struct{ game, tcp, udp, ws, pos, ip string }{
		{"disabled", "12", "12", "disabled", "", "loaded"},
		{"tcp", "1200-1300", "12", "ws-fake", "1,midsld", "none"},
		{"udp", "12", "1400", "ws-disorder", "1,midsld-1", "any"},
		{"all", "1200-1300", "1400", "ws-disorder2", "1,sld+2,midsld+2,endhost-3", "loaded"},
	} {
		config := "GAME_FILTER_MODE=" + tc.game + "\r\nGAME_FILTER_TCP_RANGE=1200-1300\r\nGAME_FILTER_UDP_RANGE=1400\r\nIPSET_MODE=" + tc.ip + "\r\nYOUTUBE_WS_MODE=" + tc.ws + "\r\n" + `EXTRA_ARGS="--name='extra name' --debug='C:\My Files\log.txt'"`
		args, err := windowsArgs([]byte(config))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(args[0], ","+tc.tcp) || !strings.HasSuffix(args[1], ","+tc.udp) {
			t.Fatal(args[:2])
		}
		for _, arg := range []string{"--filter-tcp=" + tc.tcp, "--filter-udp=" + tc.udp, "--name=extra name", `--debug=C:\My Files\log.txt`} {
			if !slices.Contains(args, arg) {
				t.Errorf("%s: missing %s", tc.game, arg)
			}
		}
		if slices.Contains(args, "--blob=gz:0x00000000") != (tc.ws == "ws-fake") {
			t.Error(tc.ws)
		}
		if tc.pos != "" && (args[2] != "--wf-tcp-empty=1" || !slices.Contains(args, "--lua-desync=multidisorder:pos="+tc.pos+":ip_id=zero")) {
			t.Error(tc.ws)
		}
		if tc.ip != "loaded" {
			file := ".state/ipset." + tc.ip + ".txt"
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if tc.ip == "none" {
				want = "203.0.113.113/32\n"
			}
			if string(data) != want || !slices.Contains(args, "--ipset="+filepath.FromSlash("../"+file)) {
				t.Error(tc.ip)
			}
		}
	}
}

func TestWindowsCheckReadOnly(t *testing.T) {
	profileFixture(t)
	if err := os.WriteFile("config.env", []byte("IPSET_MODE=none\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := windowsCheck(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(".state"); !os.IsNotExist(err) {
		t.Fatal("check touched runtime state", err)
	}
	for _, bad := range []string{`STRATEGY=..\general`, `GAME_FILTER_TCP_RANGE=500-1`, `GAME_FILTER_UDP_RANGE=65536`, `GAME_FILTER_MODE=bad`, `YOUTUBE_WS_MODE=bad`, `IPSET_MODE=bad`, `EXTRA_ARGS=--bad=${MISSING}`, `EXTRA_ARGS=--bad=%MISSING%`, `EXTRA_ARGS=--name="oops`} {
		if _, err := windowsArgs([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if err := os.WriteFile("profiles/general (ALT).conf", []byte("--name=bad\r\n--filter-tcp=${UNKNOWN}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := windowsCheck(); err == nil || !strings.Contains(err.Error(), "ALT") {
		t.Fatal("missed broken inactive profile", err)
	}
}
