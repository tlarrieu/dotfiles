package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/agentd/wire"
)

// The input box's top border: lit from its middle as far as the context's
// used, the box's width kept, open or not; as told live, once watched; none told, none
func TestContextEdge(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	session := m.selected().Session
	top := func(card []string) string { return ansi.Strip(card[0]) }
	m.running = map[string]wire.Info{session: {Tokens: 50_000, Window: 100_000}}
	want := "╭" + strings.Repeat("─", 8) + strings.Repeat("─", 8) + " 50% " + strings.Repeat("─", 9) + strings.Repeat("─", 8) + "╮"
	if got := top(m.agentBox(m.selected(), 40)); got != want {
		t.Errorf("closed: %q, want %q", got, want)
	}
	press(m, "i")
	if got := top(m.promptCard(m.ask, 40)); got != want {
		t.Errorf("open: %q, want %q", got, want)
	}
	press(m, "!")
	if got := top(m.promptCard(m.ask, 40)); got != want {
		t.Errorf("a shell command: %q, want %q", got, want)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, " 50% ─") {
		t.Errorf("not shown:\n%s", v)
	}
	press(m, "esc")
	pickKey(t, m, "pr:acme/api#4127")
	m.running[m.selected().Session] = m.running[session]
	if showTab(m, tabAgent); !strings.Contains(ansi.Strip(m.View()), " 50% ─") {
		t.Error("not on a pull request's")
	}
	showTab(m, tabMain)
	if v := ansi.Strip(m.View()); strings.Contains(v, " 50% ─") {
		t.Errorf("on another tab:\n%s", v)
	}

	pick(t, m, "api")
	l := &liveAgent{session: session, events: make(chan wire.Event)}
	m.live = l
	m.gotLive(liveMsg{l: l, events: []wire.Event{{Kind: wire.Set, Tokens: 100_000}, {Kind: wire.Set, Model: "opus"}}})
	if got := top(m.agentBox(m.selected(), 40)); got != "╭"+strings.Repeat("─", 16)+" 100% "+strings.Repeat("─", 16)+"╮" {
		t.Errorf("live, full: %q", got)
	}
	m.live = nil
	if got := top(m.agentBox(m.selected(), 12)); got != "╭"+strings.Repeat("─", 10)+"╮" {
		t.Errorf("too narrow: %q", got)
	}
	m.running = nil
	if got := top(m.agentBox(m.selected(), 40)); got != "╭"+strings.Repeat("─", 38)+"╮" {
		t.Errorf("not told: %q", got)
	}
}

// How far it's lit, each side, in what color: the text's, then yellow, then
// red; the rest the border's
func TestContextColor(t *testing.T) {
	m, _ := demoModel(t)
	lipgloss.SetColorProfile(termenv.ANSI)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	line := func(s lipgloss.Style, n int) string { return s.Render(strings.Repeat("─", n)) }
	for _, c := range []struct {
		tokens, left, right int
		lit, told           lipgloss.Style
	}{{1, 1, 1, plain(), dim}, {50, 8, 9, plain(), dim}, {74, 12, 13, plain(), dim}, {75, 12, 13, yellow, yellow.Faint(true)},
		{89, 14, 15, yellow, yellow.Faint(true)}, {90, 14, 15, red, red.Faint(true)}, {100, 16, 16, red, red.Faint(true)}} {
		m.running = map[string]wire.Info{"s": {Tokens: c.tokens, Window: 100}}
		label := " " + itoa(c.tokens) + "% "
		left := (38 - len(label)) / 2
		right := 38 - len(label) - left
		want := cyan.Render("╭"+strings.Repeat("─", left-c.left)) + line(c.lit, c.left) + c.told.Render(label) + line(c.lit, c.right) +
			cyan.Render(strings.Repeat("─", right-c.right)+"╮")
		if got := m.contextEdge([]string{""}, "s", 40, cyan)[0]; got != want {
			t.Errorf("%d%%:\n%q\nwant\n%q", c.tokens, got, want)
		}
	}
}
