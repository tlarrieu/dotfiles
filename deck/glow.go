package main

import (
	"cmp"
	"math"
	"slices"
	"time"

	"deck/board"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The Thinking label's blue eases in and out while its agent works, between
// the theme's blue blended into the background and the blue itself. No
// theme, or one from before its blue: dimmed, still. A ticket to mark done
// (Blink) glows its row, or blinks without the theme's colors.

const (
	glowPeriod = 2 * time.Second
	glowFPS    = 12
	glowLow    = 0.3 // at its dimmest: as much of the blue over the background
	glowRise   = 0.7 // of glowPeriod, lighting up; the rest, dimming (steeper)
)

type glowMsg time.Time

// glowing: a row to mark done shown and glowing; or the Agent tab's agent at
// work: a card drawn, a prompt sent, or one on its way.
func (m *model) glowing() bool {
	if shippedGlows() && slices.ContainsFunc(m.visible, func(r *board.Row) bool { return r.Blink }) {
		return true
	}
	r := m.selected()
	if glowTo == "" || glowFrom == "" || !m.detailShown() || m.shownTab() != tabAgent || r == nil {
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

// glowTick: a next frame, one at a time, while glowing.
func (m *model) glowTick() tea.Cmd {
	if m.glowArmed || !m.glowing() {
		return nil
	}
	m.glowArmed = true
	return tea.Tick(time.Second/glowFPS, func(t time.Time) tea.Msg { return glowMsg(t) })
}

func (m *model) thinkingStyle() lipgloss.Style {
	if glowTo == "" || glowFrom == "" {
		return blue.Faint(true)
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(blend(glowTo, glowFrom, glowAt(m.glowNow()))))
}

// shippedGlows: false: the row blinks instead.
func shippedGlows() bool { return glowFrom != "" && glowTones[""] != "" }

// glow: how lit a row is; 0: not glowing.
type glow float64

// shippedGlow: 0 unless a row to mark done, with the theme's colors.
func (m *model) shippedGlow(r *board.Row) glow {
	if !r.Blink || !shippedGlows() {
		return 0
	}
	return glow(glowAt(m.glowNow()))
}

// glowFaint: how much of its color something faint keeps, glowing
const glowFaint = 0.5

// glowed: s blended toward the background by g, its faintness gone; faint
// keeps glowFaint of its color first. s itself when not glowing.
func glowed(s lipgloss.Style, g glow) lipgloss.Style {
	if g == 0 {
		return s
	}
	c := ""
	switch fg := s.GetForeground().(type) {
	case lipgloss.Color:
		c = cmp.Or(glowTones[string(fg)], string(fg))
	case lipgloss.NoColor:
		c = glowTones[""]
	}
	if s.GetFaint() {
		c = blend(c, glowFrom, glowFaint)
	}
	if c = blend(c, glowFrom, float64(g)); c == "" {
		return s
	}
	return s.UnsetFaint().Foreground(lipgloss.Color(c))
}

func (m *model) glowNow() time.Time {
	if m.glowAt.IsZero() {
		return m.now
	}
	return m.glowAt
}

// glowAt: the blue at t: from glowLow up to all of it over glowRise of
// glowPeriod, then down again, quicker.
func glowAt(t time.Time) float64 {
	phase := float64(t.UnixMilli()%glowPeriod.Milliseconds()) / float64(glowPeriod.Milliseconds())
	lit := (1 - math.Cos(math.Pi*phase/glowRise)) / 2
	if phase > glowRise {
		lit = (1 + math.Cos(math.Pi*(phase-glowRise)/(1-glowRise))) / 2
	}
	return glowLow + (1-glowLow)*lit
}
