package main

import (
	"cmp"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// The projects' view's: my Linear projects and my teams' boards, their
// open tickets (see board.Spaces), and what to do with one: its status
// (s), its priority (p), take it or leave it (a), its labels (l), its
// project (P); in the stages' view too, on a ticket's row. Each saved through
// linear_save, on its row at once (see doneMsg's edit), the trackers
// asked again: linear-projects for it alone (--ticket), linear-issues
// whole (what's mine changes)

// saveTicket: fields saved on r's ticket (see linear_save), done its
// note, edit on its row at once
func (m *model) saveTicket(r *board.Row, done string, fields map[string]any, edit func(*board.Row)) tea.Cmd {
	data, _ := json.Marshal(fields)
	id := r.Ticket.ID
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh("linear_save", id, string(data)); err != nil {
			return doneMsg{note: id + ": not saved: " + err.Error(), failed: true}
		}
		return doneMsg{note: id + ": " + done, rerun: []string{"linear-projects --ticket " + id, "linear-issues"}, edit: edit}
	})
}

// a: whom the ticket's assigned to, picked among its team's members (see
// linear_members): me first (the cursor there; mine already: on No one),
// No one, the agents (linear.agents: picked, the ticket delegated to, its
// assignee kept, as Linear does), the others by name; its assignee now
// marked (picked: nothing changes)
func (m *model) assign(r *board.Row) tea.Cmd {
	return m.withList(r, "members", "members", m.openMembers)
}

// s: its status, picked among its team's (see linear_states), in Linear's
// order, each with its face; its own marked, the cursor on it (picked:
// nothing changes)
func (m *model) setStatus(r *board.Row) tea.Cmd {
	return m.withList(r, "states", "statuses", m.openStates)
}

func (m *model) openStates(r *board.Row, lines []string) {
	var items []pickItem
	types := map[string]string{} // a status's type, by its id
	sel := 0
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b string) int { // (in Linear's order, see StateRank: a list kept from before too)
		fa, fb := strings.Split(a, "\t"), strings.Split(b, "\t")
		if len(fa) < 3 || len(fb) < 3 {
			return 0
		}
		ra, rb := board.StateRank(fa[1], fa[2]), board.StateRank(fb[1], fb[2])
		return cmp.Or(cmp.Compare(ra[0], rb[0]), cmp.Compare(ra[1], rb[1]))
	})
	for _, l := range lines {
		f := strings.Split(l, "\t") // id, name, type
		if len(f) < 3 || f[0] == "" {
			continue
		}
		types[f[0]] = f[2]
		it := pickItem{label: f[1], value: f[0], glyph: faceGlyph(board.TicketFace(&board.Ticket{State: f[1], Type: f[2]}))}
		if f[1] == r.Ticket.State {
			it.note, sel = "now", len(items)
		}
		items = append(items, it)
	}
	m.picker = newPicker(r, bold.Render(r.Ticket.ID)+": status", items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		if to.note == "now" {
			return nil // (as it is)
		}
		typ := types[to.value]
		return m.saveTicket(r, to.label+" now", map[string]any{"state": to.value}, func(r *board.Row) {
			r.Ticket.State, r.Ticket.Type = to.label, typ
			r.CI = board.TicketFace(r.Ticket)
			if r.Group == board.Projects {
				r.Faded = r.Ticket.Assignee != "" && r.Ticket.Assignee != "me" || r.Ticket.Closed()
			}
		})
	})
	m.picker.sel = sel
}

// The priorities, in Linear's order: none first
var priorities = []struct {
	n    int
	name string
}{{0, "No priority"}, {1, "Urgent"}, {2, "High"}, {3, "Medium"}, {4, "Low"}}

