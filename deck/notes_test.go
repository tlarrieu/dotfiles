package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// A on a pull request: my note typed, saved on Enter, kept on the disk;
// its glyph before its title in the list, the note under its title atop
// its pane, a part of its own (a rule above it), as markdown; A again: the note to edit; saved empty: cleared
func TestAnnotate(t *testing.T) {
	m, _ := demoModel(t)
	m.notesFile = filepath.Join(t.TempDir(), "notes.json")
	pickKey(t, m, "pr:acme/api#4127")
	row := func() string { return ansi.Strip(m.row(m.selected(), m.settled(m.measure(), 120), 120, true)) }
	if strings.Contains(row(), gAnnotation) {
		t.Fatalf("a glyph before any note: %q", row())
	}
	press(m, "A")
	if m.ask == nil {
		t.Fatal("no prompt")
	}
	m.ask.input.SetValue("**Wait** for the migration\nthen ping Odile")
	press(m, "enter")
	if got := m.notes["pr:acme/api#4127"]; got != "**Wait** for the migration\nthen ping Odile" {
		t.Fatalf("note: %q", got)
	}
	if !strings.Contains(row(), gAnnotation+" ") {
		t.Errorf("no glyph in the list: %q", row())
	}
	pane := ansi.Strip(m.viewDetail(90))
	if !strings.Contains(pane, gAnnotation) || !strings.Contains(pane, "Wait for the migration") || !strings.Contains(pane, "then ping Odile") {
		t.Errorf("note not atop the pane:\n%s", pane)
	}
	if strings.Contains(pane, "**") || !strings.Contains(pane, "├───┼") {
		t.Errorf("not as markdown, not apart from the title:\n%s", pane)
	}
	if got := loadNotes(m.notesFile)["pr:acme/api#4127"]; got != "**Wait** for the migration\nthen ping Odile" {
		t.Errorf("not kept: %q", got)
	}

	press(m, "A")
	if m.ask == nil || m.ask.input.Value() != "**Wait** for the migration\nthen ping Odile" {
		t.Fatalf("not to edit: %+v", m.ask)
	}
	m.ask.input.SetValue("")
	press(m, "enter")
	if _, ok := m.notes["pr:acme/api#4127"]; ok || strings.Contains(row(), gAnnotation) {
		t.Errorf("not cleared: %q", m.notes)
	}
	if len(loadNotes(m.notesFile)) != 0 {
		t.Errorf("still kept: %v", loadNotes(m.notesFile))
	}
}

// noteKey: a ticket's note on both its rows (the stages', the projects'),
// a pull request's on its checkouts' too
func TestNoteKey(t *testing.T) {
	m, _ := demoModel(t)
	for _, r := range m.rows {
		switch {
		case r.Ticket != nil && noteKey(r) != "linear:"+r.Ticket.ID:
			t.Errorf("%s: %s", r.Key, noteKey(r))
		case r.Child && r.Parent != nil && r.Ticket == nil && r.Issue == nil && noteKey(r) != noteKey(r.Parent):
			t.Errorf("%s: %s, its parent's %s", r.Key, noteKey(r), noteKey(r.Parent))
		}
	}
}

// The note's glyph atop the pane, dimmed with the cell after it: kitty
// draws a Nerd Font glyph over both, its right half in the second's style
// (undimmed there: half of it bright)
func TestNoteGlyphDimmedWhole(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was); clear(mdCache) })
	for _, glyph := range []string{gMerged, ""} {
		head := strings.Join(paneHead(glyph, "#1", "Round totals", "", "A note", 60), "\n")
		if !strings.Contains(head, dim.Render(gAnnotation+" ")) {
			t.Errorf("glyph %q: its second cell not dimmed with it: %q", glyph, head)
		}
	}
}
