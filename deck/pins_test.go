package main

import (
	"deck/board"
	"deck/glyphs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinSpaces(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.MkdirAll(filepath.Join(dir, "deck"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "deck", "settings.json"), []byte(`{"linear": {"pinned": ["Gone since"]}}`), 0o600)
	m, s := demoModel(t)
	if len(m.status.Spaces) < 2 {
		t.Fatal("demo has too few spaces")
	}
	last := m.status.Spaces[len(m.status.Spaces)-1]

	pickKey(t, m, m.visible[0].Key) // anywhere: whatever the row
	press(m, "g", "p")
	if m.picker == nil {
		t.Fatal("gP opened no picker")
	}
	if len(m.picker.Items) != len(m.status.Spaces) {
		t.Fatalf("items: %d, spaces: %d", len(m.picker.Items), len(m.status.Spaces))
	}
	for i := range m.picker.Items {
		if m.picker.Items[i].Checked {
			t.Fatalf("%s checked, none pinned", m.picker.Items[i].Label)
		}
		if m.picker.Items[i].Label == last.Name {
			m.picker.Items[i].Checked = true
		}
	}
	press(m, "enter")

	if got := m.status.Spaces[0]; got.Name != last.Name || !got.Pinned {
		t.Fatalf("first space %q (pinned %v), want %q pinned", got.Name, got.Pinned, last.Name)
	}
	var first *board.Row
	for _, r := range m.rows {
		if r.Group == board.Projects {
			first = r
			break
		}
	}
	if first == nil || first.Space != last.Key {
		t.Fatalf("its rows not first: %+v", first)
	}
	want := `deck_set_setting .linear.pinned ["Gone since","` + last.Name + `"]`
	if len(s.called) == 0 || s.called[len(s.called)-1] != want {
		t.Fatalf("called %q, want %q", s.called, want)
	}
	press(m, "g", "b") // the projects view
	if !strings.Contains(m.View(), glyphs.Pinned) {
		t.Fatal("no pinned glyph shown")
	}
	if _, cmd := m.Update(settingsMsg{}); cmd != nil {
		t.Fatal("its own write refreshed again")
	}
}
