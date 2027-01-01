package main

import (
	"deck/archive"
	"deck/board"
	"deck/glyphs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// snoozing: the demo's board, a Tuesday at 15:00, the picker open on key
func snoozing(t *testing.T, key string) *model {
	t.Helper()
	m, _ := demoModel(t)
	resize(m, 160, 50)
	m.now = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
	if r := rowOf(t, m, key); r.Ticket == nil {
		r.Said, r.Spoken = 1000, 1000
	}
	m.setRows(m.rows, m.status, false)
	pickKey(t, m, key)
	press(m, "b")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	return m
}

func TestSnooze(t *testing.T) {
	const key = archivedKey
	for k, want := range map[string][2]string{"1": {"16:00", "1h"}, "2": {"18:00", "3h"}, "3": {"tomorrow 06:00", "15h"}, "4": {"Mon 06:00", "6d"}} {
		m := snoozing(t, key)
		press(m, k)
		if m.visibleAt(key) >= 0 {
			t.Fatalf("%s: listed still", k)
		}
		wantIn(t, m.note, "#4120 snoozed till "+want[0])
		wantIn(t, ansi.Strip(m.viewList(140)), "1 archived") // with those archived
		until := m.archived[key].Until
		press(m, "g", "e")
		wantIn(t, ansi.Strip(m.viewList(140)), glyphs.Snooze+" "+want[1])
		press(m, "g", "e")
		saved := -1
		m.saveArchive = func(all map[string]archive.Entry) error { saved = len(all); return nil }
		m.Update(clockMsg(until.Add(-time.Second)))
		if m.visibleAt(key) >= 0 || saved >= 0 {
			t.Errorf("%s: back early", k)
		}
		m.Update(clockMsg(until)) // deck open meanwhile: on the second
		if m.visibleAt(key) < 0 || saved != 0 || !m.unseen(rowOf(t, m, key)) {
			t.Errorf("%s: not back, or not new", k)
		}
	}
}

// Before its time, as one archived
func TestSnoozeActivity(t *testing.T) {
	m := snoozing(t, archivedKey)
	press(m, "4")
	rowOf(t, m, archivedKey).Spoken = m.now.Unix() + 1
	again(m)
	if m.visibleAt(archivedKey) < 0 || len(m.archived) != 0 {
		t.Error("someone's word: snoozed still")
	}
}

// The time picked last: under the cursor the next time, in another deck too
func TestSnoozeRemembered(t *testing.T) {
	m := snoozing(t, archivedKey)
	m.snoozeFile = filepath.Join(t.TempDir(), "snooze")
	if m.picker.Sel != 0 {
		t.Errorf("at first: on %d", m.picker.Sel)
	}
	press(m, "j", "j", "esc")
	press(m, "b")
	if m.picker.Sel != 0 {
		t.Error("esc: remembered")
	}
	press(m, "j", "j", "enter")
	other := snoozing(t, "pr:acme/api#4133")
	other.picker = nil
	other.snoozeFile = m.snoozeFile
	press(other, "b")
	if other.picker.Sel != 2 {
		t.Errorf("on %d", other.picker.Sel)
	}
	press(other, "enter")
	if got := other.archived["pr:acme/api#4133"].Until; !got.Equal(archive.Morning(other.now)) {
		t.Errorf("till %v", got)
	}
}

func TestSnoozeDate(t *testing.T) {
	m := snoozing(t, archivedKey)
	press(m, "5")
	if m.picker == nil || m.picker.Cal == nil {
		t.Fatal("no calendar")
	}
	press(m, "h", "k") // today: its morning's over
	if got := m.picker.Cal.Day.Day(); got != 30 {
		t.Errorf("on the %d", got)
	}
	press(m, "j", "j", "enter")
	want := time.Date(2027, 1, 13, 6, 0, 0, 0, time.Local)
	if got := m.archived[archivedKey].Until; !got.Equal(want) {
		t.Errorf("till %v", got)
	}
	wantIn(t, m.note, "till Wed 13 Jan 06:00")
}

// b in the archive: when it's back changed, for all those put away together;
// one archived too
func TestSnoozeAgain(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 50)
	m.now = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
	ticket, sub, one, two := joinedRows()
	m.setRows([]*board.Row{ticket, sub, one, two}, m.status, false)
	pickKey(t, m, "linear:X-1")
	press(m, "e")
	press(m, "g", "e")
	pickKey(t, m, "pr:o/api#2")
	press(m, "b", "1")
	if len(m.archived) != 4 {
		t.Fatalf("%d archived", len(m.archived))
	}
	for key, e := range m.archived {
		if !e.Until.Equal(m.now.Add(time.Hour)) {
			t.Errorf("%s: till %v", key, e.Until)
		}
	}
	if n := strings.Count(ansi.Strip(m.viewList(140)), glyphs.Snooze); n != 1 {
		t.Errorf("a tree's time told %d times", n)
	}
	press(m, "e")
	if len(m.archived) != 0 {
		t.Error("e: not back")
	}
}

func TestSnoozeRefused(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "b")
	if m.picker != nil || !strings.Contains(m.note, "an agent is on it") {
		t.Errorf("an agent's: %q", m.note)
	}
	press(m, "g", "b")
	for i, r := range m.visible {
		m.move(i)
		for _, k := range []string{"e", "b"} {
			m.note = ""
			if press(m, k); m.picker != nil || len(m.archived) != 0 || !strings.Contains(m.note, "Nothing to archive") {
				t.Fatalf("%s on %s in the projects' view: %q", k, r.Key, m.note)
			}
		}
	}
}

// Archived or snoozed: on its project's board still, a mark telling so
func TestPutAwayOnBoard(t *testing.T) {
	for mark, keys := range map[string][]string{glyphs.Archive: {"e"}, glyphs.Snooze + " 1h": {"b", "1"}} {
		m, _ := demoModel(t)
		resize(m, 160, 50)
		line := func() string {
			t.Helper()
			press(m, "g", "b")
			defer press(m, "g", "b")
			m.move(0)
			view := ansi.Strip(m.viewList(140))
			if strings.Contains(view, "archived") {
				t.Errorf("%q: told as hidden:\n%s", keys, view)
			}
			for _, l := range strings.Split(view, "\n") {
				if strings.Contains(l, "(INV-31)") {
					return l
				}
			}
			return ""
		}
		press(m, "z", "a") // Bob's
		if l := line(); l == "" || strings.Contains(l, mark) {
			t.Fatalf("before: %q", l)
		}
		pickKey(t, m, "linear:INV-31")
		press(m, keys...)
		if len(m.archived) == 0 || m.visibleAt("linear:INV-31") >= 0 {
			t.Fatalf("%q: listed still", keys)
		}
		wantIn(t, line(), mark)
	}
}
