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

// The Thinking… label (see agentTab): its blue eased in and out, from
// dimmed to lit and back, as long as its agent's at work: between the
// theme's blue blended into its background (see glowFrom) and the blue
// itself. Without a theme (or one from before its blue): dimmed, still.
// A ticket to mark done (Blink, see board.Ticket.Ready): its whole row
// alike, each part in its own color (see glowed); without it, its row
// blinking instead (see row)

const (
	glowPeriod = 2 * time.Second // dimmed, lit, dimmed again
	glowFPS    = 12
	glowLow    = 0.3 // at its dimmest: as much of the blue over the background
	glowRise   = 0.7 // of glowPeriod, lighting up; the rest, dimming (steeper)
)

type glowMsg time.Time

// glowing: whether a row to mark done is shown, its glow known (see
// shippedGlows), or the Agent tab shows an agent at work, its last card
// drawn (its transcript read, a turn in it) or a prompt sent's, or one
// on its way, its first prompt's card, the theme's blue known
func (m *model) glowing() bool {
	if shippedGlows() && slices.ContainsFunc(m.visible, func(r *board.Row) bool { return r.Blink }) {
		return true
	}
	r := m.selected()
	if glowTo == "" || glowFrom == "" || !m.detailShown() || m.shownTab() != tabAgent || r == nil {
		return false
	}
	if r.Session == "" { // (on its way, its first prompt's card: see agentContent)
		return m.eggFor(r) == eggSpawning
	}
	if r.Agent != "running" {
		return false
	}
	log := m.logs[r.Session]
	return log != nil && log.err == "" && len(log.entries) > 0 || m.sending(r.Session) >= 0 // (its prompt sent's card: see promptTail)
}

// glowTick: its next frame, glowing (one at a time)
func (m *model) glowTick() tea.Cmd {
	if m.glowArmed || !m.glowing() {
		return nil
	}
	m.glowArmed = true
	return tea.Tick(time.Second/glowFPS, func(t time.Time) tea.Msg { return glowMsg(t) })
}

// thinkingStyle: the label's, now: eased (a cosine) between dimmed and
// lit; no theme's blue: dimmed
func (m *model) thinkingStyle() lipgloss.Style {
	if glowTo == "" || glowFrom == "" {
		return blue.Faint(true)
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(blend(glowTo, glowFrom, glowAt(m.glowNow()))))
}

// shippedGlows: whether a ticket to mark done glows (the theme's
// background and foreground known), else blinks
func shippedGlows() bool { return glowFrom != "" && glowTones[""] != "" }

// glow: how lit a row glowing is (see glowAt), 0 for one not glowing
type glow float64

// shippedGlow: a row's glow, now: a row to mark done's eased as the
// Thinking… label; none for any other row, or without the theme's colors
// (blinking instead)
func (m *model) shippedGlow(r *board.Row) glow {
	if !r.Blink || !shippedGlows() {
		return 0
	}
	return glow(glowAt(m.glowNow()))
}

// glowFaint: how much of its color something faint keeps, glowing
const glowFaint = 0.5

// glowed: s glowing at g: its own color (the theme's, for a terminal's;
// the foreground, for none; glowFaint of it, faint) blended into the
// background by g, its faintness gone; s itself, not glowing or its
// color unknown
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

// glowNow: the glow's time: its last frame's, else the clock's
func (m *model) glowNow() time.Time {
	if m.glowAt.IsZero() {
		return m.now
	}
	return m.glowAt
}

// glowAt: how much of the blue the label has at t: glowLow, eased up to
// all of it (over glowRise of glowPeriod), then down again, quicker (a
// half cosine each way)
func glowAt(t time.Time) float64 {
	phase := float64(t.UnixMilli()%glowPeriod.Milliseconds()) / float64(glowPeriod.Milliseconds())
	lit := (1 - math.Cos(math.Pi*phase/glowRise)) / 2
	if phase > glowRise {
		lit = (1 + math.Cos(math.Pi*(phase-glowRise)/(1-glowRise))) / 2
	}
	return glowLow + (1-glowLow)*lit
}
