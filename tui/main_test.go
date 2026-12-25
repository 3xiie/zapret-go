package main

import (
	"os"
	"slices"
	"testing"
)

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
