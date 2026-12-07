package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The projects' view's: my Linear projects and my teams' boards, their
// open tickets (see board.Spaces), and what to do with one: take it or
// leave it (space), its labels (l), its project (P); in the stages' view
// too, on a ticket's row. Each saved through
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
			r.Ticket.Assignee, r.Ticket.Unassigned, r.Italic = "", true, true
			r.Faded = r.Faded && r.Group != board.Projects // (someone else's, faded there)
		})
	}
	return m.saveTicket(r, "Assigning", "yours now", map[string]any{"assignee": "me"}, func(r *board.Row) {
		r.Ticket.Assignee, r.Ticket.Unassigned, r.Italic = "me", false, false
		r.Faded = r.Faded && r.Group != board.Projects
	})
}

// labelsFresh: how long a team's labels hold (kept: see labelsDir); older,
// they're used still, asked again behind the picker
const labelsFresh = 24 * time.Hour

type teamLabels struct {
	names []string
	at    time.Time
}

// labelsDir: where each team's labels are kept, one a line, a file a team
func labelsDir() string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, _ := os.UserHomeDir()
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "linear", "labels")
}

// cachedLabels: a team's labels, as last read (this run, else kept), and
// whether they still hold
func (m *model) cachedLabels(team string) ([]string, bool) {
	c, ok := m.labelsOf[team]
	if !ok && m.labelsDir != "" {
		file := filepath.Join(m.labelsDir, url.PathEscape(team))
		if data, err := os.ReadFile(file); err == nil {
			info, _ := os.Stat(file)
			c, ok = teamLabels{strings.Split(strings.TrimSpace(string(data)), "\n"), info.ModTime()}, true
			m.keepLabels(team, c, false)
		}
	}
	return c.names, ok && time.Since(c.at) < labelsFresh
}

// keepLabels: a team's labels, for this run, and (write) on disk
func (m *model) keepLabels(team string, c teamLabels, write bool) {
	if m.labelsOf == nil {
		m.labelsOf = map[string]teamLabels{}
	}
	m.labelsOf[team] = c
	if write && m.labelsDir != "" && os.MkdirAll(m.labelsDir, 0o755) == nil {
		file := filepath.Join(m.labelsDir, url.PathEscape(team))
		if os.WriteFile(file+".tmp", []byte(strings.Join(c.names, "\n")+"\n"), 0o644) == nil {
			_ = os.Rename(file+".tmp", file)
		}
	}
}

// l: its labels, picked among its team's (see linear_labels): those
// checked added, those unchecked removed. Its team's read before: the
// picker at once (asked again behind it, older than labelsFresh); else
// read first
func (m *model) labels(r *board.Row) tea.Cmd {
	team := r.Ticket.Team
	if team == "" {
		m.say("%s: in no team, no labels to pick", r.Ticket.ID)
		return nil
	}
	read := func() ([]string, error) {
		out, err := m.sh("linear_labels", team)
		return strings.Split(strings.TrimSpace(out), "\n"), err
	}
	if names, fresh := m.cachedLabels(team); names != nil {
		m.openLabels(r, names)
		if fresh {
			return nil
		}
		return func() tea.Msg { // (failing: the ones kept do)
			names, err := read()
			if err != nil {
				return nil
			}
			return labelsMsg{team: team, labels: names}
		}
	}
	return m.work("Reading "+team+"'s labels", func() tea.Msg {
		names, err := read()
		if err != nil {
			return doneMsg{note: "No labels: " + err.Error(), failed: true}
		}
		return labelsMsg{row: r, team: team, labels: names}
	})
}

// warmLabels: at start, the labels of each team listed (its board, its
// tickets') read behind, those kept not holding (none kept: none read, as
// with --demo)
func (m *model) warmLabels() tea.Cmd {
	if m.labelsDir == "" {
		return nil
	}
	teams := map[string]bool{}
	for _, s := range m.status.Spaces {
		if s.Team {
			teams[s.Name] = true
		}
	}
	for _, r := range m.rows {
		if r.Ticket != nil && r.Ticket.Team != "" {
			teams[r.Ticket.Team] = true
		}
	}
	var cmds []tea.Cmd
	for team := range teams {
		if _, fresh := m.cachedLabels(team); !fresh {
			cmds = append(cmds, func() tea.Msg {
				out, err := m.sh("linear_labels", team)
				if err != nil {
					return nil
				}
				return labelsMsg{team: team, labels: strings.Split(strings.TrimSpace(out), "\n")}
			})
		}
	}
	return tea.Batch(cmds...)
}

// labelsMsg: a team's labels read, kept; row: its picker to open (none:
// read behind one open)
type labelsMsg struct {
	row    *board.Row
	team   string
	labels []string
}

func (m *model) gotLabels(msg labelsMsg) tea.Cmd {
	m.keepLabels(msg.team, teamLabels{msg.labels, time.Now()}, true)
	if msg.row != nil {
		m.working = ""
		m.openLabels(msg.row, msg.labels)
	}
	return nil
}

// openLabels: the picker, its ticket's labels checked (those its team's
// list lacks too: a workspace's archived since, say). Those on its team's
// tickets listed (see used) first, the most used first; the others (some
// hundreds, the workspace's) found typing
func (m *model) openLabels(r *board.Row, labels []string) {
	had := map[string]bool{}
	for _, l := range r.Ticket.Labels {
		had[l] = true
	}
	var items []pickItem
	listed, used := map[string]bool{}, m.used(r.Ticket.Team)
	for _, l := range labels {
		if l != "" && !listed[l] {
			listed[l] = true
			items = append(items, pickItem{label: l, value: l, checked: had[l], rare: used[l] == 0})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return used[items[i].label] > used[items[j].label] })
	for _, l := range r.Ticket.Labels {
		if !listed[l] {
			items = append(items, pickItem{label: l, value: l, checked: true})
		}
	}
	m.picker = newPicker(bold.Render(r.Ticket.ID)+": its labels", items, true, func(chosen []pickItem) tea.Cmd {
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
}

// used: how many of a team's tickets listed (any view's, each once) have
// each label
func (m *model) used(team string) map[string]int {
	n, seen := map[string]int{}, map[string]bool{}
	for _, r := range m.rows {
		if t := r.Ticket; t != nil && t.Team == team && !seen[t.ID] {
			seen[t.ID] = true
			for _, l := range t.Labels {
				n[l]++
			}
		}
	}
	return n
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

// P: its project, picked among my projects (see board.Spaces), or none:
// its team's board then
func (m *model) moveTicket(r *board.Row) tea.Cmd {
	var items []pickItem
	for _, s := range m.status.Spaces {
		if !s.Team && s.Name != r.Ticket.Project { // (its own: in the title)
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
	title := bold.Render(r.Ticket.ID) + ": move it to"
	if r.Ticket.Project != "" {
		title = bold.Render(r.Ticket.ID) + ": move it from " + bold.Render(r.Ticket.Project) + " to"
	}
	m.picker = newPicker(title, items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		var project any // none: null
		if to.value != "" {
			project = to.value
		}
		return m.saveTicket(r, "Moving", "in "+to.label+" now", map[string]any{"project": project}, func(r *board.Row) {
			r.Ticket.Project = ""
			if to.value != "" {
				r.Ticket.Project = to.label
			}
			if r.Group != board.Projects { // (in the stages' view: where it was, under its work)
				return
			}
			// Out of its parent's space, under nothing; to a board not
			// listed (its team not mine): in no space, out of sight
			r.Space, r.Child, r.Parent = "", false, nil
			if to.value != "" {
				r.Space = "project:" + to.value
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
