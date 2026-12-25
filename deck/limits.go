package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"deck/agentd/wire"
)

// Usage limits: the account's session (five hours) and week, as its agents'
// Claude last told it. Gauges in the bottom line; bars in /cost's dialog.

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
		return red
	case pct >= 75:
		return yellow
	}
	return lipgloss.NewStyle()
}

// gaugeWidth: the bottom line's gauge. Narrow: the strip's room goes to the
// rows and the filter first.
const gaugeWidth = 5

// limitGauges: the bottom line's ("ses ▰▱▱▱▱ 3% · wk ▱▱▱▱▱ 0%"; "": none
// told)
func (m *model) limitGauges() string {
	l := m.limits()
	if l == nil {
		return ""
	}
	gauge := func(label string, lim wire.Limit) string {
		pct := usedPct(lim)
		return limitStyle(pct).Faint(true).Render(fmt.Sprintf("%s %s %d%%", label, gauged(pct, gaugeWidth), pct))
	}
	return gauge("ses", l.Session) + dim.Render(" · ") + gauge("wk", l.Week)
}

// gauged: a bar width wide at pct, its cells filled and not. Some used shows
// some filled: rounding would drop it at a narrow width.
func gauged(pct, width int) string {
	filled := (pct*width + 50) / 100
	if pct > 0 {
		filled = max(filled, 1)
	}
	return strings.Repeat(gGaugeOn, filled) + strings.Repeat(gGaugeOff, width-filled)
}

// barWidth: a bar's in /cost's dialog, wider than the bottom line's, which
// has less room.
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
			tone = blue
		}
		bar := tone.Render(gauged(pct, barWidth))
		lines = append(lines, "", bold.Render(c.title), bar+"  "+fmt.Sprintf("%d%% used", pct))
		if c.lim.Resets > 0 {
			lines = append(lines, dim.Render("Resets "+resetsAt(time.Unix(c.lim.Resets, 0), m.now)))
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
