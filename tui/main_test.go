package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestWindowsConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("profiles", 0755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"general", "general (ALT)"} {
		if err := os.WriteFile("profiles/"+p+".conf", nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := "STRATEGY=\"general (ALT)\"\r\nGAME_FILTER_MODE=disabled\r\nIPSET_MODE=loaded\r\nYOUTUBE_WS_MODE=disabled\r\n"
	if err := os.WriteFile("config.env", []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := settings()
	if err != nil {
		t.Fatal(err)
	}
	if value(rows[0]) != "general (ALT)" {
		t.Fatal(rows)
	}
	if err = save(rows); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("config.env")
	if err != nil || strings.Count(string(b), "\r\n") != 4 {
		t.Fatal(string(b), err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("profiles", 0755); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{"profiles/general.conf": "", "profiles/general (ALT).conf": "", "config.default.env": "STRATEGY=general\nGAME_FILTER_MODE=disabled\nIPSET_MODE=loaded\nYOUTUBE_WS_MODE=disabled\nQNUM=201\n"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := settings()
	if err != nil {
		t.Fatal(err)
	}
	rows[0].index = slices.Index(rows[0].values, "general (ALT)")
	rows[1].index = 2
	if err := save(rows); err != nil {
		t.Fatal(err)
	}
	rows, err = settings()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].values[rows[0].index] != "general (ALT)" || rows[1].values[rows[1].index] != "tcp" {
		t.Fatal(rows)
	}
	b, err := os.ReadFile("config.env")
	if err != nil || string(b) != "STRATEGY=\"general (ALT)\"\nGAME_FILTER_MODE=\"tcp\"\nIPSET_MODE=\"loaded\"\nYOUTUBE_WS_MODE=\"disabled\"\nQNUM=201\n" {
		t.Fatal(string(b), err)
	}
}
