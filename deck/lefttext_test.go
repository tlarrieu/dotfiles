package main

import (
	"strings"
	"testing"
)

func inBox(t *testing.T, m *model, when, want string) {
	t.Helper()
	if m.ask == nil {
		t.Fatalf("%s: no box", when)
	}
	if got := m.ask.input.Value(); got != want {
		t.Errorf("%s: %q in the box, want %q", when, got, want)
	}
}

// Left with esc, a review's summary is back in the next box, and counted when
// quitting. Discarded or sent: gone.
func TestLeftSummary(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 0)
	open := func() { press(m, "v"); press(m, "j", "enter") }
	open()
	typed(m, "Not yet")
	press(m, "esc")
	if got := strings.Join(m.unsaved(), ", "); got != "1 unsent draft" {
		t.Errorf("quitting: %q", got)
	}
	open()
	inBox(t, m, "after esc", "Not yet")
	press(m, "ctrl+c")
	open()
	inBox(t, m, "after ctrl+c", "")
	typed(m, "Later")
	press(m, "ctrl+c", "ctrl+z")
	inBox(t, m, "after ctrl+z", "Later")
	press(m, "enter")
	if !strings.Contains(s.lastOf("github_submit_review"), "Later") || len(m.leftTexts) != 0 {
		t.Fatalf("sent %q, left %v", s.lastOf("github_submit_review"), m.leftTexts)
	}
	open()
	inBox(t, m, "after sending", "")
}

func TestLeftNote(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	r := m.selected()
	m.setNote(noteKey(r), "", "Old")
	press(m, "A", "esc")
	press(m, "A")
	m.ask.input.SetValue("")
	press(m, "esc")
	if len(m.leftTexts) != 0 {
		t.Errorf("nothing typed: left %v", m.leftTexts)
	}
	press(m, "A")
	m.ask.input.SetValue("Old, and mine")
	press(m, "esc", "A")
	inBox(t, m, "after esc", "Old, and mine")
	press(m, "esc")
	m.setNote(noteKey(r), "Old", "An agent's")
	press(m, "A")
	inBox(t, m, "rewritten meanwhile", "An agent's\n\nOld, and mine")
	press(m, "enter")
	if got := m.noteOf(r); got != "An agent's\n\nOld, and mine" || len(m.leftTexts) != 0 {
		t.Errorf("saved %q, left %v", got, m.leftTexts)
	}
}

// Each its own: another's box opens empty
func TestLeftPrompt(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	open := func(on, dir string) { m.openAgentAsk("agent in ", on, dir, nil) }
	open("fix", "/work/api/fix")
	typed(m, "Look into it")
	press(m, "esc")
	open("fix", "/work/app/fix")
	inBox(t, m, "another folder of that name", "")
	press(m, "esc")
	open("fix", "/work/api/fix")
	inBox(t, m, "after esc", "Look into it")
}
