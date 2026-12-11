package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The rule parts the details from the list: full screen, no list, no rule,
// nor a blank column for it; their text a cell in, as the top line's, and
// a click on a tab still that tab
func TestDetailRuleOnlyBesideList(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabChecks)
	if split := ansi.Strip(m.View()); !strings.Contains(split, "│") {
		t.Fatal("split: no rule")
	}
	m.detailFull = true
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "│") {
			t.Fatalf("full: the rule on line %d: %q", i, line)
		}
		if w(line) > m.width {
			t.Fatalf("full: line %d wider than the window: %q", i, line)
		}
	}
	tabs := lines[2]                         // (the top line, a blank one, the tabs)
	if !strings.HasPrefix(tabs, "  Agent") { // (a cell of padding, the pill's: its cap's room)
		t.Fatalf("full: the tabs not a cell in: %q", tabs)
	}
	at := strings.Index(tabs, "Discussion")
	m.Update(tea.MouseMsg{X: w(tabs[:at]), Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.shownTab() != tabDiscussion {
		t.Fatalf("full: a click on Discussion, tab %d", m.shownTab())
	}
}
