package main

import (
	"deck/board"
	"deck/theme"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Without the theme's blue (an old theme): dimmed, still; a row to mark done
// blinks instead.

const glowFPS = 12

type glowMsg time.Time

func (m *model) glowing() bool {
	if m.rowsGlow() {
		return true
	}
	r := m.selected()
	if theme.GlowTo == "" || theme.GlowFrom == "" || !m.detailShown() || m.shownTab() != tabAgent || r == nil {
		return false
	}
	if r.Session == "" {
		return m.eggFor(r) == eggSpawning
	}
	if r.Agent != "running" {
		return false
	}
	log := m.logs[r.Session]
	return log != nil && log.err == "" && len(log.entries) > 0 || m.sending(r.Session) >= 0
}

// rowsGlow: a row to mark done, or one's face or subagents pulsing, in the list
// shown.
func (m *model) rowsGlow() bool {
	listW, _ := m.panes()
	return listW > 0 && theme.Glows() && (m.verifyingAny() || slices.ContainsFunc(m.visible, func(r *board.Row) bool { return rowGlows(r) || m.subagents(ownRow(r)) > 0 }))
}

func rowGlows(r *board.Row) bool {
	return r.Blink || agentWorks(ownRow(r)) || r.Number != 0 && r.Ticket == nil && r.Issue == nil && checksRunning(r)
}

// pulsing: s at this point of its pulse, for what's under way: smooth in the
// theme's colors; without them, faint every other second.
func (m *model) pulsing(s lipgloss.Style) lipgloss.Style {
	if !theme.Glows() {
		return s.Faint(m.now.Unix()%2 == 1)
	}
	return theme.Glowed(s, theme.Glow(theme.GlowAt(m.glowNow())))
}

func plainly(s lipgloss.Style) lipgloss.Style { return s }

// glowTick: a next frame, one at a time, while glowing.
func (m *model) glowTick() tea.Cmd {
	if m.glowArmed || !m.glowing() {
		return nil
	}
	m.glowArmed = true
	return tea.Tick(time.Second/glowFPS, func(t time.Time) tea.Msg { return glowMsg(t) })
}

func (m *model) thinkingStyle() lipgloss.Style {
	if theme.GlowTo == "" || theme.GlowFrom == "" {
		return theme.Blue.Faint(true)
	}
	return theme.Fg(theme.Blend(theme.GlowTo, theme.GlowFrom, theme.GlowAt(m.glowNow())))
}

// pulsed: the label in its glow, the hint after it dim, grey, in step.
func (m *model) pulsed(label, hint string) string {
	drawn := m.thinkingStyle().Render(label)
	if hint == "" {
		return drawn
	}
	g := theme.Glow(0) // no glow for the label: none
	if theme.GlowTo != "" && theme.GlowFrom != "" {
		g = theme.Glow(theme.GlowAt(m.glowNow()))
	}
	return drawn + theme.Glowed(theme.Dim, g).Render(hint)
}

func (m *model) shippedGlow(r *board.Row) theme.Glow {
	if !r.Blink || !theme.Glows() {
		return 0
	}
	return theme.Glow(theme.GlowAt(m.glowNow()))
}

func (m *model) glowNow() time.Time {
	if m.glowAt.IsZero() {
		return m.now
	}
	return m.glowAt
}