// p: its priority, picked, each with its face; its own marked, the cursor
// on it (picked: nothing changes)
func (m *model) setPriority(r *board.Row) tea.Cmd {
	var items []pickItem
	sel := 0
	for _, p := range priorities {
		it := pickItem{label: p.name, value: strconv.Itoa(p.n), glyph: faceGlyph(board.PriorityFace(p.n))}
		if p.n == r.Ticket.Priority {
			it.note, sel = "now", len(items)
		}
		items = append(items, it)
	}
	m.picker = newPicker(r, bold.Render(r.Ticket.ID)+": priority", items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		if to.note == "now" {
			return nil // (as it is)
		}
		n, _ := strconv.Atoi(to.value)
		return m.saveTicket(r, lower(to.label)+" now", map[string]any{"priority": n}, func(r *board.Row) {
			r.Ticket.Priority, r.Review = n, board.PriorityFace(n)
		})
	})
	m.picker.sel = sel
	return nil
}

// faceGlyph: a face's glyph, in its style, over the two cells it's drawn
// across (the second, the space after it, styled too: else a faint glyph
// shows half faint), "": none
func faceGlyph(name string) string {
	f, ok := faces[name]
	if !ok {
		return ""
	}
	return f.style.Render(f.glyph + " ")
}

// noOne: the No one item's value (null, saved)
const noOne = "-"

// agentPick: an agent's item's value, before its id (see openMembers)
const agentPick = "agent:"

func (m *model) openMembers(r *board.Row, lines []string) {
	type member struct{ id, name string }
	var me *member
	var agents, others []member
	for _, l := range lines {
		f := strings.Split(l, "\t") // id, name, whose (yes: me, agent: an agent)
		if len(f) < 2 || f[0] == "" {
			continue
		}
		switch {
		case len(f) > 2 && f[2] == "yes":
			me = &member{f[0], f[1]}
		case len(f) > 2 && f[2] == "agent":
			agents = append(agents, member{f[0], f[1]})
		default:
			others = append(others, member{f[0], f[1]})
		}
	}
	sort.SliceStable(others, func(i, j int) bool { return lower(others[i].name) < lower(others[j].name) })
	now := r.Ticket.Assignee // me, a name, "" no one
	assigned := func(it pickItem) pickItem {
		if (it.value == "me" && now == "me") || (it.value == noOne && now == "") ||
			(it.value != "me" && it.value != noOne && now != "me" && it.label == now) {
			it.note = "assigned"
		}
		return it
	}
	person := dim.Render(gAssignee + " ")
	var items []pickItem
	if me != nil {
		items = append(items, assigned(pickItem{label: me.name, value: "me", glyph: person}))
	}
	items = append(items, assigned(pickItem{label: "No one", value: noOne, glyph: dim.Render(gUnassigned + " ")}))
	for _, a := range agents {
		items = append(items, pickItem{label: a.name, value: agentPick + a.id, glyph: dim.Render(gAppUser + " "), note: "agent"})
	}
	for _, o := range others {
		items = append(items, assigned(pickItem{label: o.name, value: o.id, glyph: person}))
	}
	m.picker = newPicker(r, bold.Render(r.Ticket.ID)+": assign to", items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		if to.note == "assigned" {
			return nil // (as it is)
		}
		if id, ok := strings.CutPrefix(to.value, agentPick); ok { // (whose it is: as it was)
			return m.saveTicket(r, "delegated to "+to.label, map[string]any{"delegate": id}, func(r *board.Row) { r.Ticket.Delegate = to.label })
		}
		var assignee any = to.value // an id, "me"; No one: null
		name, done := to.label, to.label+"'s now"
		switch to.value {
		case noOne:
			assignee, name, done = nil, "", "no one's now"
		case "me":
			name, done = "me", "yours now"
		}
		return m.saveTicket(r, done, map[string]any{"assignee": assignee}, func(r *board.Row) {
			r.Ticket.Assignee, r.Ticket.Unassigned, r.Italic = name, name == "", name == ""
			if r.Group == board.Projects || (name != "me" && name != "") {
				r.Faded = name != "me" && name != "" || r.Ticket.Closed() // someone else's, or closed: faded
			}
		})
	})
	if now == "me" && len(items) > 1 { // mine: No one, to let it go
		m.picker.sel = 1
	}
}

