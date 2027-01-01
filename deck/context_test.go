package main

import (
	"deck/agentd/wire"
	"deck/theme"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// The input box's top border is lit from its middle as far as the context is
// used, its width kept.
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
	if v := screen(m); !strings.Contains(v, " 50% ─") {
		t.Errorf("not shown:\n%s", v)
	}
	press(m, "esc")
	pickKey(t, m, "pr:acme/api#4127")
	m.running[m.selected().Session] = m.running[session]
	if showTab(m, tabAgent); !shown(m, " 50% ─") {
		t.Error("not on a pull request's")
	}
	showTab(m, tabMain)
	if v := screen(m); strings.Contains(v, " 50% ─") {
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

// Lit in the color given, then yellow, then red as context fills; the rest
// is the border's.
func TestContextColor(t *testing.T) {
	m, _ := demoModel(t)
	colorsOn(t, termenv.ANSI)
	line := func(s lipgloss.Style, n int) string { return s.Render(strings.Repeat("─", n)) }
	for _, c := range []struct {
		tokens, left, right int
		lit, told           lipgloss.Style
	}{{1, 1, 1, theme.Blue, theme.Dim}, {50, 8, 9, theme.Blue, theme.Dim}, {74, 12, 13, theme.Blue, theme.Dim}, {75, 12, 13, theme.Yellow, theme.Yellow.Faint(true)},
		{89, 14, 15, theme.Yellow, theme.Yellow.Faint(true)}, {90, 14, 15, theme.Red, theme.Red.Faint(true)}, {100, 16, 16, theme.Red, theme.Red.Faint(true)}} {
		m.running = map[string]wire.Info{"s": {Tokens: c.tokens, Window: 100}}
		label := " " + itoa(c.tokens) + "% "
		left := (38 - len(label)) / 2
		right := 38 - len(label) - left
		want := theme.Cyan.Render("╭"+strings.Repeat("─", left-c.left)) + line(c.lit, c.left) + c.told.Render(label) + line(c.lit, c.right) +
			theme.Cyan.Render(strings.Repeat("─", right-c.right)+"╮")
		if got := m.contextEdge([]string{""}, "s", 40, theme.Cyan, theme.Blue)[0]; got != want {
			t.Errorf("%d%%:\n%q\nwant\n%q", c.tokens, got, want)
		}
	}
}

// The gauge and the border swap shades once I'm in the box
func TestContextFocus(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	wasMuted, wasLine := theme.Muted, theme.CardLine
	t.Cleanup(func() { theme.Muted, theme.CardLine = wasMuted, wasLine })
	theme.Muted, theme.CardLine = theme.Fg("#111111"), theme.Fg("#222222")
	m, _ := demoModel(t)
	resize(m, 160, 50)
	pick(t, m, "api")
	m.running = map[string]wire.Info{m.selected().Session: {Tokens: 50, Window: 100}}
	drawn := func(card []string, edge, gauge lipgloss.Style) {
		t.Helper()
		if want := edge.Render("╭"+strings.Repeat("─", 8)) + gauge.Render(strings.Repeat("─", 8)); !strings.HasPrefix(card[0], want) {
			t.Errorf("%q, want %q…", card[0], want)
		}
	}
	drawn(m.agentBox(m.selected(), 40), theme.CardLine, theme.Muted)
	press(m, "i")
	drawn(m.promptCard(m.ask, 40), theme.Muted, theme.CardLine)
}
