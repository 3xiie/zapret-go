package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func ink(hex string) lg.Style { return lg.NewStyle().Foreground(lg.Color(hex)) }

var (
	aqua  = ink("#66D9D0").Bold(true)
	muted = ink("#93A4BF")
	white = ink("#E0E9F8").Bold(true)
	green = ink("#92DA98")
	amber = ink("#EBC277")
	red   = ink("#F58C96")
	focus = ink("#DDFCF8").Background(lg.Color("#204951")).Bold(true)
)

type screen struct {
	title        string
	intro, items []string
	help         string
}

func (m *model) side() int {
	if m.w >= 76 {
		return 21
	}
	return 0
}
func (m *model) width() int            { return max(12, m.w-m.side()-4) }
func (m *model) capacity(s screen) int { return max(1, m.h-6-len(s.intro)) }
func (m *model) offset(s screen) int {
	cap := m.capacity(s)
	if m.document != "" {
		return max(0, min(len(s.items)-cap, m.pos))
	}
	return max(0, min(len(s.items)-cap, m.pos-cap+1))
}
func fit(s string, width int) string {
	v := ansi.Truncate(s, max(width, 0), "…")
	return v + strings.Repeat(" ", max(0, width-lg.Width(v)))
}
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' || r >= 127 && r < 160 {
			return ' '
		}
		return r
	}, ansi.Strip(text))
}
func value(r setting) string { return r.values[r.index] }
func processInfo() string {
	data, err := os.ReadFile(".state/nfqws2.pid")
	if err != nil {
		return ""
	}
	var pid int
	if _, err = fmt.Sscan(string(data), &pid); err != nil || pid < 1 {
		return ""
	}
	info := fmt.Sprintf("PID %d", pid)
	if stat, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err == nil {
		info += " · " + time.Since(stat.ModTime()).Round(time.Second).String()
	}
	if mem, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid)); err == nil {
		var total, rss int64
		if _, err = fmt.Sscan(string(mem), &total, &rss); err == nil {
			info += fmt.Sprintf(" · %.1f МиБ", float64(rss)*float64(os.Getpagesize())/(1<<20))
		}
	}
	return info
}
func mode(dpi bool) string {
	if dpi {
		return "DPI · TCP 16–20 КБ"
	}
	return "HTTP · TLS 1.2 / 1.3 · ping"
}
func (m *model) screen() screen {
	s := screen{title: sections[m.page], help: "↑↓ выбор   Enter действие"}
	w := m.width()
	if m.document != "" {
		s.title = m.caption
		s.items = strings.Split(ansi.Hardwrap(clean(m.document), w-3, true), "\n")
		s.help = "↑↓ прокрутка   PgUp/PgDn страницы   Esc назад"
		return s
	}
	switch m.page {
	case lists:
		return m.listScreen()
	case home:
		if m.recoverable {
			s.intro = []string{amber.Render("Обнаружен прерванный тест."), "Восстановить прежнее состояние службы?"}
			s.items = []string{"Открыть диагностику", "Восстановить состояние"}
			return s
		}
		action := "Запустить"
		state := muted.Render("○ Остановлен")
		if m.active {
			action = "Остановить"
			state = green.Render("● Работает")
			state += "  " + processInfo()
		}
		s.intro = []string{state, "", muted.Render("Профиль     ") + white.Render(value(m.rows[0])), muted.Render("Фильтры     ") + value(m.rows[1]) + " · IPSet " + value(m.rows[2]), muted.Render("YouTube WS  ") + value(m.rows[3]), ""}
		if m.h >= 19 {
			fw := "auto"
			if data, err := os.ReadFile(".state/applied.fwtype"); err == nil {
				fw = clean(strings.TrimSpace(string(data)))
			}
			s.intro[1] = muted.Render("Движок      ") + "nfqws2 · " + fw
		}
		if m.h < 17 {
			s.intro = []string{state, "Профиль: " + value(m.rows[0])}
		}
		s.items = []string{action, "Перезапустить", "Тесты стратегий", "Сменить стратегию"}
		s.help = "Enter действие   r рестарт   t тесты"
	case profiles:
		s.intro = []string{muted.Render("Enter сохранит профиль для следующего запуска"), ""}
		for i, name := range m.rows[0].values {
			mark := "  "
			if i == m.rows[0].index {
				mark = green.Render("● ")
			}
			s.items = append(s.items, mark+name)
		}
	case options:
		for _, r := range m.rows[1:] {
			s.items = append(s.items, fmt.Sprintf("%-18s ‹ %s ›", r.label, value(r)))
		}
		s.items = append(s.items, "Сохранить настройки")
		s.help = "←→ изменить   s сохранить"
	case diagnostics:
		s.items = []string{"Проверить профиль без запуска", "Диагностика системы", "Обновить список IPSet", "Скачать hosts для просмотра"}
	case history:
		for _, p := range m.reports {
			s.items = append(s.items, filepath.Base(p))
		}
		if len(s.items) == 0 {
			s.intro = []string{muted.Render("Отчётов пока нет. Нажмите t для запуска тестов.")}
		}
	case tests:
		switch m.stage {
		case setup:
			s.items = []string{"Режим   ‹ " + mode(m.dpi) + " ›", aqua.Render(fmt.Sprintf("Начать проверку · %d из %d", len(m.picks()), len(m.selected))), "Выбрать все / снять выбор"}
			mark := "[ ]"
			if m.compare {
				mark = green.Render("[✓]")
			}
			s.items = append(s.items, mark+" Сравнить без zapret")
			for i, b := range m.selected {
				mark := "[ ]"
				if b {
					mark = green.Render("[✓]")
				}
				s.items = append(s.items, fmt.Sprintf("%s %2d  %s", mark, i+1, m.rows[0].values[i]))
			}
			s.help = "Space выбор   a все   / номера   F5 старт"
			if m.editing {
				s.intro = []string{"Номера: " + m.rangeText + "▏"}
				s.help = "1,3-5 или 0 для всех   Enter принять   Esc назад"
			}
		case confirm:
			s.title = "Подтвердите проверку"
			s.intro = []string{white.Render(mode(m.dpi)), fmt.Sprintf("Стратегий: %d · понадобится sudo", len(m.picks())), amber.Render("Временно изменятся сетевые правила.")}
			if m.dpi {
				s.intro = append(s.intro, "IPSet: any · POST 64 КиБ на протокол")
			}
			if m.compare {
				s.intro = append(s.intro, "Сперва замер с остановкой zapret.")
			}
			s.intro = append(s.intro, "После теста восстановим состояние службы.")
			s.items = []string{"Назад", "Начать тестирование"}
		case running, finished:
			if m.stage == running {
				bar := max(5, min(44, w-14))
				pct := 100 * m.done / max(1, m.total)
				filled := bar * pct / 100
				s.intro = []string{m.spin.View() + " " + m.phase, aqua.Render(strings.Repeat("━", filled)) + muted.Render(strings.Repeat("─", bar-filled)) + fmt.Sprintf(" %3d%%  %s", pct, time.Since(m.started).Round(time.Second))}
				s.help = "Esc отменить и восстановить состояние"
			} else {
				s.title = "Рейтинг стратегий"
				best := "Нет успешных HTTP-проверок"
				if len(m.progress.rows) > 0 && m.done == m.total && m.total > 0 {
					r := m.progress.rows[0]
					if !r.failed && r.score() > 0 {
						best = "Лучшая: " + r.name
					}
				} else {
					best = "Проверка не завершена"
				}
				s.intro = []string{aqua.Render(best)}
				s.help = "Enter отчёт   Esc новая проверка"
			}
			extra := 0
			if m.measured {
				extra = 6
				s.intro = append(s.intro, muted.Render(baselineLabel(m.baseline)))
			}
			narrow := w < 49+extra
			nameWidth := max(9, w-37-extra)
			heading := "  " + fit("Стратегия", nameWidth) + "   HTTP TLS1.2 TLS1.3   Ping  Итог"
			if narrow {
				nameWidth = max(8, w-20-extra)
				heading = "  " + fit("Стратегия", nameWidth) + "     OK   Итог"
			}
			if m.measured {
				heading += "     Δ"
			}
			s.intro = append(s.intro, muted.Render(heading))
			for _, r := range m.progress.rows {
				name := strings.TrimPrefix(r.name, "general ")
				line := fit(name, nameWidth)
				if r.failed {
					line += red.Render("   Ошибка")
				} else {
					if narrow {
						line += fmt.Sprintf(" %6d", r.score())
					} else {
						for i, total := range r.total {
							cell := "—"
							if total > 0 {
								cell = fmt.Sprintf("%d/%d", r.ok[i], total)
							}
							line += fmt.Sprintf("%7s", cell)
						}
					}
					color := green
					if r.percent() < 100 {
						color = amber
					}
					if r.score() == 0 {
						color = red
					}
					if r.total[0] == 0 {
						line += "     —"
					} else {
						line += color.Render(fmt.Sprintf(" %4d%%", r.percent()))
					}
				}
				if m.measured && !r.failed && r.total[0] == m.baseline.total[0] {
					diff := r.score() - m.baseline.score()
					c := muted
					if diff > 0 {
						c = green
					} else if diff < 0 {
						c = red
					}
					line += c.Render(fmt.Sprintf("%+6d", diff))
				}
				s.items = append(s.items, line)
			}
			if m.stage == finished && len(s.items) == 0 {
				s.items = []string{"Вернуться к выбору"}
			}
		}
	}
	return s
}
func (m *model) View() tea.View {
	w, h := m.w, m.h
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if w < 38 || h < 14 {
		v.Content = ansi.Truncate("Нужно 38×14 или больше · q выход", max(1, w), "")
		return v
	}
	s := m.screen()
	side := m.side()
	cap := m.capacity(s)
	off := m.offset(s)
	state := muted.Render("○ остановлен")
	if m.active {
		state = green.Render("● работает")
	}
	if m.stage == running {
		state = aqua.Render("● проверка")
	}
	title := "  " + aqua.Render("ZAPRET") + muted.Render(" / Linux")
	if side == 0 {
		title += fmt.Sprintf("  %d/7", m.page+1)
	}
	rule := muted.Render(strings.Repeat("─", w))
	lines := []string{fit(title, w-lg.Width(state)-2) + state + "  ", rule}
	for y := 2; y < h-3; y++ {
		left := ""
		if side > 0 {
			nav := ""
			i := y - 3
			if i >= 0 && i < len(sections) {
				nav = fmt.Sprintf("  %d  %s", i+1, sections[i])
				if i == m.page {
					nav = aqua.Render(nav)
				} else {
					nav = muted.Render(nav)
				}
			}
			left = fit(nav, side-1) + muted.Render("│")
		}
		text := ""
		j := y - 3
		switch {
		case y == 2:
			text = white.Render(s.title)
			if len(s.items) > cap {
				text += muted.Render(fmt.Sprintf("  %d/%d", m.pos+1, len(s.items)))
			}
		case j < len(s.intro):
			text = s.intro[j]
		default:
			i := j - len(s.intro) + off
			if i < len(s.items) {
				text = "  " + s.items[i]
				if i == m.pos && m.document == "" && m.stage != running {
					text = focus.Render(fit("› "+ansi.Strip(s.items[i]), m.width()))
				}
			}
		}
		lines = append(lines, left+"  "+fit(text, m.width())+"  ")
	}
	note := muted.Render(s.help)
	if m.notice != "" {
		note = amber.Render(strings.ReplaceAll(clean(m.notice), "\n", " "))
	}
	if m.busy {
		note = m.spin.View() + " " + note
	}
	footer := "Tab разделы   1–7 переход   q выход"
	if m.page == tests && m.stage == finished && m.document == "" {
		footer = s.help
	}
	if m.stage == running {
		footer = "Esc отменить · дождитесь восстановления"
	} else if m.dirty {
		footer = "s сохранить изменения   q выйти без сохранения"
	}
	lines = append(lines, rule, "  "+fit(note, w-2), "  "+muted.Render(fit(footer, w-2)))
	v.Content = strings.Join(lines, "\n")
	return v
}