// listsFresh: how long a team's list (its labels, its members) holds (kept:
// see listsDir); older, it's used still, asked again behind its picker
const listsFresh = 24 * time.Hour

// listFns: each list's shell function (see lib/linear.sh), a team its
// argument; its lines, as the function prints them
var listFns = map[string]string{"labels": "linear_labels", "members": "linear_members", "states": "linear_states",
	"assignees": "sentry_assignees", reviewersList: "github_people"}

// sentryList: the team Sentry's list (its assignees, the organization's
// all: see lib/sentry.sh) goes by, as Linear's go by theirs
const sentryList = "sentry"

// linearLists: the lists a Linear team has (Sentry's: its own, see
// sentryList)
var linearLists = []string{"labels", "members", "states"}

type teamList struct {
	lines []string
	at    time.Time
}

// listsDir: where each team's lists are kept: <kind>/<team>, a line an
// entry
func listsDir() string {
	return filepath.Join(source.StateHome(), "linear")
}

// cachedList: a team's list of a kind, as last read (this run, else kept),
// and whether it still holds
func (m *model) cachedList(kind, team string) ([]string, bool) {
	c, ok := m.lists[kind+"/"+team]
	if !ok && m.listsDir != "" {
		file := filepath.Join(m.listsDir, kind, url.PathEscape(team))
		if data, err := os.ReadFile(file); err == nil {
			var at time.Time // (gone since: as old as can be, refetched)
			if info, err := os.Stat(file); err == nil {
				at = info.ModTime()
			}
			c, ok = teamList{strings.Split(strings.TrimSpace(string(data)), "\n"), at}, true
			m.keepList(kind, team, c, false)
		}
	}
	return c.lines, ok && time.Since(c.at) < listsFresh
}

// keepList: a team's list, for this run, and (write) on disk
func (m *model) keepList(kind, team string, c teamList, write bool) {
	if m.lists == nil {
		m.lists = map[string]teamList{}
	}
	m.lists[kind+"/"+team] = c
	dir := filepath.Join(m.listsDir, kind)
	if write && m.listsDir != "" && os.MkdirAll(dir, 0o755) == nil {
		file := filepath.Join(dir, url.PathEscape(team))
		if os.WriteFile(file+".tmp", []byte(strings.Join(c.lines, "\n")+"\n"), 0o644) == nil {
			_ = os.Rename(file+".tmp", file)
		}
	}
}

// readList: a team's list, from Linear
func (m *model) readList(kind, team string) ([]string, error) {
	out, err := m.sh(listFns[kind], team)
	return strings.Split(strings.TrimSpace(out), "\n"), err
}

// withList: open (r, its team's list of kind) at once, that list read
// before (asked again behind it, older than listsFresh); else read first
// (what: what it is, told reading it)
func (m *model) withList(r *board.Row, kind, what string, open func(*board.Row, []string)) tea.Cmd {
	team := sentryList
	if r.Ticket != nil {
		team = r.Ticket.Team
	}
	if team == "" {
		m.say("%s: in no team, no %s to pick", r.Ticket.ID, what)
		return nil
	}
	if lines, fresh := m.cachedList(kind, team); lines != nil {
		open(r, lines)
		if fresh {
			return nil
		}
		m.refillOn(kind, team, func(lines []string) { open(r, lines) })
		return m.readBehind(kind, team)
	}
	return m.workOn(r, func() tea.Msg {
		lines, err := m.readList(kind, team)
		if err != nil {
			return doneMsg{note: "No " + what + ": " + err.Error(), failed: true}
		}
		return listMsg{row: r, kind: kind, team: team, lines: lines, open: open}
	})
}

