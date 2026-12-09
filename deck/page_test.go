package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+d, ctrl+u, the details hidden: the list half a page down, up, the
// cursor where it was on screen (as in vim); shown: the details scroll
func TestHalfPage(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 16})
	ctrl := func(k tea.KeyType) { m.Update(tea.KeyMsg{Type: k}); m.View() }
	m.View()
	half := m.listHeight() / 2
	start := m.rowLines[m.cursor] - m.offset
	ctrl(tea.KeyCtrlD)
	if m.offset < half || m.offset > half+2 || m.cursor == 0 { // (snapped up to a header, maybe)
		t.Fatalf("ctrl+d: offset %d (want %d, up to 2 more), cursor %d", m.offset, half, m.cursor)
	}
	if line := m.rowLines[m.cursor] - m.offset; line < start || line > start+4 { // (the first row there: past a header, maybe)
		t.Errorf("ctrl+d: cursor on screen line %d, was on %d", line, start)
	}
	for range 20 {
		ctrl(tea.KeyCtrlD)
	}
	if m.cursor != len(m.visible)-1 {
		t.Errorf("ctrl+d at the end: cursor %d of %d", m.cursor, len(m.visible))
	}
	for range 20 {
		ctrl(tea.KeyCtrlU)
	}
	if m.cursor != 0 || m.offset != 0 {
		t.Errorf("ctrl+u at the top: cursor %d, offset %d", m.cursor, m.offset)
	}
	press(m, "tab") // the details shown: the list still; pgdn the details
	ctrl(tea.KeyCtrlD)
	if m.cursor == 0 {
		t.Errorf("details shown: ctrl+d, the cursor not moved")
	}
	at := m.cursor
	press(m, "pgdown")
	if m.cursor != at {
		t.Errorf("pgdn: cursor %d (was %d)", m.cursor, at)
	}
}
