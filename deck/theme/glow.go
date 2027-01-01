package theme

import (
	"cmp"
	"math"
	"time"

	"github.com/charmbracelet/lipgloss"
)

const (
	GlowPeriod = 2 * time.Second
	GlowLow    = 0.3 // at its dimmest: as much of the blue over the background
	glowRise   = 0.7 // of GlowPeriod, lighting up; the rest, dimming (steeper)
)

// Glows: false: the row blinks instead.
func Glows() bool { return GlowFrom != "" && GlowTones[""] != "" }

// Glow: how lit a row is; 0: not glowing.
type Glow float64

// GlowFaint: how much of its color something faint keeps, glowing
const GlowFaint = 0.5

// a faint s keeps GlowFaint of its color first
func Glowed(s lipgloss.Style, g Glow) lipgloss.Style {
	if g == 0 {
		return s
	}
	c := ""
	switch fg := s.GetForeground().(type) {
	case lipgloss.Color:
		c = cmp.Or(GlowTones[string(fg)], string(fg))
	case lipgloss.NoColor:
		c = GlowTones[""]
	}
	if s.GetFaint() {
		c = Blend(c, GlowFrom, GlowFaint)
	}
	if c = Blend(c, GlowFrom, float64(g)); c == "" {
		return s
	}
	return s.UnsetFaint().Foreground(lipgloss.Color(c))
}

func GlowAt(t time.Time) float64 {
	phase := float64(t.UnixMilli()%GlowPeriod.Milliseconds()) / float64(GlowPeriod.Milliseconds())
	lit := (1 - math.Cos(math.Pi*phase/glowRise)) / 2
	if phase > glowRise {
		lit = (1 + math.Cos(math.Pi*(phase-glowRise)/(1-glowRise))) / 2
	}
	return GlowLow + (1-GlowLow)*lit
}
