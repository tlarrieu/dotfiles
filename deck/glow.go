package main

import (
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The Thinking… label (see agentTab): its blue eased in and out, from
// dimmed to lit and back, as long as its agent's at work: between the
// theme's blue blended into its background (see glowFrom) and the blue
// itself. Without a theme (or one from before its blue): dimmed, still

const (
	glowPeriod = 2 * time.Second // dimmed, lit, dimmed again
	glowFPS    = 12
	glowLow    = 0.3 // at its dimmest: as much of the blue over the background
	glowRise   = 0.7 // of glowPeriod, lighting up; the rest, dimming (steeper)
)

type glowMsg time.Time

// glowing: whether the Agent tab shows an agent at work, its last card
// drawn (its transcript read, a turn in it) or a prompt sent's, the
// theme's blue known
func (m *model) glowing() bool {
	r := m.selected()
	if glowTo == "" || !m.detailShown() || m.shownTab() != tabAgent || r == nil || r.Session == "" || r.Agent != "running" {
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
	if glowTo == "" {
		return blue.Faint(true)
	}
	at := m.glowAt
	if at.IsZero() {
		at = m.now
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(blend(glowTo, glowFrom, glowAt(at))))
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
