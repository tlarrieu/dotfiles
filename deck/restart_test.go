package main

import (
	"deck/agentd/wire"
	"deck/glyphs"
	"deck/source"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// An agent on an older claude than the one installed: told in the bottom
// line; R: restarted, once confirmed; at work, in a terminal: not
func TestRestart(t *testing.T) {
	m, s, _ := liveModel(t)
	r := m.selected()
	r.Agent = "idle"
	if m.running == nil {
		m.running = map[string]wire.Info{}
	}
	m.running["1"] = wire.Info{ID: "1", Model: "claude-opus-5-6", Version: "2.1.9"}
	if got := ansi.Strip(m.runsOn()); strings.Contains(got, "↑") {
		t.Errorf("up to date: %q", got)
	}
	m.running["1"] = wire.Info{ID: "1", Model: "claude-opus-5-6", Version: "2.1.9", Installed: "2.1.10"}
	if v := screen(m); !strings.Contains(v, "claude-opus-5-6 · ↑ 2.1.10 "+glyphs.SepLeft) {
		t.Errorf("not told:\n%s", v)
	}
	press(m, "R")
	if m.confirm == nil || m.confirm.lines[0] != "From 2.1.9 to 2.1.10." {
		t.Fatalf("R: %+v, said %q", m.confirm, m.note)
	}
	press(m, "y")
	if got := s.last(s.called); got != "agent_restart 1" || !strings.HasPrefix(m.note, "Restarted the agent on ") || len(s.told) > 0 {
		t.Errorf("called %q, said %q, told %q", got, m.note, s.told)
	}
	s.replies["agent_restart"] = "!it runs something in the background"
	press(m, "R", "y")
	if len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "not restarted: it runs something") {
		t.Errorf("refused: said %q", s.last(s.failed))
	}
	for state, want := range map[string]string{"running": "middle of a turn", "attention": "middle of a turn", "monitoring": "in the background"} {
		m.selected().Agent = state
		press(m, "R")
		if m.confirm != nil || !strings.Contains(m.note, want) {
			t.Errorf("%s: %+v, said %q", state, m.confirm, m.note)
		}
	}
	m.selected().Agent = "idle"
	_ = os.WriteFile(filepath.Join(source.AgentsDir(), "1"), []byte("idle 1 0 - - - p /none 0 - - - claude - -\n"), 0o644)
	press(m, "R")
	if m.confirm != nil || !strings.Contains(m.note, "in a terminal") {
		t.Errorf("a terminal's: %+v, said %q", m.confirm, m.note)
	}
}
