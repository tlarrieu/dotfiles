package main

import (
	"deck/diff"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func unsentFiles(m *model) int {
	entries, _ := os.ReadDir(m.unsentDir)
	return len(entries)
}

// Left, then back in the next deck, q telling nothing; sent or discarded,
// gone from the disk
func TestUnsentKept(t *testing.T) {
	m, _ := demoModel(t)
	m.unsentDir = filepath.Join(t.TempDir(), "unsent")
	pick(t, m, "#4127")
	press(m, "A")
	typed(m, "Half a note")
	press(m, "esc")
	m.keepUnsent(talkBox{row: "pr:a/b#1", tab: 2, key: "line 4", code: 7, path: "a.go", note: true, end: 3, was: "w",
		first: diff.Ref{Side: "LEFT", Num: 3}, last: diff.Ref{Side: "RIGHT", Num: 4}}, "On lines")
	m.keepUndescribed("pr:a/b#1", undescribed{"Title\n\nMine", "Title\n\nTheirs"})
	m.leave("agent\x00on", leftText{"Look", "", []string{"/tmp/a.png"}})
	if m.quit() == nil {
		t.Errorf("kept, told all the same: %q", m.note)
	}

	next, _ := demoModel(t)
	next.loadUnsent(m.unsentDir)
	if !reflect.DeepEqual(next.talkDrafts, m.talkDrafts) || !reflect.DeepEqual(next.leftTexts, m.leftTexts) || !reflect.DeepEqual(next.undescribed, m.undescribed) {
		t.Fatalf("not as left:\n%+v\n%+v\n%+v", next.talkDrafts, next.leftTexts, next.undescribed)
	}
	pick(t, next, "#4127")
	press(next, "A")
	inBox(t, next, "in the next deck", "Half a note")
	if unsentFiles(next) != 4 {
		t.Errorf("%d files, want 4", unsentFiles(next))
	}
	press(next, "ctrl+c")
	if unsentFiles(next) != 3 {
		t.Errorf("discarded: %d files, want 3", unsentFiles(next))
	}
	press(next, "ctrl+z", "esc")
	if unsentFiles(next) != 4 {
		t.Errorf("brought back: %d files, want 4", unsentFiles(next))
	}
	press(next, "A", "enter")
	if unsentFiles(next) != 3 {
		t.Errorf("saved: %d files, want 3", unsentFiles(next))
	}
}

// Not written, or a work note's, which goes with deck: still told
func TestUnsentLost(t *testing.T) {
	m, _ := demoModel(t)
	m.unsentDir = filepath.Join(t.TempDir(), "unsent")
	m.leave(workNoteKey+"1", leftText{text: "Rename"})
	if m.quit() != nil || !strings.Contains(m.note, "1 unsent draft") {
		t.Errorf("a work note's: %q", m.note)
	}
	m, _ = demoModel(t)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m.unsentDir = filepath.Join(file, "unsent")
	m.leave("a", leftText{text: "Not yet"})
	if m.quit() != nil || !strings.Contains(m.note, "1 unsent draft") {
		t.Errorf("not written: %q", m.note)
	}
}

// Its line elsewhere in the pane by then: found by its number
func TestUnsentLineMoved(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c")
	drawn(m, "c")
	typed(m, "Half a thought")
	press(m, "esc")
	for k, d := range m.talkDrafts {
		at := d.box.code
		for _, code := range []int{at + 2, 9999} {
			d.box.code = code
			if got := m.codeAt(d.box); got != at {
				t.Errorf("from %d: at %d, want %d", code, got, at)
			}
		}
		m.talkDrafts[k] = d
	}
	m.drawn = false
	if !shown(m, "Half a thought") {
		t.Error("not shown")
	}
	for k, d := range m.talkDrafts {
		d.box.last.Num = 9999
		m.talkDrafts[k] = d
		if m.codeAt(d.box) >= 0 {
			t.Error("a line gone: found")
		}
	}
}
