package main

import (
	"cmp"
	"deck/board"
	"deck/ui"
	"math"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Without the theme's blue (an old theme): dimmed, still; a row to mark done
// blinks instead.

const (
	glowPeriod = 2 * time.Second
	glowFPS    = 12
	glowLow    = 0.3 // at its dimmest: as much of the blue over the background
	glowRise   = 0.7 // of glowPeriod, lighting up; the rest, dimming (steeper)
)

type glowMsg time.Time

func (m *model) glowing() bool {
	if m.rowsGlow() {
		return true
	}
	r := m.selected()
	if ui.GlowTo == "" || ui.GlowFrom == "" || !m.detailShown() || m.shownTab() != tabAgent || r == nil {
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
	return listW > 0 && shippedGlows() && (m.verifyingAny() || slices.ContainsFunc(m.visible, func(r *board.Row) bool { return rowGlows(r) || m.subagents(ownRow(r)) > 0 }))
}

func rowGlows(r *board.Row) bool {
	return r.Blink || agentWorks(ownRow(r)) || r.Number != 0 && r.Ticket == nil && r.Issue == nil && checksRunning(r)
}

// pulsing: s at this point of its pulse, for what's under way: smooth in the
// theme's colors; without them, faint every other second.
func (m *model) pulsing(s lipgloss.Style) lipgloss.Style {
	if !shippedGlows() {
		return s.Faint(m.now.Unix()%2 == 1)
	}
	return glowed(s, glow(glowAt(m.glowNow())))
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
	if ui.GlowTo == "" || ui.GlowFrom == "" {
		return ui.Blue.Faint(true)
	}
	return ui.Fg(ui.Blend(ui.GlowTo, ui.GlowFrom, glowAt(m.glowNow())))
}

// pulsed: the label in its glow, the hint after it dim, grey, in step.
func (m *model) pulsed(label, hint string) string {
	drawn := m.thinkingStyle().Render(label)
	if hint == "" {
		return drawn
	}
	g := glow(0) // no glow for the label: none
	if ui.GlowTo != "" && ui.GlowFrom != "" {
		g = glow(glowAt(m.glowNow()))
	}
	return drawn + glowed(ui.Dim, g).Render(hint)
}

// shippedGlows: false: the row blinks instead.
func shippedGlows() bool { return ui.GlowFrom != "" && ui.GlowTones[""] != "" }

// glow: how lit a row is; 0: not glowing.
type glow float64

func (m *model) shippedGlow(r *board.Row) glow {
	if !r.Blink || !shippedGlows() {
		return 0
	}
	return glow(glowAt(m.glowNow()))
}

// glowFaint: how much of its color something faint keeps, glowing
const glowFaint = 0.5

// a faint s keeps glowFaint of its color first
func glowed(s lipgloss.Style, g glow) lipgloss.Style {
	if g == 0 {
		return s
	}
	c := ""
	switch fg := s.GetForeground().(type) {
	case lipgloss.Color:
		c = cmp.Or(ui.GlowTones[string(fg)], string(fg))
	case lipgloss.NoColor:
		c = ui.GlowTones[""]
	}
	if s.GetFaint() {
		c = ui.Blend(c, ui.GlowFrom, glowFaint)
	}
	if c = ui.Blend(c, ui.GlowFrom, float64(g)); c == "" {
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

func glowAt(t time.Time) float64 {
	phase := float64(t.UnixMilli()%glowPeriod.Milliseconds()) / float64(glowPeriod.Milliseconds())
	lit := (1 - math.Cos(math.Pi*phase/glowRise)) / 2
	if phase > glowRise {
		lit = (1 + math.Cos(math.Pi*(phase-glowRise)/(1-glowRise))) / 2
	}
	return glowLow + (1-glowLow)*lit
}
