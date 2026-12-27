package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"regexp"
	"strconv"
)

type setting struct {
	key, label string
	values     []string
	index      int
}

func settings() ([]setting, error) {
	profiles, err := filepath.Glob("profiles/*.conf")
	if err != nil || len(profiles) == 0 {
		return nil, errors.New(tr("No profiles in profiles/"))
	}
	for i, p := range profiles {
		profiles[i] = strings.TrimSuffix(filepath.Base(p), ".conf")
	}
	digits := regexp.MustCompile(`[0-9]+`)
	key := func(v string) string {
		return digits.ReplaceAllStringFunc(v, func(num string) string { n, _ := strconv.Atoi(num); return fmt.Sprintf("%08d", n) })
	}
	slices.SortFunc(profiles, func(a, b string) int { return strings.Compare(key(a), key(b)) })
	rows := []setting{
		{"STRATEGY", "Strategy", profiles, 0},
		{"GAME_FILTER_MODE", "Game filter", []string{"disabled", "all", "tcp", "udp"}, 0},
		{"IPSET_MODE", "IPSet", []string{"loaded", "none", "any"}, 0},
		{"YOUTUBE_WS_MODE", "YouTube WS", []string{"disabled", "ws-fake", "ws-disorder", "ws-disorder2"}, 0},
	}
	data, err := os.ReadFile("config.env")
	if os.IsNotExist(err) {
		data, err = os.ReadFile("config.default.env")
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, _ := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		for i, r := range rows {
			if k == r.key {
				n := slices.Index(r.values, strings.Trim(v, `"`))
				if n < 0 {
					return nil, fmt.Errorf(tr("Check %s in config.env"), k)
				}
				rows[i].index = n
			}
		}
	}
	return rows, nil
}

func save(rows []setting) error {
	lock, err := lockProject()
	if err != nil {
		return err
	}
	defer lock.Close()
	data, err := os.ReadFile("config.env")
	if os.IsNotExist(err) {
		data, err = os.ReadFile("config.default.env")
	}
	if err != nil {
		return err
	}
	newline := "\n"
	if strings.Contains(string(data), "\r\n") {
		newline = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for _, r := range rows {
		found := false
		for i, s := range lines {
			if strings.HasPrefix(s, r.key+"=") {
				lines[i] = fmt.Sprintf("%s=\"%s\"", r.key, r.values[r.index])
				found = true
			}
		}
		if !found {
			return fmt.Errorf(tr("Missing %s in config.env"), r.key)
		}
	}
	f, err := os.CreateTemp(".", ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(strings.Join(lines, newline))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), "config.env")
}
