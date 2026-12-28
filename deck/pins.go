package main

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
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
	var items []pickItem
	for _, s := range m.status.Spaces {
		glyph := gProject
		if s.Team {
			glyph = gTeam
		}
		checked := slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, s.Name) })
		items = append(items, pickItem{label: s.Name, value: s.Name, glyph: dim.Render(glyph + " "), checked: checked})
	}
	m.picker = newPicker(nil, headed(title, ""), items, true, func(chosen []pickItem) tea.Cmd {
		is := map[string]bool{}
		for _, it := range chosen {
			is[strings.ToLower(it.value)] = true
		}
		kept := []string{} // none: [], not null
		seen := map[string]bool{}
		for _, name := range names {
			if k := strings.ToLower(name); !seen[k] && (is[k] || !m.listed(name)) {
				kept, seen[k] = append(kept, name), true
			}
		}
		for _, it := range chosen {
			if k := strings.ToLower(it.value); !seen[k] {
				kept, seen[k] = append(kept, it.value), true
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
	at := map[string]int{}
	for i, s := range m.status.Spaces {
		at[s.Key] = i
	}
	var rows []*board.Row
	for _, r := range m.rows {
		if r.Group != board.Projects {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(tickets, func(i, j int) bool { return at[tickets[i].Space] < at[tickets[j].Space] })
	m.rows = append(rows, tickets...)
	m.refilter()
}
