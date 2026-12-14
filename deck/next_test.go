package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// u: the next view, what needs me alone, by level then the newest first,
// under each level's header, on the top one; u again: back, on the same row
func TestNextView(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 60})
	press(m, "u")
	if m.mode != nextMode || len(m.visible) == 0 {
		t.Fatalf("mode %v, %d rows", m.mode, len(m.visible))
	}
	for i, r := range m.visible {
		if !r.NeedsMe {
			t.Errorf("%s shown, needing nothing", r.Key)
		}
		if i > 0 {
			a, b := m.visible[i-1], r
			if b.Level.Over(a.Level) || a.Level == b.Level && m.levelAt(b).After(m.levelAt(a)) {
				t.Errorf("%s (%s) after %s (%s)", b.Key, b.Level, a.Key, a.Level)
			}
		}
	}
	if m.visible[0].Level != board.Blocked {
		t.Errorf("first: %s, %s", m.visible[0].Key, m.visible[0].Level)
	}
	if m.cursor != 0 {
		t.Errorf("on row %d, not the top one", m.cursor)
	}
	view := m.View()
	for _, want := range []string{"deck › focus", "Blocked", "To review", "Pull requests", "When you can"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in\n%s", want, view)
		}
	}
	m.cursor = 1
	key := m.selected().Key
	press(m, "u")
	if m.mode != stagesMode || m.selected() == nil || m.selected().Key != key {
		t.Errorf("back: mode %v, on %v", m.mode, m.selected())
	}
}

// A row's level mark: since it took its level (first seen: since its own
// time), anew once it changes, dropped once it needs nothing; kept across
// runs
func TestLevelMarks(t *testing.T) {
	m, _ := demoModel(t)
	r := m.rows[0]
	r.SetLevel(board.Blocked)
	r.Since = m.now.Add(-time.Hour)
	delete(m.levelMarks, r.Key)
	m.trackLevels()
	if at := m.levelAt(r); !at.Equal(r.Since) {
		t.Errorf("first seen: since %v, want its own %v", at, r.Since)
	}
	m.now = m.now.Add(time.Minute)
	r.SetLevel(board.Done)
	m.trackLevels()
	if at := m.levelAt(r); !at.Equal(m.now) {
		t.Errorf("changed: since %v, want now %v", at, m.now)
	}
	m.levelsFile = filepath.Join(t.TempDir(), "levels")
	m.levelsDirty = true
	m.flushLevels()
	if got := loadLevels(m.levelsFile)[r.Key]; got.level != board.Done || got.at.Unix() != m.now.Unix() {
		t.Errorf("kept: %+v", got)
	}
	r.SetLevel(board.None)
	m.trackLevels()
	if _, ok := m.levelMarks[r.Key]; ok {
		t.Error("needing nothing: still marked")
	}
	if err := os.WriteFile(m.levelsFile, []byte("k\t99\t1\nj\tx\t1\ni\t2\t5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadLevels(m.levelsFile); len(got) != 1 || got["i"].level != board.Stuck {
		t.Errorf("read: %+v", got)
	}
}

// super+u: deck on what needs me the most, in the next view, its details
// shown, then, again, on what comes after, around; from any view; the
// filter cleared if it hides it; a dialog open: nothing done
func TestGoNext(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 60})
	ranking := m.ranking()
	if len(ranking) < 3 {
		t.Fatalf("%d rows ranked", len(ranking))
	}
	on := func(i int) {
		t.Helper()
		if r := m.selected(); r == nil || r.Key != ranking[i].Key || !m.detailShown() || m.mode != nextMode {
			t.Errorf("on %v (details %v) in %v, want %s in the next view", r, m.detailShown(), m.mode, ranking[i].Key)
		}
	}
	m.Update(nextMsg{top: true})
	on(0)
	if m.visible[m.cursor].Level != board.Blocked {
		t.Errorf("top: %s", m.visible[m.cursor].Level)
	}
	m.Update(nextMsg{})
	on(1)
	m.cursor = slices.IndexFunc(m.visible, func(r *board.Row) bool { return r.Key == ranking[len(ranking)-1].Key })
	m.Update(nextMsg{})
	on(0)

	// from the other views
	for _, key := range []string{" ", "$"} {
		press(m, "u", key) // (out of the next view, into another)
		if m.mode == nextMode || m.mode == stagesMode {
			t.Fatalf("%q: mode %v", key, m.mode)
		}
		m.Update(nextMsg{top: true})
		on(0)
	}

	// hidden by the filter
	press(m, "u")
	m.filter.SetValue("nothing matches this")
	m.refilter()
	m.Update(nextMsg{top: true})
	if m.filter.Value() != "" {
		t.Errorf("filter %q", m.filter.Value())
	}
	on(0)

	// a dialog open: only told
	press(m, "u")
	m.filtering = true
	key := m.selected().Key
	m.Update(nextMsg{})
	if m.selected().Key != key || m.mode != stagesMode {
		t.Errorf("filtering: moved to %s in %v", m.selected().Key, m.mode)
	}
}
