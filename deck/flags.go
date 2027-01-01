package main

import (
	"deck/ui"

	"deck/board"
	"deck/notes"

	tea "github.com/charmbracelet/bubbletea"
)

// handled: space on a row with feature flags to enable: ticked off in its note.
// More than one, or open comments too: which.
func (m *model) handled(r *board.Row) tea.Cmd {
	key := noteKey(r)
	tick := func(name string) tea.Cmd {
		m.editNote(key, func(now string) string { return notes.Tick(now, name) })
		m.say("%s enabled: ticked off", name)
		return m.reload
	}
	talk := m.talkToHandle(r)
	if len(r.ToEnable) == 1 && !talk {
		return tick(r.ToEnable[0])
	}
	var items []ui.PickItem
	if talk {
		items = append(items, ui.PickItem{Label: "comments"})
	}
	for _, name := range r.ToEnable {
		items = append(items, ui.PickItem{Label: "flag " + name, Value: name})
	}
	m.picker = newPicker(r, headed("mark handled on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		switch name := chosen[0].Value; {
		case name != "":
			return tick(name)
		case r.Ticket != nil:
			return m.acknowledgeTalk(r)
		}
		return m.acknowledge(r)
	}).FixedChoices()
	return nil
}

// talkToHandle: whether r has comments to acknowledge. Its row no longer counts
// them once merged: its details tell then, if fetched.
func (m *model) talkToHandle(r *board.Row) bool {
	if r.Asks() {
		return true
	}
	if r.Ticket != nil {
		return r.Ticket.Talk != ""
	}
	if r.Threads+r.Comments > 0 {
		return true
	}
	d := m.details[detailKey(r)]
	if d == nil {
		return false
	}
	for _, t := range d.Threads {
		if !t.Resolved && !t.Draft && !t.Acked {
			return true
		}
	}
	for i := len(d.Comments) - 1; i >= 0 && !d.Comments[i].Mine; i-- {
		if c := d.Comments[i]; !c.Acked && c.Hidden == "" {
			return true
		}
	}
	return false
}