// l: its labels, picked among its team's (see linear_labels): those
// checked added, those unchecked removed
func (m *model) labels(r *board.Row) tea.Cmd {
	return m.withList(r, "labels", "labels", m.openLabels)
}

// warmLists: at start, the lists of each team listed (its board, its
// tickets'), Sentry's (issues listed), read behind, those kept not holding (none kept: none read, as
// with --demo); all of them (all: r, a team's members changing, say)
func (m *model) warmLists(all bool) tea.Cmd {
	if m.listsDir == "" {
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
	type list struct{ kind, team string }
	var lists []list
	for team := range teams {
		for _, kind := range linearLists {
			lists = append(lists, list{kind, team})
		}
	}
	for _, r := range m.rows {
		if r.Issue != nil { // Sentry's too, issues listed
			lists = append(lists, list{"assignees", sentryList})
			break
		}
	}
	orgs := map[string]bool{} // GitHub's teams and people, by the organizations of the pull requests listed (see requestReviews)
	for _, r := range m.rows {
		if prRow(r) && prOrg(r) != "" && !orgs[prOrg(r)] {
			orgs[prOrg(r)] = true
			lists = append(lists, list{reviewersList, prOrg(r)})
		}
	}
	var cmds []tea.Cmd
	for _, l := range lists {
		if _, fresh := m.cachedList(l.kind, l.team); all || !fresh {
			cmds = append(cmds, m.readBehind(l.kind, l.team))
		}
	}
	return tea.Batch(cmds...)
}

// readBehind: a team's list read, kept, no picker waiting on it; nil while
// being read already (by warmLists, say: some take 20 seconds)
func (m *model) readBehind(kind, team string) tea.Cmd {
	if m.listsReading[kind+"/"+team] {
		return nil
	}
	if m.listsReading == nil {
		m.listsReading = map[string]bool{}
	}
	m.listsReading[kind+"/"+team] = true
	return func() tea.Msg {
		lines, err := m.readList(kind, team)
		return listMsg{kind: kind, team: team, lines: lines, failed: err != nil} // (failing: the one kept does)
	}
}

// listMsg: a team's list read, kept; row: the picker to open on it (open;
// none: read behind one open)
type listMsg struct {
	row        *board.Row
	kind, team string
	lines      []string
	open       func(*board.Row, []string)
	failed     bool // read behind (see readBehind), and failed: nothing kept
}

func (m *model) gotList(msg listMsg) tea.Cmd {
	if msg.row == nil {
		delete(m.listsReading, msg.kind+"/"+msg.team)
	}
	if msg.failed {
		return nil
	}
	m.keepList(msg.kind, msg.team, teamList{msg.lines, time.Now()}, true)
	if msg.row == nil { // (read behind: the picker open on it, if any, on it now)
		m.refill(msg.kind+"/"+msg.team, msg.lines)
	}
	if msg.row != nil {
		m.release(syncKey(msg.row)) // read (see withList), kept: its key opens it at once
		if !m.dialogOpen(msg.row.Label() + "'s " + msg.kind) {
			msg.open(msg.row, msg.lines)
		}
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
	m.picker = newPicker(r, bold.Render(r.Ticket.ID)+": labels", items, true, func(chosen []pickItem) tea.Cmd {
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
		return m.saveTicket(r, labelNote(add, remove), fields, func(r *board.Row) { r.Ticket.Labels = keep })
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
	title := bold.Render(r.Ticket.ID) + ": move to"
	if r.Ticket.Project != "" {
		title = bold.Render(r.Ticket.ID) + ": move from " + bold.Render(r.Ticket.Project) + " to"
	}
	m.picker = newPicker(r, title, items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		var project any // none: null
		if to.value != "" {
			project = to.value
		}
		return m.saveTicket(r, "in "+to.label+" now", map[string]any{"project": project}, func(r *board.Row) {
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
