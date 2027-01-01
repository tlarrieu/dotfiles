package main

import (
	"cmp"
	"deck/theme"
	"deck/ui"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// A gauge on the Agent tab's input box's top border: its share in the
// middle, lit both ways. Yellow, then red as it fills, as my Claude Code
// status line's.

const (
	contextWarm = 75 // percent
	contextHot  = 90
)

// contextUsed: ok false: not told, or none of the daemon's.
func (m *model) contextUsed(session string) (percent int, ok bool) {
	on := m.running[session]
	tokens, window := on.Tokens, on.Window
	if l := m.live; l != nil && l.session == session { // watched: told as it changes
		tokens, window = cmp.Or(l.tokens, tokens), cmp.Or(l.window, window)
	}
	if tokens <= 0 || window <= 0 {
		return 0, false
	}
	return min((tokens*100+window/2)/window, 100), true
}

// contextEdge: card, its top border the gauge; as it is when nothing's told
// or too narrow for one. full: the share used, to stand out against edge.
func (m *model) contextEdge(card []string, session string, width int, edge, full lipgloss.Style) []string {
	percent, ok := m.contextUsed(session)
	label := fmt.Sprintf(" %d%% ", percent)
	left := (width - 2 - ui.Width(label)) / 2
	right := width - 2 - ui.Width(label) - left // a cell more, maybe
	if !ok || left < 5 {
		return card
	}
	told := theme.Dim // as thick as the border: its color alone tells it
	switch {
	case percent >= contextHot:
		full, told = theme.Red, theme.Red.Faint(true)
	case percent >= contextWarm:
		full, told = theme.Yellow, theme.Yellow.Faint(true)
	}
	used := func(side int) int { return max((side*percent+50)/100, 1) }
	l, r := used(left), used(right)
	card[0] = edge.Render("╭"+strings.Repeat("─", left-l)) + full.Render(strings.Repeat("─", l)) + told.Render(label) +
		full.Render(strings.Repeat("─", r)) + edge.Render(strings.Repeat("─", right-r)+"╮")
	return card
}
