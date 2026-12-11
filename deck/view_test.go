package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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

// A picker as wide as its widest item, as high as it opened: it filters
// in place, centered (its frame's margins even)
func TestPickerStaysPut(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	press(m, "$")
	pickKey(t, m, "space:INV-33")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	box := m.viewPicker(m.width)
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	if bw >= 76 {
		t.Errorf("as wide as before: %d", bw)
	}
	for _, typed := range []string{"b", "bob", "nobody here"} {
		for range typed {
			press(m, "backspace")
		}
		for _, k := range typed {
			press(m, string(k))
		}
		if got := m.viewPicker(m.width); lipgloss.Width(got) != bw || lipgloss.Height(got) != bh {
			t.Errorf("%q: %dx%d, opened %dx%d", typed, lipgloss.Width(got), lipgloss.Height(got), bw, bh)
		}
	}
	// Centered: as many columns left of it as right
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	for _, l := range lines {
		if i := strings.Index(l, "INV-33: assign it to"); i >= 0 {
			if left := w(l[:i]) - 3; left != m.width-left-bw && left != m.width-left-bw-1 {
				t.Errorf("not centered: %d left of %d, in %d", left, bw, m.width)
			}
		}
	}
}

// The prompt as high as it opened, its skills told yet or not, listed or
// not, 6 at most (the one picked among them); opened again where they were
// told, listed at once
func TestPromptStaysPut(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	var skills skillsMsg
	for _, n := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight"} {
		skills = append(skills, skill{n, "the " + n})
	}
	opened := lipgloss.Height(m.viewAsk(m.width, m.listHeight())) // (its skills not told yet)
	m.Update(askMsg{m.ask, skills})
	if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != opened {
		t.Errorf("its skills told: %d lines, opened %d", got, opened)
	}
	// Opened there again: its skills listed at once
	press(m, "esc", "i")
	if len(m.ask.skills) != len(skills) {
		t.Errorf("opened again: %d skills at once", len(m.ask.skills))
	}
	view := ansi.Strip(m.viewAsk(m.width, m.listHeight()))
	if !strings.Contains(view, "/six") || strings.Contains(view, "/seven") {
		t.Errorf("not 6 skills listed:\n%s", view)
	}
	press(m, "down", "down", "down", "down", "down", "down", "down", "down") // (from none picked)
	if view := ansi.Strip(m.viewAsk(m.width, m.listHeight())); !strings.Contains(view, "/eight") || strings.Contains(view, "/one") {
		t.Errorf("the one picked not in sight:\n%s", view)
	}
	press(m, "up", "up", "up", "up", "up", "up", "up", "up")
	h := lipgloss.Height(m.viewAsk(m.width, m.listHeight()))
	for _, k := range "/tw" {
		press(m, string(k))
		if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != h {
			t.Errorf("typed %q: %d lines, opened %d", m.ask.input.Value(), got, h)
		}
	}
	typed(m, "x hello")
	if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != h {
		t.Errorf("no skill listed: %d lines, opened %d", got, h)
	}
}
