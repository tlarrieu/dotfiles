package main

import (
	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/notes"
)

// flagEnabled: e on a row with feature flags to enable: ticked off in its
// note; more than one: which
func (m *model) flagEnabled(r *board.Row) tea.Cmd {
	key := noteKey(r)
	tick := func(name string) tea.Cmd {
		m.setNote(key, notes.Tick(m.notes[key], name))
		m.say("%s enabled: ticked off", name)
		return m.reload
	}
	if len(r.ToEnable) == 1 {
		return tick(r.ToEnable[0])
	}
	var items []pickItem
	for _, name := range r.ToEnable {
		items = append(items, pickItem{label: name})
	}
	m.picker = newPicker(r, headed("flag enabled for ", rowRef(r)), items, false, func(chosen []pickItem) tea.Cmd {
		return tick(chosen[0].label)
	}).fixedChoices()
	return nil
}
