package main

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/agentd/wire"
	"deck/ui"
)

// What an agent cost: in the bottom line; /cost (/usage): by model, in a
// dialog any key closes, nothing sent to it
func TestCost(t *testing.T) {
	m, s, _ := liveModel(t)
	optionsTold(t, s)
	m.running = map[string]wire.Info{"1": {Model: "claude-opus-5-6", Cost: 11.126}}
	if got := ansi.Strip(m.runsOn()); !strings.HasSuffix(got, " · $11.13") {
		t.Errorf("bottom line: %q", got)
	}
	m.running["1"] = wire.Info{Model: "claude-opus-5-6", Names: map[string]string{"eu.anthropic.claude-opus-5-5": "Opus 5.5", "eu.anthropic.claude-haiku-5-5": "Haiku 5.5"}}
	if got := ansi.Strip(m.runsOn()); strings.Contains(got, "$") {
		t.Errorf("nothing told: %q", got)
	}
	b, _ := json.Marshal(wire.Reply{Spent: &wire.Spent{Cost: 11.126, Requests: 1_816_000, Wall: 411_000, Added: 170, Removed: 44, Models: []wire.ModelSpent{
		{Model: "eu.anthropic.claude-opus-5-5", Cost: 11.12, In: 41_000, Out: 62_000, Cached: 9_100_000}, {Model: "eu.anthropic.claude-haiku-5-5", Cost: 0.001, In: 12}}}})
	s.replies["agent_cost"] = string(b)
	for _, text := range []string{"/cost", "/usage"} {
		press(m, "i", "/")
		m.ask.Input.SetValue(text)
		m.ask.sel = -1
		press(m, "enter")
		v := screen(m)
		for _, want := range []string{"$11.13", "Opus 5.5   $11.12   41k in   62k out   9.1M cached", "Haiku 5.5  <$0.01    12 in     0 out      0 cached",
			"30m16 of requests in 6m51   +170 −44"} {
			if !strings.Contains(v, want) {
				t.Errorf("%s: no %q:\n%s", text, want, v)
			}
		}
		if strings.Contains(v, ")es / ") || len(m.pending["1"]) > 0 {
			t.Errorf("%s: asked something, or sent", text)
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
		if m.confirm != nil {
			t.Fatal("not closed")
		}
	}
	s.replies["agent_cost"] = "!gone"
	m.gotCost(m.askCost(m.selected())().(costMsg))
	if m.confirm != nil || !strings.Contains(s.last(s.failed), "gone") {
		t.Errorf("not told: %q", s.last(s.failed))
	}
}

func TestMoney(t *testing.T) {
	for d, want := range map[float64]string{0: "", 0.004: "", 0.04: "$0.04", 99.5: "$99.50", 123.4: "$123"} {
		if got := money(d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
	for n, want := range map[int64]string{850: "850", 62_300: "62k", 999_600: "1.0M", 9_100_000: "9.1M"} {
		if got := ui.TokenCount(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
}
