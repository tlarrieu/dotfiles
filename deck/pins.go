package main

import (
	"deck/board"
	"deck/theme"
	"deck/ui"
	"encoding/json"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) pinSpaces() tea.Cmd {
	return m.pickSpaces("pins", board.PinnedSpaces(), func(pinned []string) tea.Cmd {
		m.applyPins(pinned)
		return m.saveSetting("Pins", ".linear.pinned", pinned)
	})
}

// pickSpaces: names: those checked; picked gets the kept ones in their order
// (those not listed too), new ones after
func (m *model) pickSpaces(title string, names []string, picked func([]string) tea.Cmd) tea.Cmd {
	if len(m.status.Spaces) == 0 {
		m.say("No project listed (linear-projects): none to pick")
		return nil
	}
	var items []ui.PickItem
	for _, s := range m.status.Spaces {
		checked := slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, s.Name) })
		items = append(items, ui.PickItem{Label: s.Name, Value: s.Name, Glyph: theme.Dim.Render(kindGlyph(s) + " "), Checked: checked})
	}
	m.picker = newPicker(nil, headed(title, ""), items, true, func(chosen []ui.PickItem) tea.Cmd {
		is := map[string]bool{}
		for _, it := range chosen {
			is[strings.ToLower(it.Value)] = true
		}
		kept := []string{} // none: [], not null
		seen := map[string]bool{}
		for _, name := range names {
			if k := strings.ToLower(name); !seen[k] && (is[k] || !m.listed(name)) {
				kept, seen[k] = append(kept, name), true
			}
		}
		for _, it := range chosen {
			if k := strings.ToLower(it.Value); !seen[k] {
				kept, seen[k] = append(kept, it.Value), true
			}
		}
		return picked(kept)
	})
	return nil
}

// saveSetting: what: told, if not saved
func (m *model) saveSetting(what, path string, value any) tea.Cmd {
	data, _ := json.Marshal(value)
	m.ownSettings = time.Now()
	return func() tea.Msg {
		if _, err := m.sh("deck_set_setting", path, string(data)); err != nil {
			return noteMsg{what + ": not saved: " + err.Error(), true}
		}
		return nil
	}
}

func (m *model) listed(name string) bool {
	for _, s := range m.status.Spaces {
		if strings.EqualFold(s.Name, name) {
			return true
		}
	}
	return false
}

func (m *model) applyPins(pinned []string) {
	var tickets []*board.Row
	for _, r := range m.rows {
		if r.Group == board.Projects {
			tickets = append(tickets, r)
		}
	}
	m.status.Spaces = board.OrderSpaces(m.status.Spaces, tickets, m.status.Duty.Projects, pinned)
	m.rows = board.Headed(m.rows, m.status.Spaces)
	m.refilter()
}
