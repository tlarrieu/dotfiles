package main

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// incidentMark: in the bottom line, the services having some: gs tells more
func (m *model) incidentMark() (mark string, serious bool) {
	var names []string
	for _, i := range m.status.Incidents {
		serious = serious || i.Serious
		if !slices.Contains(names, i.Service) {
			names = append(names, i.Service)
		}
	}
	if len(names) == 0 {
		return "", false
	}
	return gIncident + " " + strings.Join(names, ", "), serious
}

// openIncident: gs: its page; more than one: which
func (m *model) openIncident() tea.Cmd {
	all := m.status.Incidents
	switch len(all) {
	case 0:
		m.say("No incident at GitHub's nor Linear's")
		return nil
	case 1:
		return m.browse(all[0].URL, all[0].URL)
	}
	var items []pickItem
	for _, i := range all {
		items = append(items, pickItem{label: i.Service + ": " + i.Title, value: i.URL, note: board.Span(m.now.Sub(i.Since), true, false)})
	}
	m.picker = newPicker(nil, dim.Render("open the page of"), items, false, func(chosen []pickItem) tea.Cmd {
		return m.browse(chosen[0].value, chosen[0].value)
	}).fixedChoices()
	return nil
}
