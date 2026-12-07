package main

import (
	"encoding/json"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The projects' view's: my Linear projects and my teams' boards, their
// open tickets (see board.Spaces), and what to do with one: take it or
// leave it (space), its labels (l), its project (m). Each saved through
// linear_save, on its row at once (see doneMsg's edit), the trackers
// asked again (linear-issues too: what's mine changes)

// spacesFresh: how long linear-projects' list holds, the view entered
// again (a refresh takes some 40 seconds, in the background)
const spacesFresh = 2 * time.Minute

// enterProjects: linear-projects asked again, its list older than
// spacesFresh (none under way)
func (m *model) enterProjects() tea.Cmd {
	if m.refreshing || time.Since(m.spacesAsked) < spacesFresh {
		return nil
	}
	m.spacesAsked, m.refreshing = time.Now(), true
	return tea.Batch(m.startSpinner(), m.refresh("linear-projects"))
}

// saveTicket: fields saved on r's ticket (see linear_save), as what (its
// note, done), edit on its row at once
func (m *model) saveTicket(r *board.Row, what, done string, fields map[string]any, edit func(*board.Row)) tea.Cmd {
	data, _ := json.Marshal(fields)
	id, key := r.Ticket.ID, r.Key
	return m.work(what+" "+id, func() tea.Msg {
		if _, err := m.sh("linear_save", id, string(data)); err != nil {
			return doneMsg{note: id + ": not saved: " + err.Error(), failed: true}
		}
		return doneMsg{note: id + ": " + done, rerun: []string{"linear-projects", "linear-issues"}, key: key, edit: edit}
	})
}

// space: the ticket assigned to me, else (mine) to no one
func (m *model) assign(r *board.Row) tea.Cmd {
	if r.Ticket.Assignee == "me" {
		return m.saveTicket(r, "Unassigning", "no one's now", map[string]any{"assignee": nil}, func(r *board.Row) {
			r.Ticket.Assignee, r.Ticket.Unassigned, r.Faded, r.Italic = "", true, false, true
		})
	}
	return m.saveTicket(r, "Assigning", "yours now", map[string]any{"assignee": "me"}, func(r *board.Row) {
		r.Ticket.Assignee, r.Ticket.Unassigned, r.Faded, r.Italic = "me", false, false, false
	})
}

// l: its labels, picked among its team's (see linear_labels): those
// checked added, those unchecked removed
func (m *model) labels(r *board.Row) tea.Cmd {
	team := r.Ticket.Team
	if team == "" {
		m.say("%s: in no team, no labels to pick", r.Ticket.ID)
		return nil
	}
	return m.work("Reading "+team+"'s labels", func() tea.Msg {
		out, err := m.sh("linear_labels", team)
		if err != nil {
			return doneMsg{note: "No labels: " + err.Error(), failed: true}
		}
		return labelsMsg{r, strings.Split(strings.TrimSpace(out), "\n")}
	})
}

type labelsMsg struct {
	row    *board.Row
	labels []string
}

// gotLabels: the picker, its ticket's labels checked (those its team's
// list lacks too: a workspace's archived since, say)
func (m *model) gotLabels(msg labelsMsg) tea.Cmd {
	m.working = ""
	r, had := msg.row, map[string]bool{}
	for _, l := range r.Ticket.Labels {
		had[l] = true
	}
	var items []pickItem
	listed := map[string]bool{}
	for _, l := range msg.labels {
		if l != "" && !listed[l] {
			listed[l] = true
			items = append(items, pickItem{label: l, value: l, checked: had[l]})
		}
	}
	for _, l := range r.Ticket.Labels {
		if !listed[l] {
			items = append(items, pickItem{label: l, value: l, checked: true})
		}
	}
	m.picker = newPicker(r.Ticket.ID+": its labels", items, true, func(chosen []pickItem) tea.Cmd {
		now := map[string]bool{}
		var keep, add, remove []string
		for _, it := range chosen {
			now[it.value] = true
			keep = append(keep, it.value)
			if !had[it.value] {
				add = append(add, it.value)
			}
		}
		for _, l := range r.Ticket.Labels {
			if !now[l] {
				remove = append(remove, l)
			}
		}
		if len(add) == 0 && len(remove) == 0 {
			return nil
		}
		fields := map[string]any{}
		if len(add) > 0 {
			fields["addLabels"] = add
		}
		if len(remove) > 0 {
			fields["removeLabels"] = remove
		}
		return m.saveTicket(r, "Labelling", labelNote(add, remove), fields, func(r *board.Row) { r.Ticket.Labels = keep })
	})
	return nil
}

func labelNote(add, remove []string) string {
	var parts []string
	if len(add) > 0 {
		parts = append(parts, "+"+strings.Join(add, " +"))
	}
	if len(remove) > 0 {
		parts = append(parts, "−"+strings.Join(remove, " −"))
	}
	return strings.Join(parts, " ")
}

// m: its project, picked among my projects (see board.Spaces), or none:
// its team's board then
func (m *model) moveTicket(r *board.Row) tea.Cmd {
	var items []pickItem
	for _, s := range m.status.Spaces {
		if !s.Team && s.Key != r.Space {
			items = append(items, pickItem{label: s.Name, value: s.ID, note: s.State})
		}
	}
	if r.Ticket.Project != "" {
		items = append(items, pickItem{label: "No project", note: "its team's board"})
	}
	if len(items) == 0 {
		m.say("No other project of mine to move it to")
		return nil
	}
	m.picker = newPicker(r.Ticket.ID+": move it to", items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		var project any // none: null
		if to.value != "" {
			project = to.value
		}
		return m.saveTicket(r, "Moving", "in "+to.label+" now", map[string]any{"project": project}, func(r *board.Row) {
			// Out of its parent's space, under nothing; to a board not
			// listed (its team not mine): in no space, out of sight
			r.Ticket.Project, r.Space, r.Child, r.Parent = "", "", false, nil
			if to.value != "" {
				r.Ticket.Project, r.Space = to.label, "project:"+to.value
				return
			}
			for _, s := range m.status.Spaces {
				if s.Team && s.Name == r.Ticket.Team {
					r.Space = s.Key
				}
			}
		})
	})
	return nil
}
