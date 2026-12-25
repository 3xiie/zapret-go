package main

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"strings"
)

var userLists = []struct{ title, path string }{
	{"Домены", "lists/list-general-user.txt"},
	{"Исключения доменов", "lists/list-exclude-user.txt"},
	{"Исключения IP и подсетей", "lists/ipset-exclude-user.txt"},
}
var domainLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func normalizeEntry(text string, ip bool) (string, error) {
	text = strings.TrimSpace(text)
	if ip {
		if a, err := netip.ParseAddr(text); err == nil && a.Zone() == "" {
			return a.String(), nil
		}
		if p, err := netip.ParsePrefix(text); err == nil {
			if p.Bits() == p.Addr().BitLen() {
				return p.Addr().String(), nil
			}
			if p != p.Masked() {
				return "", fmt.Errorf("Укажите адрес сети %s", p.Masked())
			}
			return p.String(), nil
		}
		return "", errors.New("Нужен IP или подсеть CIDR")
	}
	text = strings.TrimSuffix(strings.ToLower(text), ".")
	labels := strings.Split(text, ".")
	if len(text) > 253 || len(labels) < 2 || !strings.ContainsAny(labels[len(labels)-1], "abcdefghijklmnopqrstuvwxyz") {
		return "", errors.New("Введите домен, например example.org")
	}
	for _, part := range labels {
		if !domainLabel.MatchString(part) {
			return "", errors.New("Нужен домен без URL, пути и пробелов (ASCII или Punycode)")
		}
	}
	return text, nil
}

type listEditor struct {
	index         int
	original      string
	lines         []string
	input, action string
	shown         []int
	query         string
}

func loadList(i int) (*listEditor, error) {
	data, err := os.ReadFile(userLists[i].path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	l := &listEditor{index: i, original: string(data)}
	if len(data) > 0 {
		l.lines = strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	}
	l.filter()
	return l, nil
}
func (l *listEditor) filter() {
	l.shown = nil
	for i, line := range l.lines {
		v := strings.TrimSpace(line)
		if v != "" && !strings.HasPrefix(v, "#") && !strings.HasPrefix(v, ";") && strings.Contains(strings.ToLower(v), strings.ToLower(l.query)) {
			l.shown = append(l.shown, i)
		}
	}
}
func (l *listEditor) commit(pos int) error {
	idx := -1
	if l.action == "edit" || l.action == "delete" {
		if pos < 0 || pos >= len(l.shown) {
			return errors.New("Нет записи")
		}
		idx = l.shown[pos]
	}
	lines := append([]string(nil), l.lines...)
	if l.action == "delete" {
		lines = append(lines[:idx], lines[idx+1:]...)
	} else {
		v, err := normalizeEntry(l.input, l.index == 2)
		if err != nil {
			return err
		}
		for i, s := range lines {
			other, _ := normalizeEntry(s, l.index == 2)
			if i != idx && other == v {
				return fmt.Errorf("Дубликат в строке %d", i+1)
			}
		}
		if idx < 0 {
			lines = append(lines, v)
		} else {
			lines[idx] = v
		}
	}
	lock, err := lockProject()
	if err != nil {
		return err
	}
	defer lock.Close()
	file := userLists[l.index].path
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if string(data) != l.original {
		return errors.New("Файл изменён извне. Откройте список заново")
	}
	content := strings.Join(lines, "\n")
	if len(lines) > 0 {
		content += "\n"
	}
	f, err := os.CreateTemp("lists", ".entry-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0644); err == nil {
		_, err = f.WriteString(content)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), file); err != nil {
		return err
	}
	l.original = content
	l.lines = lines
	l.action = ""
	l.query = ""
	l.filter()
	return nil
}
func (m *model) listKey(k, text string) bool {
	l := m.editor
	if l == nil {
		return false
	}
	if l.action != "" {
		switch k {
		case "esc":
			l.action = ""
			m.notice = ""
		case "enter":
			if l.action == "search" {
				l.query = l.input
				l.filter()
				l.action = ""
				m.pos = 0
				m.notice = ""
				return true
			}
			adding := l.action == "add"
			if err := l.commit(m.pos); err != nil {
				m.notice = err.Error()
				return true
			}
			if adding {
				m.pos = len(l.shown) - 1
			}
			m.pos = max(0, min(m.pos, len(l.shown)-1))
			m.notice = "Сохранено · перезапустите службу для применения"
		case "backspace":
			r := []rune(l.input)
			if len(r) > 0 {
				l.input = string(r[:len(r)-1])
			}
			m.notice = ""
		case "ctrl+u":
			if l.action != "delete" {
				l.input = ""
			}
		default:
			if l.action != "delete" && len(l.input)+len(text) <= 512 && !strings.ContainsAny(text, "\n\r") {
				l.input += text
				m.notice = ""
			}
		}
		return true
	}
	switch k {
	case "esc":
		if l.query != "" {
			l.query = ""
			l.filter()
			m.pos = 0
		} else {
			m.pos = l.index
			m.editor = nil
		}
	case "a", "/":
		l.input = ""
		l.action = "add"
		if k == "/" {
			l.action = "search"
		}
	case "e", "enter", "d", "delete":
		if m.pos < len(l.shown) {
			l.action = "edit"
			l.input = l.lines[l.shown[m.pos]]
			if k == "d" || k == "delete" {
				l.action = "delete"
			}
		} else if k == "enter" {
			l.action = "add"
			l.input = ""
		}
	default:
		return false
	}
	m.notice = ""
	return true
}
func (m *model) listScreen() screen {
	s := screen{title: "Пользовательские списки", help: "Enter открыть список"}
	l := m.editor
	if l == nil {
		for _, f := range userLists {
			s.items = append(s.items, f.title)
		}
		return s
	}
	s.title = userLists[l.index].title + fmt.Sprintf(" · %d", len(l.shown))
	s.help = "a добавить   e изменить   d удалить   / найти   Esc назад"
	if l.query != "" {
		s.intro = append(s.intro, "Поиск: "+clean(l.query))
	}
	if l.action != "" {
		label := map[string]string{"edit": "Изменить", "add": "Добавить", "search": "Найти", "delete": "Удалить?"}[l.action]
		s.intro = append(s.intro, aqua.Render(label+": "+clean(l.input)+"▏"))
		s.help = "Enter подтвердить   Esc отменить"
	}
	for _, idx := range l.shown {
		s.items = append(s.items, clean(l.lines[idx]))
	}
	if len(l.shown) == 0 {
		s.intro = append(s.intro, "Нет записей · a добавить")
	}
	return s
}
