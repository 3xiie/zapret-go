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
			info += fmt.Sprintf(tr(" · %.1f MiB"), float64(rss)*float64(os.Getpagesize())/(1<<20))
		}
	}
	return info
}
func mode(dpi bool) string {
	if dpi {
		return tr("DPI · TCP 16–20 KB")
	}
	return "HTTP · TLS 1.2 / 1.3 · ping"
}
func (m *model) screen() screen {
	s := screen{title: tr(sections[m.page]), help: tr("↑↓ select   Enter activate")}
	w := m.width()
	if m.document != "" {
		s.title = m.caption
		s.items = strings.Split(ansi.Hardwrap(clean(m.document), w-3, true), "\n")
		s.help = tr("↑↓ scroll   PgUp/PgDn page   Esc back")
		return s
	}
	switch m.page {
	case lists:
		return m.listScreen()
	case home:
		if m.recoverable {
			s.intro = []string{amber.Render(tr("Interrupted test detected.")), tr("Restore the previous service state?")}
			s.items = []string{tr("Open diagnostics"), tr("Restore state")}
			return s
		}
		action := tr("Start")
		state := muted.Render(tr("○ Stopped"))
		if m.active {
			action = tr("Stop")
			state = green.Render(tr("● Running"))
			state += "  " + processInfo()
		}
		s.intro = []string{state, "", muted.Render(tr("Profile     ")) + white.Render(value(m.rows[0])), muted.Render(tr("Filters     ")) + tr(value(m.rows[1])) + " · IPSet " + tr(value(m.rows[2])), muted.Render("YouTube WS  ") + tr(value(m.rows[3])), ""}
		if m.h >= 19 {
			fw := "auto"
			if data, err := os.ReadFile(".state/applied.fwtype"); err == nil {
				fw = clean(strings.TrimSpace(string(data)))
			}
			s.intro[1] = muted.Render(tr("Engine      ")) + "nfqws2 · " + fw
		}
		if m.h < 17 {
			s.intro = []string{state, tr("Profile: ") + value(m.rows[0])}
		}
		s.items = []string{action, tr("Restart"), tr("Test strategies"), tr("Change strategy")}
		s.help = tr("Enter select   r restart   t test")
	case profiles:
		s.intro = []string{muted.Render(tr("Enter saves the profile for the next start")), ""}
		for i, name := range m.rows[0].values {
			mark := "  "
			if i == m.rows[0].index {
				mark = green.Render("● ")
			}
			s.items = append(s.items, mark+name)
		}
	case options:
		for _, r := range m.rows[1:] {
			s.items = append(s.items, fmt.Sprintf("%-18s ‹ %s ›", tr(r.label), tr(value(r))))
		}
		s.items = append(s.items, fmt.Sprintf("%-18s ‹ %s ›  F2", tr("Language"), tr("EN")), tr("Save settings"))
		s.help = tr("←→ change   s save")
	case diagnostics:
		s.items = []string{tr("Check profile without starting"), tr("System diagnostics"), tr("Update IPSet list"), tr("Download hosts for review")}
	case history:
		for _, p := range m.reports {
			s.items = append(s.items, filepath.Base(p))
		}
		if len(s.items) == 0 {
			s.intro = []string{muted.Render(tr("No reports yet. Press t to run tests."))}
		}
	case tests:
		switch m.stage {
		case setup:
			s.items = []string{tr("Mode   ‹ ") + mode(m.dpi) + " ›", aqua.Render(fmt.Sprintf(tr("Run tests · %d of %d"), len(m.picks()), len(m.selected))), tr("Select all / clear selection")}
			mark := "[ ]"
			if m.compare {
				mark = green.Render("[✓]")
			}
			s.items = append(s.items, mark+tr(" Compare without zapret"))
			for i, b := range m.selected {
				mark := "[ ]"
				if b {
					mark = green.Render("[✓]")
				}
				s.items = append(s.items, fmt.Sprintf("%s %2d  %s", mark, i+1, m.rows[0].values[i]))
			}
			s.help = tr("Space toggle   a all   / numbers   F5 run")
			if m.editing {
				s.intro = []string{tr("Numbers: ") + m.rangeText + "▏"}
				s.help = tr("1,3-5 or 0 for all   Enter apply   Esc back")
			}
		case confirm:
			s.title = tr("Confirm test")
			s.intro = []string{white.Render(mode(m.dpi)), fmt.Sprintf(tr("Strategies: %d · sudo required"), len(m.picks())), amber.Render(tr("Network rules will change temporarily."))}
			if m.dpi {
				s.intro = append(s.intro, tr("IPSet: any · 64 KiB POST per protocol"))
			}
			if m.compare {
				s.intro = append(s.intro, tr("Baseline runs with zapret stopped."))
			}
			s.intro = append(s.intro, tr("Service state will be restored after testing."))
			s.items = []string{tr("Back"), tr("Start testing")}
		case running, finished:
			if m.stage == running {
				bar := max(5, min(44, w-14))
				pct := 100 * m.done / max(1, m.total)
				filled := bar * pct / 100
				s.intro = []string{m.spin.View() + " " + m.phase, aqua.Render(strings.Repeat("━", filled)) + muted.Render(strings.Repeat("─", bar-filled)) + fmt.Sprintf(" %3d%%  %s", pct, time.Since(m.started).Round(time.Second))}
				s.help = tr("Esc cancel and restore previous state")
			} else {
				s.title = tr("Strategy ranking")
				best := tr("No successful HTTP checks")
				if len(m.progress.rows) > 0 && m.done == m.total && m.total > 0 {
					r := m.progress.rows[0]
					if !r.failed && r.score() > 0 {
						best = tr("Best: ") + r.name
					}
				} else {
					best = tr("Test incomplete")
				}
				s.intro = []string{aqua.Render(best)}
				s.help = tr("Enter report   Esc new test")
			}
			extra := 0
			if m.measured {
				extra = 6
				s.intro = append(s.intro, muted.Render(baselineLabel(m.baseline)))
			}
			narrow := w < 49+extra
			nameWidth := max(9, w-37-extra)
			heading := "  " + fit(tr("Strategy"), nameWidth) + tr("   HTTP TLS1.2 TLS1.3   Ping Score")
			if narrow {
				nameWidth = max(8, w-20-extra)
				heading = "  " + fit(tr("Strategy"), nameWidth) + tr("     OK  Score")
			}
			if m.measured {
				heading += "     Δ"
			}
			s.intro = append(s.intro, muted.Render(heading))
			for _, r := range m.progress.rows {
				name := strings.TrimPrefix(r.name, "general ")
				line := fit(name, nameWidth)
				if r.failed {
					line += red.Render(tr("   Error"))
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
				s.items = []string{tr("Back to selection")}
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
		v.Content = ansi.Truncate(tr("Minimum 38×14 · q quit"), max(1, w), "")
		return v
	}
	s := m.screen()
	side := m.side()
	cap := m.capacity(s)
	off := m.offset(s)
	state := muted.Render(tr("○ stopped"))
	if m.active {
		state = green.Render(tr("● running"))
	}
	if m.stage == running {
		state = aqua.Render(tr("● testing"))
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
				nav = fmt.Sprintf("  %d  %s", i+1, tr(sections[i]))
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
	footer := "F2 EN/RU   " + tr("Tab sections   1–7 jump   q quit")
	if m.page == tests && m.stage == finished && m.document == "" {
		footer = s.help
	}
	if m.stage == running {
		footer = tr("Esc cancel · wait for recovery")
	} else if m.dirty {
		footer = tr("s save changes   q quit without saving")
	}
	lines = append(lines, rule, "  "+fit(note, w-2), "  "+muted.Render(fit(footer, w-2)))
	v.Content = strings.Join(lines, "\n")
	return v
}
