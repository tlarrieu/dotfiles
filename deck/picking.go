package main

import (
	"deck/board"
	"deck/ui"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) refillOn(kind, team string, reopen func(lines []string)) {
	if m.picker != nil {
		m.picker.List, m.picker.Reopen = kind+"/"+team, reopen
	}
}

func (m *model) refill(list string, lines []string) {
	old := m.picker
	if old == nil || old.List != list || old.Reopen == nil {
		return
	}
	old.Reopen(lines)
	p := m.picker
	if p == nil || p == old {
		m.picker = old
		return
	}
	p.Take(old)
}

// newPicker: about: the row it's about, closed once that's gone; nil: none
func newPicker(about *board.Row, title string, items []ui.PickItem, multi bool, onDone func([]ui.PickItem) tea.Cmd) *ui.Picker {
	p := ui.NewPicker(title, items, multi, onDone)
	if about == nil || about.Ticket == nil || about.Ticket.ID != unwritten { // (in no list, never gone)
		p.About = rowKey(about)
	}
	return p
}

func (m *model) pickerKey(msg tea.KeyMsg) tea.Cmd { return m.pickerDid(m.picker.Key(msg)) }

func (m *model) pickerMouse(msg tea.MouseMsg) tea.Cmd { return m.pickerDid(m.picker.Mouse(msg)) }

func (m *model) pickerDid(to ui.Outcome) tea.Cmd {
	if to.Closed {
		m.picker = nil
	}
	if to.Why != "" {
		m.say("%s", to.Why)
	}
	if to.Do == nil {
		return nil
	}
	return to.Do()
}

func (m *model) viewPicker(width int) string { return m.picker.View(width) }
