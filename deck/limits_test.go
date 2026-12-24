package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/agentd/wire"
)

// The account's usage limits: the latest any agent told, gauges in the
// bottom line, bars in /cost's dialog, when they start afresh under them
func TestLimits(t *testing.T) {
	m, _ := demoModel(t)
	m.now = time.Date(2026, 12, 24, 11, 0, 0, 0, time.Local)
	m.running = map[string]wire.Info{}
	if m.limitGauges() != "" || m.limitLines() != nil {
		t.Fatal("none told, told")
	}
	m.running["1"] = wire.Info{Limits: &wire.Limits{Session: wire.Limit{Used: 0.9}, At: 1}}
	m.running["2"] = wire.Info{Limits: &wire.Limits{At: 2,
		Session: wire.Limit{Used: 0.034, Resets: time.Date(2026, 12, 24, 15, 10, 0, 0, time.Local).Unix()},
		Week:    wire.Limit{Used: 0.004, Resets: time.Date(2026, 12, 28, 4, 0, 0, 0, time.Local).Unix()}}}
	if got := ansi.Strip(m.limitGauges()); got != "ses ▰▱▱▱▱ 3% · wk ▱▱▱▱▱ 0%" {
		t.Errorf("gauges: %q", got)
	}
	got := ansi.Strip(strings.Join(m.limitLines(), "\n"))
	for _, want := range []string{"Current session\n▰▱", "▱  3% used\nResets 3:10pm", "Current week\n▱▱", "▱  0% used\nResets Dec 28, 4am"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q:\n%s", want, got)
		}
	}
}

func TestUsedPct(t *testing.T) {
	for used, want := range map[float64]int{0: 0, 0.004: 0, 0.035: 4, 0.8: 80, 1.2: 100} {
		if got := usedPct(wire.Limit{Used: used}); got != want {
			t.Errorf("%v: %d", used, got)
		}
	}
}
