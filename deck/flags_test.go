package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/notes"
)

func TestFlagEnabled(t *testing.T) {
	m, _ := demoModel(t)
	m.notesDir = filepath.Join(t.TempDir(), "notes")
	const key, pull = "linear:INV-31", "https://github.com/acme/api/pull/12"
	pickKey(t, m, key)
	note := notes.Deployed(notes.AddFlags("", []notes.Flag{{Name: "a__new", Description: "The new one"}, {Name: "b__bare"}}, "12", pull), pull, time.Time{})
	m.setNote(key, note)
	r := m.selected()
	r.ToEnable = []string{"a__new", "b__bare"}

	if pane := ansi.Strip(m.viewDetail(90)); !strings.Contains(pane, "a__new") || !strings.Contains(pane, "The new one") || !strings.Contains(pane, "#12 · deployed") {
		t.Errorf("note not shown:\n%s", pane)
	} else if regexp.MustCompile(`a__new.*The new one|The new one.*#12`).MatchString(pane) || strings.Contains(pane, "\\") {
		t.Errorf("not a line each:\n%s", pane)
	}
	press(m, "e")
	if m.picker == nil {
		t.Fatal("two to enable: not asked which")
	}
	press(m, "down", "enter")
	if left := notes.Pending(loadNotes(m.notesDir)[key]); len(left) != 1 || left[0].Name != "a__new" {
		t.Fatalf("second one ticked off: %+v\n%s", left, m.notes[key])
	}
	r = m.selected()
	r.ToEnable = []string{"a__new"}
	press(m, "e")
	if m.picker != nil || len(notes.Pending(loadNotes(m.notesDir)[key])) != 0 {
		t.Errorf("the one left: not ticked off at once:\n%s", m.notes[key])
	}
	if !strings.Contains(m.notes[key], "- [x] `a__new`") {
		t.Errorf("not kept, ticked:\n%s", m.notes[key])
	}
}
