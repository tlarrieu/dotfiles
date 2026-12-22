package main

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// How much of its context an agent of the daemon's has used: its Agent
// tab's input box's top border, a gauge: the share told in its middle, lit
// from there both ways, out to the corners once it's full. Yellow, then red as it fills up,
// as my Claude Code status line's (config/claude/statusline.sh)

const (
	contextWarm = 75 // (percent)
	contextHot  = 90
)

// contextUsed: the share of its context session has used, in percent (ok
// false: not told, or none of the daemon's)
func (m *model) contextUsed(session string) (percent int, ok bool) {
	on := m.running[session]
	tokens, window := on.Tokens, on.Window
	if l := m.live; l != nil && l.session == session { // (watched: told as it changes)
		tokens, window = cmp.Or(l.tokens, tokens), cmp.Or(l.window, window)
	}
	if tokens <= 0 || window <= 0 {
		return 0, false
	}
	return min((tokens*100+window/2)/window, 100), true
}

// contextEdge: card, session's input box (width wide, its border edge's),
// its top border the gauge; as it is, nothing told, too narrow for one
func (m *model) contextEdge(card []string, session string, width int, edge lipgloss.Style) []string {
	percent, ok := m.contextUsed(session)
	label := fmt.Sprintf(" %d%% ", percent)
	left := (width - 2 - w(label)) / 2
	right := width - 2 - w(label) - left // (a cell more, maybe)
	if !ok || left < 5 {
		return card
	}
	full, told := plain(), dim // (as thick as the border: its color alone tells it)
	switch {
	case percent >= contextHot:
		full, told = red, red.Faint(true)
	case percent >= contextWarm:
		full, told = yellow, yellow.Faint(true)
	}
	used := func(side int) int { return max((side*percent+50)/100, 1) }
	l, r := used(left), used(right)
	card[0] = edge.Render("╭"+strings.Repeat("─", left-l)) + full.Render(strings.Repeat("─", l)) + told.Render(label) +
		full.Render(strings.Repeat("─", r)) + edge.Render(strings.Repeat("─", right-r)+"╮")
	return card
}
