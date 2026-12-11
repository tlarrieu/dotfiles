package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// a on a Sentry issue: whom it's assigned to, picked among the
// organization's users and teams (see sentry_assignees, lib/sentry.sh): me
// first (the cursor there; mine already: on No one), No one, the users by
// name, then the teams (#<slug>, a group's glyph); its assignee now marked
// (picked: nothing changes)
func (m *model) assignIssue(r *board.Row) tea.Cmd {
	return m.withList(r, "assignees", "assignees", m.openAssignees)
}

func (m *model) openAssignees(r *board.Row, lines []string) {
	type who struct{ id, name string }
	var me *who
	var users, teams []who
	for _, l := range lines {
		f := strings.Split(l, "\t") // id (user:…, team:…), name, me (yes: me)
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
	now := r.Issue.Assignee // me, #<a team's slug>, a name, "" no one
	assigned := func(it pickItem) pickItem {
		if it.value == "me" && now == "me" || it.value == noOne && now == "" ||
			it.value != "me" && it.value != noOne && now != "me" && lower(it.label) == lower(now) {
			it.note = "assigned"
		}
		return it
	}
	var items []pickItem
	if me != nil {
		items = append(items, assigned(pickItem{label: me.name, value: "me", glyph: accent.Render(gAssignee + " ")}))
	}
	items = append(items, assigned(pickItem{label: "No one", value: noOne, glyph: dim.Render(gUnassigned + " ")}))
	for _, u := range users {
		items = append(items, assigned(pickItem{label: u.name, value: u.id, glyph: dim.Render(gAssignee + " ")}))
	}
	for _, t := range teams {
		items = append(items, assigned(pickItem{label: t.name, value: t.id, glyph: dim.Render(gReviewTeam + " ")}))
	}
	ids := map[string]string{} // me's id, by "me"
	if me != nil {
		ids["me"] = me.id
	}
	m.picker = newPicker(r, bold.Render(r.Issue.Short)+": assign it to", items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		if to.note == "assigned" {
			return nil // (as it is)
		}
		id, name, done := to.value, to.label, to.label+"'s now"
		switch to.value {
		case noOne:
			id, name, done = "", "", "no one's now"
		case "me":
			id, name, done = ids["me"], "me", "yours now"
		}
		return m.saveIssue(r, done, map[string]any{"assignedTo": id}, func(r *board.Row) { r.Issue.Assignee = name })
	})
	if now == "me" && len(items) > 1 { // mine: No one, to let it go
		m.picker.sel = 1
	}
}

// saveIssue: the issue's fields updated (see sentry_update), then edit
// on its row at once, until sentry-issues lists it again
func (m *model) saveIssue(r *board.Row, done string, fields map[string]any, edit func(*board.Row)) tea.Cmd {
	data, _ := json.Marshal(fields)
	issue, short := r.Issue.ID, r.Issue.Short
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh("sentry_update", issue, string(data)); err != nil {
			return doneMsg{note: short + ": not saved: " + err.Error(), failed: true}
		}
		return doneMsg{note: short + ": " + done, rerun: []string{"sentry-issues"}, edit: edit}
	})
}

// s on a Sentry issue: resolved, in the next release, archived until it
// escalates, until it happens so many times more, or for good (Sentry's
// own choices); its row faded at once, gone
// as sentry-issues lists the view again (unresolved issues alone)
func (m *model) setIssueStatus(r *board.Row) tea.Cmd {
	type status struct {
		label, glyph, done string
		fields             map[string]any
	}
	statuses := []status{
		{"Resolve", green.Render(gTicketDone + " "), "resolved", map[string]any{"status": "resolved"}},
		{"Resolve in the next release", green.Render(gDeploying + " "), "resolved in the next release",
			map[string]any{"status": "resolvedInNextRelease"}},
		{"Archive until it escalates", dim.Render(gArchive + " "), "archived until it escalates",
			map[string]any{"status": "ignored", "substatus": "archived_until_escalating"}},
	}
	// Until it happens n times more (Sentry's own counts, as its menu offers)
	for _, n := range []int{10, 100, 1000} {
		statuses = append(statuses, status{fmt.Sprintf("Archive until it happens %d more times", n), dim.Render(gArchive + " "),
			fmt.Sprintf("archived until it happens %d more times", n),
			map[string]any{"status": "ignored", "substatus": "archived_until_condition_met", "statusDetails": map[string]any{"ignoreCount": n}}})
	}
	statuses = append(statuses, status{"Archive forever", dim.Render(gArchive + " "), "archived for good",
		map[string]any{"status": "ignored", "substatus": "archived_forever"}})
	var items []pickItem
	byLabel := map[string]status{}
	for _, st := range statuses {
		items = append(items, pickItem{label: st.label, glyph: st.glyph})
		byLabel[st.label] = st
	}
	m.picker = newPicker(r, bold.Render(r.Issue.Short)+": its status", items, false, func(chosen []pickItem) tea.Cmd {
		st := byLabel[chosen[0].label]
		return m.saveIssue(r, st.done, st.fields, func(r *board.Row) { r.Faded = true })
	})
	return nil
}
