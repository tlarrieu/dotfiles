package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"deck/agentd/wire"
)

// How much of the account's usage limits is used, its session's (five
// hours), its week's, as its agents' Claude last told it: gauges in the
// bottom line, by the selected row's agent's (see runsOn), as Claude's own
// status line has them (config/claude/statusline.sh); bars in /cost's
// dialog, when they start afresh under them, as Claude's /usage has them

// limits: the latest told, of all agents (the same account's: the latest
// the truest); nil: none told
func (m *model) limits() *wire.Limits {
	var latest *wire.Limits
	for _, a := range m.running {
		if l := a.Limits; l != nil && (latest == nil || l.At > latest.At) {
			latest = l
		}
	}
	return latest
}

// usedPct: how much of a limit is used, a percentage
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

// gaugeWidth: a gauge's, in the bottom line (narrow: the strip's room is
// the rows' and the filter's first)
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

// gauged: a bar width wide at pct, its cells filled and not (some used,
// some filled: rounded away at a narrow width otherwise)
func gauged(pct, width int) string {
	filled := (pct*width + 50) / 100
	if pct > 0 {
		filled = max(filled, 1)
	}
	return strings.Repeat(gGaugeOn, filled) + strings.Repeat(gGaugeOff, width-filled)
}

// barWidth: a bar's, in /cost's dialog (the bottom line's glyphs, wider:
// the room is there)
const barWidth = 20

// limitLines: /cost's dialog's: a limit a bar, how much of it is used,
// when it starts afresh (none: none told)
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
