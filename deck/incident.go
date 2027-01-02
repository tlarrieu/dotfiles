package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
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

// failingMark: in the bottom line, the services unanswering for staleAfter,
// each since when: their rows are that old, however fresh the board. A passing
// failure isn't worth it (see failShown). Then those I'm signed out of, under
// a glyph of their own: not failing, mine to sign in again. gs tells why
func (m *model) failingMark() string {
	var failing, out []string
	for _, s := range []string{"GitHub", "Sentry", "Linear"} {
		if since, ok := m.status.Failing[s]; ok && m.now.Sub(since) >= staleAfter {
			failing = append(failing, s+" "+board.Span(m.now.Sub(since), true, false))
		}
	}
	if m.status.LinearOut != "" {
		out = append(out, "Linear")
	}
	var told []string
	if len(failing) > 0 {
		told = append(told, glyphs.Failure+" "+strings.Join(failing, ", "))
	}
	if len(out) > 0 {
		told = append(told, glyphs.SignedOut+" "+strings.Join(out, ", "))
	}
	return strings.Join(told, " ")
}

// openIncident: gs: its page; more than one: which; none: what fails, why
func (m *model) openIncident() tea.Cmd {
	all := m.status.Incidents
	switch len(all) {
	case 0:
		if f := failure(m.status); f != "" {
			m.warn("%s", f)
			return nil
		}
		m.say("No incident at GitHub's nor Linear's")
		return nil
	case 1:
		return m.browse(all[0].URL, all[0].URL)
	}
	var items []ui.PickItem
	for _, i := range all {
		items = append(items, ui.PickItem{Label: i.Service + ": " + i.Title, Value: i.URL, Note: board.Span(m.now.Sub(i.Since), true, false)})
	}
	m.picker = newPicker(nil, theme.Dim.Render("open the page of"), items, false, func(chosen []ui.PickItem) tea.Cmd {
		return m.browse(chosen[0].Value, chosen[0].Value)
	}).FixedChoices()
	return nil
}
