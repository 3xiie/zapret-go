package main

import (
	tea "charm.land/bubbletea/v2"
	"os"
	"strings"
	"testing"
	"unicode"
)

func TestLanguageSwitch(t *testing.T) {
	t.Chdir(t.TempDir())
	defer useRussian.Store(false)
	loadLanguage()
	rows := []setting{{values: []string{"general"}}, {label: "Game filter", values: []string{"disabled"}}, {values: []string{"loaded"}}, {values: []string{"disabled"}}}
	m := newModel(rows)
	if m.screen().title != "Overview" {
		t.Fatal("expected English")
	}
	for page := range sections {
		m.goTo(page)
		for stage := setup; stage <= finished; stage++ {
			m.stage = stage
			if strings.IndexFunc(m.View().Content, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) >= 0 {
				t.Fatal(page, stage)
			}
		}
	}
	m.stage = setup
	m.goTo(options)
	m.dirty = true
	m.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	if !strings.Contains(m.View().Content, "Игровой фильтр") || !m.dirty {
		t.Fatal(m.View().Content)
	}
	useRussian.Store(false)
	loadLanguage()
	if m.screen().title != "Настройки" {
		t.Fatal("language not persisted")
	}
	m.pos = len(rows) - 1
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if !strings.Contains(m.View().Content, "Game filter") || m.screen().title != "Settings" {
		t.Fatal(m.View().Content)
	}
	if _, err := os.Stat("config.env"); !os.IsNotExist(err) {
		t.Fatal("language change touched config")
	}
	if err := os.WriteFile(".language", []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	loadLanguage()
	if useRussian.Load() {
		t.Fatal("invalid language must fall back to English")
	}
}
