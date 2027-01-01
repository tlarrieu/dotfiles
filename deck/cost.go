package main

import (
	"deck/agentd/wire"
	"deck/board"
	"deck/theme"
	"deck/ui"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// What an agent of the daemon's cost: its session's whole, its subagents
// with it, as Claude reckons it (not the bill). In the bottom line; in
// /cost's dialog by model, with the usage limits under it.

func money(d float64) string {
	switch {
	case d < 0.005:
		return ""
	case d >= 100:
		return fmt.Sprintf("$%.0f", d)
	}
	return fmt.Sprintf("$%.2f", d)
}

func tokenCount(n int64) string {
	if n >= 999_500 {
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	}
	return shortCount(int(n))
}

type costMsg struct {
	row   *board.Row
	spent *wire.Spent
	err   error
}

func (m *model) askCost(r *board.Row) tea.Cmd {
	if r == nil || r.Session == "" {
		m.say("No agent there")
		return nil
	}
	session, sh := r.Session, m.sh
	return func() tea.Msg {
		told, err := askAgentd(sh, "agent_cost", session)
		if err == nil && told.Spent == nil {
			err = errToldNothing
		}
		return costMsg{r, told.Spent, err}
	}
}

func (m *model) gotCost(msg costMsg) {
	switch {
	case msg.err != nil:
		m.failed("The agent on %s: can't tell what it cost: %v", msg.row.Label(), msg.err)
		return
	case money(msg.spent.Cost) == "" && m.limits() == nil:
		m.say("It cost nothing yet")
		return
	case m.dialogOpen("Its cost"):
		return
	}
	lines := m.limitLines()
	if cost := money(msg.spent.Cost); cost != "" {
		lines = append(costLines(msg.spent, m.modelName), lines...)
	} else {
		lines = append([]string{theme.Dim.Render("It cost nothing yet")}, lines...)
	}
	m.confirm = &confirm{about: syncKey(msg.row), title: headed("cost of the agent on ", rowRef(msg.row), theme.Bold.Render("  "+money(msg.spent.Cost))),
		lines: lines}
}

// costLines: a line a model, the dearest first, its tokens in columns. Then
// the time its requests took (more than goes by when several run at once),
// and the lines it changed.
func costLines(s *wire.Spent, name func(id string) string) []string {
	rows := [][]string{}
	wide := make([]int, 5)
	for _, o := range s.Models {
		cost := money(o.Cost)
		if cost == "" {
			cost = "<$0.01"
		}
		row := []string{name(o.Model), cost, tokenCount(o.In) + " in", tokenCount(o.Out) + " out", tokenCount(o.Cached) + " cached"}
		for i, c := range row {
			wide[i] = max(wide[i], ui.Width(c))
		}
		rows = append(rows, row)
	}
	var lines []string
	for _, row := range rows {
		line := ui.Pad(row[0], wide[0]) + "  " + ui.PadLeft(row[1], wide[1])
		for i := 2; i < len(row); i++ {
			line += theme.Dim.Render("   " + ui.PadLeft(row[i], wide[i]))
		}
		lines = append(lines, line)
	}
	last := theme.Dim.Render(lasted(time.Duration(s.Requests)*time.Millisecond) + " of requests in " + lasted(time.Duration(s.Wall)*time.Millisecond))
	if s.Added+s.Removed > 0 {
		last += "   " + theme.Green.Render("+"+itoa(s.Added)) + " " + theme.Red.Render("−"+itoa(s.Removed))
	}
	return append(lines, "", last)
}
