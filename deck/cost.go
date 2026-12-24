package main

import (
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/agentd/wire"
	"deck/board"
	"deck/clean"
)

// What an agent of the daemon's cost, its session's whole, its subagents
// with it, as Claude reckons it (not the bill): in the bottom line, its row
// selected (see runsOn), as its last turn ended; asked, /cost in its
// prompt: by model, in a dialog, the account's usage limits under it (see
// limits.go)

// money: dollars, as told ("": none to tell)
func money(d float64) string {
	switch {
	case d < 0.005:
		return ""
	case d >= 100:
		return fmt.Sprintf("$%.0f", d)
	}
	return fmt.Sprintf("$%.2f", d)
}

// tokenCount: n tokens, short ("850", "62k", "9.1M")
func tokenCount(n int64) string {
	if n >= 999_500 {
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	}
	return shortCount(int(n))
}

// costMsg: what r's agent cost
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
		var told wire.Reply
		out, err := sh("agent_cost", session)
		if err == nil {
			err = clean.Unmarshal([]byte(out), &told)
		}
		if err == nil && told.Spent == nil {
			err = errors.New("it told nothing")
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
		lines = append([]string{dim.Render("It cost nothing yet")}, lines...)
	}
	m.confirm = &confirm{about: syncKey(msg.row), title: headed("cost of the agent on ", rowRef(msg.row), bold.Render("  "+money(msg.spent.Cost))),
		lines: lines}
}

// costLines: a model a line, the dearest first: what it cost, its tokens in
// columns; then the time its requests took (more than went by: several at
// once), the lines it changed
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
			wide[i] = max(wide[i], w(c))
		}
		rows = append(rows, row)
	}
	var lines []string
	for _, row := range rows {
		line := pad(row[0], wide[0]) + "  " + padLeft(row[1], wide[1])
		for i := 2; i < len(row); i++ {
			line += dim.Render("   " + padLeft(row[i], wide[i]))
		}
		lines = append(lines, line)
	}
	last := dim.Render(lasted(time.Duration(s.Requests)*time.Millisecond) + " of requests in " + lasted(time.Duration(s.Wall)*time.Millisecond))
	if s.Added+s.Removed > 0 {
		last += "   " + green.Render("+"+itoa(s.Added)) + " " + red.Render("−"+itoa(s.Removed))
	}
	return append(lines, "", last)
}
