package main

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
)

// There is one UI per process. Workers also use this preference for new reports.
var useRussian atomic.Bool

func tr(english string) string {
	if useRussian.Load() {
		if text, ok := russian[english]; ok {
			return text
		}
	}
	return english
}

func loadLanguage() {
	data, _ := os.ReadFile(".language")
	useRussian.Store(strings.TrimSpace(string(data)) == "ru")
}

func saveLanguage(ru bool) error {
	code := "en"
	if ru {
		code = "ru"
	}
	f, err := os.CreateTemp(".", ".language-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(code + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), ".language")
}

func (m *model) toggleLanguage() {
	ru := !useRussian.Load()
	useRussian.Store(ru)
	m.notice = ""
	if err := saveLanguage(ru); err != nil {
		m.notice = fmt.Sprintf(tr("Cannot save language: %v"), err)
	}
}
