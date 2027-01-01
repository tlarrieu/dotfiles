package main

import (
	"deck/glyphs"
	"deck/notes"
	"deck/theme"
	"deck/ui"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Kept on disk, its glyph in the list, itself atop its pane; saved empty,
// it's cleared
func TestAnnotate(t *testing.T) {
	m, _ := demoModel(t)
	m.notesDir = filepath.Join(t.TempDir(), "notes")
	pickKey(t, m, "pr:acme/api#4127")
	row := func() string { return ansi.Strip(m.row(m.selected(), m.settled(m.measure(), 120), 120, true)) }
	if strings.Contains(row(), gAnnotation) {
		t.Fatalf("a glyph before any note: %q", row())
	}
	press(m, "A")
	if m.ask == nil {
		t.Fatal("no prompt")
	}
	if v := screen(m); ansi.Strip(m.ask.lead) != "note on " || m.ask.heading != "acme/api#4127" || !strings.Contains(v, gAnnotation+"  a note, in markdown") {
		t.Errorf("not as a note's: %q\n%s", m.ask.lead, v)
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
	if got := loadNotes(m.notesDir)["pr:acme/api#4127"]; got != "**Wait** for the migration\nthen ping Odile" {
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
	if len(loadNotes(m.notesDir)) != 0 {
		t.Errorf("still kept: %v", loadNotes(m.notesDir))
	}
}

// noteKey: a ticket's note shows on both its rows (the stages' and the
// projects'), a pull request's on its checkouts' too.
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

// Kitty draws a Nerd Font glyph over two cells, its right half in the
// second's style: both dimmed
func TestNoteGlyphDimmedWhole(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	t.Cleanup(func() { clear(ui.MdCache) })
	for _, glyph := range []string{glyphs.Merged, ""} {
		head := strings.Join(paneHead(glyph, "#1", "Round totals", "", "A note", 60), "\n")
		if !strings.Contains(head, theme.Dim.Render(gAnnotation+" ")) {
			t.Errorf("glyph %q: its second cell not dimmed with it: %q", glyph, head)
		}
	}
}

// noteTarget: a row as people and agents name it.
func TestNoteTarget(t *testing.T) {
	for in, want := range map[string]string{
		"inv-31":                                  "linear:INV-31",
		"linear:INV-31":                           "linear:INV-31",
		"https://linear.app/acme/issue/INV-31/x":  "linear:INV-31",
		"acme/api#4127":                           "pr:acme/api#4127",
		"pr:acme/api#4127":                        "pr:acme/api#4127",
		"https://github.com/acme/api/pull/4127/f": "pr:acme/api#4127",
		"sentry:7781":                             "sentry:7781",
		"project:p1":                              "project:p1",
	} {
		if got, err := noteTarget(in); got != want || err != nil {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "nope", "agent:x", "acme/api"} {
		if got, err := noteTarget(in); err == nil {
			t.Errorf("%q: %q, no error", in, got)
		}
	}
}

// From arguments or stdin, read back as deck reads them
func TestNoteCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes")
	run := func(row string, stdin string, args ...string) (string, string, int) {
		var out, errs strings.Builder
		env := noteEnv{dir: dir, row: func() string { return row }}
		if stdin != "" {
			env.stdin = strings.NewReader(stdin)
		}
		code := runNote(args, env, &out, &errs)
		return out.String(), errs.String(), code
	}
	if _, errs, code := run("", "", "add", "x"); code != 1 || !strings.Contains(errs, "which row") {
		t.Errorf("no row: %d %q", code, errs)
	}
	if _, errs, code := run("linear:INV-31", ""); code != 0 || !strings.Contains(errs, "no note on linear:INV-31") {
		t.Errorf("none yet: %d %q", code, errs)
	}
	run("linear:INV-31", "", "add", "Maintenance task: https://example.com/tasks/backfill-totals")
	run("linear:INV-31", "Run it with:\n\n- `batch_size`: 500\n- `dry_run`: false\n", "add")
	want := "Maintenance task: https://example.com/tasks/backfill-totals\n\nRun it with:\n\n- `batch_size`: 500\n- `dry_run`: false"
	if out, _, _ := run("linear:INV-31", ""); out != want+"\n" {
		t.Errorf("show: %q", out)
	}
	if got := loadNotes(dir)["linear:INV-31"]; got != want {
		t.Errorf("as deck reads it: %q", got)
	}
	if out, _, _ := run("acme/api#4127", "", "show", "--on", "INV-31"); out != want+"\n" {
		t.Errorf("--on another row: %q", out)
	}
	run("acme/api#4127", "", "set", "Rebase first")
	run("acme/api#4127", "", "set", "--on=acme/api#4127", "Rebase", "on", "main")
	if got := loadNotes(dir)["pr:acme/api#4127"]; got != "Rebase on main" {
		t.Errorf("set: %q", got)
	}
	if out, _, _ := run("acme/api#4127", "", "path"); out != noteFile(dir, "pr:acme/api#4127")+"\n" {
		t.Errorf("path: %q", out)
	}
	if _, _, code := run("acme/api#4127", "", "set"); code != 1 {
		t.Errorf("set, nothing to write: %d", code)
	}
	if _, _, code := run("acme/api#4127", "", "show", "extra"); code != 2 {
		t.Errorf("show, words after it: %d", code)
	}
	run("acme/api#4127", "", "clear")
	if _, ok := loadNotes(dir)["pr:acme/api#4127"]; ok {
		t.Error("not cleared")
	}
	if _, ok := loadNotes(dir)["linear:INV-31"]; !ok {
		t.Error("another row's cleared too")
	}
}

// notes.json (where notes were kept first): a file each, then gone; a
// file there already: kept over it
func TestNotesMigrated(t *testing.T) {
	state := t.TempDir()
	dir := filepath.Join(state, "notes")
	if err := writeNote(dir, "linear:INV-31", "Newer"); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(state, "notes.json")
	putFile(t, old, `{"linear:INV-31": "Older", "pr:acme/api#4127": "Wait"}`)
	got := loadNotes(dir)
	if got["linear:INV-31"] != "Newer" || got["pr:acme/api#4127"] != "Wait" || len(got) != 2 {
		t.Errorf("migrated: %v", got)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("notes.json left")
	}
}

// ctrl+c in my note's dialog: the note cleared (told so), ctrl+z: back,
// the dialog with it
func TestAnnotateCleared(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	m.notes = map[string]string{"pr:acme/api#4127": "Wait for the migration"}
	press(m, "A")
	press(m, "ctrl+c")
	if _, ok := m.notes["pr:acme/api#4127"]; ok || m.ask != nil || !strings.Contains(m.note, "Note cleared") {
		t.Fatalf("not cleared: %v, %q", m.notes, m.note)
	}
	press(m, "ctrl+z")
	if m.notes["pr:acme/api#4127"] != "Wait for the migration" || m.ask == nil || m.ask.input.Value() != "Wait for the migration" {
		t.Fatalf("not back: %v, %v", m.notes, m.ask != nil)
	}
}

// Flags that came in the note as I wrote it: kept, on disk and here
func TestAnnotateMeanwhile(t *testing.T) {
	m, _ := demoModel(t)
	m.notesDir = filepath.Join(t.TempDir(), "notes")
	const key = "pr:acme/api#4127"
	pickKey(t, m, key)
	m.setNote(key, "", "Wait")
	press(m, "A")
	if err := notes.Update(m.notesDir, key, func(n string) string {
		return notes.AddFlags(n, []notes.Flag{{Name: "a__new"}}, "1", "https://github.com/acme/api/pull/1")
	}); err != nil {
		t.Fatal(err)
	}
	m.ask.input.SetValue("Wait for Odile")
	press(m, "enter")
	if got := m.notes[key]; !strings.HasPrefix(got, "Wait for Odile\n") || len(notes.Pending(got)) != 1 || loadNotes(m.notesDir)[key] != got {
		t.Errorf("%q, on disk %q", got, loadNotes(m.notesDir)[key])
	}
}
