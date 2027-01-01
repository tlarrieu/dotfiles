package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// assignIssue: whom it's assigned to, among the org's users and teams: me
// first, then No one, the users by name, the teams (#slug). Its current
// assignee is marked; picking it changes nothing
func (m *model) assignIssue(r *board.Row) tea.Cmd {
	return m.withList(r, "assignees", "assignees", m.openAssignees)
}

func (m *model) openAssignees(r *board.Row, lines []string) {
	type who struct{ id, name string }
	var me *who
	var users, teams []who
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		switch {
		case len(f) > 2 && f[2] == "yes":
			me = &who{f[0], f[1]}
		case strings.HasPrefix(f[0], "team:"):
			teams = append(teams, who{f[0], f[1]})
		default:
			users = append(users, who{f[0], f[1]})
		}
	}
	sort.SliceStable(users, func(i, j int) bool { return lower(users[i].name) < lower(users[j].name) })
	now := r.Issue.Assignee
	assigned := func(it ui.PickItem) ui.PickItem {
		if it.Value == "me" && now == "me" || it.Value == noOne && now == "" ||
			it.Value != "me" && it.Value != noOne && now != "me" && lower(it.Label) == lower(now) {
			it.Note = "assigned"
		}
		return it
	}
	var items []ui.PickItem
	if me != nil {
		items = append(items, assigned(ui.PickItem{Label: me.name, Value: "me", Glyph: theme.Accent.Render(glyphs.Assignee + " ")}))
	}
	items = append(items, assigned(ui.PickItem{Label: "No one", Value: noOne, Glyph: theme.Dim.Render(glyphs.Unassigned + " ")}))
	for _, u := range users {
		items = append(items, assigned(ui.PickItem{Label: u.name, Value: u.id, Glyph: theme.Dim.Render(glyphs.Assignee + " ")}))
	}
	for _, t := range teams {
		items = append(items, assigned(ui.PickItem{Label: t.name, Value: t.id, Glyph: theme.Dim.Render(gReviewTeam + " ")}))
	}
	ids := map[string]string{}
	if me != nil {
		ids["me"] = me.id
	}
	m.picker = newPicker(r, headed("assignee on ", r.Issue.Short), items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		if to.Note == "assigned" {
			return nil
		}
		id, name, done := to.Value, to.Label, to.Label+"'s now"
		switch to.Value {
		case noOne:
			id, name, done = "", "", "no one's now"
		case "me":
			id, name, done = ids["me"], "me", "yours now"
		}
		return m.saveIssue(r, done, map[string]any{"assignedTo": id}, func(r *board.Row) { r.Issue.Assignee = name })
	})
	if now == "me" && len(items) > 1 { // mine: No one, to let it go
		m.picker.Sel = 1
	}
}

// saveIssue: the issue's fields updated, then edit on its row at once, until
// sentry-issues lists it again
func (m *model) saveIssue(r *board.Row, done string, fields map[string]any, edit func(*board.Row)) tea.Cmd {
	data, _ := json.Marshal(fields)
	return m.change(r, r.Issue.Short, done, "not saved", []string{"sentry-issues"}, edit, "sentry_update", r.Issue.ID, string(data))
}

// setIssueStatus: s: resolved, in the next release, or archived (Sentry's
// own choices); its row fades at once, gone once sentry-issues lists the
// unresolved issues again
func (m *model) setIssueStatus(r *board.Row) tea.Cmd {
	type status struct {
		label, glyph, done string
		fields             map[string]any
	}
	statuses := []status{
		{"Resolve", theme.Green.Render(gTicketDone + " "), "resolved", map[string]any{"status": "resolved"}},
		{"Resolve in the next release", theme.Green.Render(glyphs.Deploying + " "), "resolved in the next release",
			map[string]any{"status": "resolvedInNextRelease"}},
		{"Archive until it escalates", theme.Dim.Render(glyphs.Archive + " "), "archived until it escalates",
			map[string]any{"status": "ignored", "substatus": "archived_until_escalating"}},
	}
	// Until it happens n times more (Sentry's counts)
	for _, n := range []int{10, 100, 1000} {
		statuses = append(statuses, status{fmt.Sprintf("Archive until it happens %d more times", n), theme.Dim.Render(glyphs.Archive + " "),
			fmt.Sprintf("archived until it happens %d more times", n),
			map[string]any{"status": "ignored", "substatus": "archived_until_condition_met", "statusDetails": map[string]any{"ignoreCount": n}}})
	}
	statuses = append(statuses, status{"Archive forever", theme.Dim.Render(glyphs.Archive + " "), "archived for good",
		map[string]any{"status": "ignored", "substatus": "archived_forever"}})
	var items []ui.PickItem
	byLabel := map[string]status{}
	for _, st := range statuses {
		items = append(items, ui.PickItem{Label: st.label, Glyph: st.glyph})
		byLabel[st.label] = st
	}
	m.picker = newPicker(r, headed("status on ", r.Issue.Short), items, false, func(chosen []ui.PickItem) tea.Cmd {
		st := byLabel[chosen[0].Label]
		return m.saveIssue(r, st.done, st.fields, func(r *board.Row) { r.Faded = true })
	}).FixedChoices()
	return nil
}
