package main

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// gp, wherever: the Linear spaces (projects, team boards) to pin, ticked,
// those pinned already ticked, as the projects' view orders them; picked:
// pinned (linear.pinned, see board.PinnedSpaces), those kept in their
// order, those added after them, the view sorted again at once
func (m *model) pinSpaces() tea.Cmd {
	if len(m.status.Spaces) == 0 {
		m.say("No project listed (linear-projects): none to pin")
		return nil
	}
	var items []pickItem
	for _, s := range m.status.Spaces {
		glyph := gProject
		if s.Team {
			glyph = gTeam
		}
		items = append(items, pickItem{label: s.Name, value: s.Name, glyph: dim.Render(glyph + " "), checked: s.Pinned})
	}
	m.picker = newPicker(nil, bold.Render("Pin")+": what you focus on", items, true, func(chosen []pickItem) tea.Cmd {
		picked := map[string]bool{}
		for _, it := range chosen {
			picked[strings.ToLower(it.value)] = true
		}
		var pinned []string
		seen := map[string]bool{}
		for _, name := range board.PinnedSpaces() { // (those listed no more: kept, pinned again once back)
			if k := strings.ToLower(name); !seen[k] && (picked[k] || !m.listed(name)) {
				pinned, seen[k] = append(pinned, name), true
			}
		}
		for _, it := range chosen {
			if k := strings.ToLower(it.value); !seen[k] {
				pinned, seen[k] = append(pinned, it.value), true
			}
		}
		m.applyPins(pinned)
		data, _ := json.Marshal(pinned)
		if pinned == nil {
			data = []byte("[]")
		}
		m.ownSettings = time.Now()
		return func() tea.Msg {
			if _, err := m.sh("deck_set_setting", ".linear.pinned", string(data)); err != nil {
				return noteMsg{"Pins: not saved: " + err.Error(), true}
			}
			return nil
		}
	})
	return nil
}

// listed: whether a space by that name (any case) is listed
func (m *model) listed(name string) bool {
	for _, s := range m.status.Spaces {
		if strings.EqualFold(s.Name, name) {
			return true
		}
	}
	return false
}

// applyPins: the spaces ordered again, pinned as pinned names them, their
// rows with them (each space's as it was), at once
func (m *model) applyPins(pinned []string) {
	var tickets []*board.Row
	for _, r := range m.rows {
		if r.Group == board.Projects {
			tickets = append(tickets, r)
		}
	}
	m.status.Spaces = board.OrderSpaces(m.status.Spaces, tickets, pinned)
	at := map[string]int{}
	for i, s := range m.status.Spaces {
		at[s.Key] = i
	}
	var rows []*board.Row // the others as they were, then the spaces' (as Load puts them)
	for _, r := range m.rows {
		if r.Group != board.Projects {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(tickets, func(i, j int) bool { return at[tickets[i].Space] < at[tickets[j].Space] })
	m.rows = append(rows, tickets...)
	m.refilter()
}
