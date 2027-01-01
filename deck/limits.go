package main

import (
	"deck/agentd/wire"
	"deck/glyphs"
	"deck/theme"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// Usage limits: the account's session (five hours) and week, as its agents'
// Claude last told it. Hexagons in the bottom line; bars in /cost's dialog.

// limits: the latest told by any agent, the same account's; nil: none told.
func (m *model) limits() *wire.Limits {
	var latest *wire.Limits
	for _, a := range m.running {
		if l := a.Limits; l != nil && (latest == nil || l.At > latest.At) {
			latest = l
		}
	}
	return latest
}

func usedPct(l wire.Limit) int { return min(max(int(math.Round(l.Used*100)), 0), 100) }

// limitStyle: a limit's, by how much of it is used: past 75%, yellow;
// past 90%, red
func limitStyle(pct int) lipgloss.Style {
	switch {
	case pct >= 90:
		return theme.Red
	case pct >= 75:
		return theme.Yellow
	}
	return lipgloss.NewStyle()
}

// limitGauges: the bottom line's ("session 󰫃 3% · weekly 󰋙 0%"; "": none told), a
// hexagon each, as progress is told: its room goes to the rows and the filter
func (m *model) limitGauges() string {
	l := m.limits()
	if l == nil {
		return ""
	}
	gauge := func(label string, lim wire.Limit) string {
		pct := usedPct(lim)
		return limitStyle(pct).Faint(true).Render(fmt.Sprintf("%s %s %d%%", label, glyphs.Filled(pct), pct))
	}
	return gauge("session", l.Session) + theme.Dim.Render(" · ") + gauge("weekly", l.Week)
}

// gauged: a bar width wide at pct, its cells filled and not. Some used shows
// some filled: rounding would drop it at a narrow width.
func gauged(pct, width int) string {
	filled := (pct*width + 50) / 100
	if pct > 0 {
		filled = max(filled, 1)
	}
	return strings.Repeat(glyphs.GaugeOn, filled) + strings.Repeat(glyphs.GaugeOff, width-filled)
}

// barWidth: a bar's in /cost's dialog, which has room for more detail
const barWidth = 20

func (m *model) limitLines() []string {
	l := m.limits()
	if l == nil {
		return nil
	}
	var lines []string
	for _, c := range []struct {
		title string
		lim   wire.Limit
	}{{"Current session", l.Session}, {"Current week", l.Week}} {
		pct := usedPct(c.lim)
		tone := limitStyle(pct)
		if pct < 75 {
			tone = theme.Blue
		}
		bar := tone.Render(gauged(pct, barWidth))
		lines = append(lines, "", theme.Bold.Render(c.title), bar+"  "+fmt.Sprintf("%d%% used", pct))
		if c.lim.Resets > 0 {
			lines = append(lines, theme.Dim.Render("Resets "+resetsAt(time.Unix(c.lim.Resets, 0), m.now)))
		}
	}
	return lines
}

// resetsAt: when a limit starts afresh, as Claude tells it: today, its time
// alone ("3:10pm"); else its day too ("Dec 28, 4am")
func resetsAt(t, now time.Time) string {
	t = t.In(now.Location())
	hour := t.Format("3:04pm")
	if t.Minute() == 0 {
		hour = t.Format("3pm")
	}
	if y, mo, d := t.Date(); y == now.Year() && mo == now.Month() && d == now.Day() {
		return hour
	}
	return t.Format("Jan 2") + ", " + hour
}
