package main

import (
	"testing"
)

// q is told of what's in memory alone, and of what's being sent
func TestQuitUnsaved(t *testing.T) {
	m, _ := demoModel(t)
	if lost := m.unsaved(); len(lost) != 0 {
		t.Fatalf("nothing to lose: %q", lost)
	}
	m.keepUnsent(talkBox{row: "a", key: "new"}, "Half a comment")
	m.leave("a", leftText{text: "Not yet"})
	m.workNotes = map[string][]*workNote{"w": {{text: "Rename"}, {text: "Told", sent: true}}}
	m.hold("a")
	if cmd := m.quit(); cmd != nil || m.note != "Quitting may lose: 2 unsent drafts, 1 unsent note, 1 change under way · q again: quit" {
		t.Errorf("told %q", m.note)
	}
	if m.quit() == nil {
		t.Error("q again: not quit")
	}
}
