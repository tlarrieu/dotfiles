package main

import (
	"cmp"
	"deck/board"
	"deck/files"
	"deck/glyphs"
	"deck/source"
	"deck/theme"
	"deck/ui"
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
)

// The projects' view's edits, keys s p a l P D, on a ticket, each saved
// through linear_save, but P on a project (linear_save_project). The trackers asked again: linear-projects for one ticket
// (--ticket), linear-issues whole (what's mine changes)

func (m *model) saveLinear(r *board.Row, fields map[string]any, edit func(*board.Row)) tea.Cmd {
	return m.saveLinearOr(r, fields, edit, nil)
}

func (m *model) saveLinearOr(r *board.Row, fields map[string]any, edit func(*board.Row), back func() tea.Cmd) tea.Cmd {
	if m.writing(r) { // not created yet: no more than written down
		m.newticket.set(fields, edit)
		return nil
	}
	data, _ := json.Marshal(fields)
	if r.Head != nil {
		return m.changeOr(r, ui.Cut(r.Head.Name, 40), "not saved", commentTrackers(r), edit, back, "linear_save_project", r.Head.ID, string(data))
	}
	id := r.Ticket.ID
	return m.changeOr(r, id, "not saved", commentTrackers(r), edit, back, "linear_save", id, string(data))
}

// claimTicket: r's ticket, taken, in my list at once, built as linear-issues
// will tell it, but one listed there already (the projects' aside). back:
// out of it again, its save failed; nil: nothing claimed
func (m *model) claimTicket(r *board.Row) (back func() tea.Cmd) {
	if m.claim == nil || m.rebuild == nil || r.Ticket == nil || m.writing(r) || m.listedMine(r.Ticket.ID) != nil {
		return nil
	}
	rec := board.TicketRecord(r)
	m.claim(rec, true)
	return func() tea.Cmd {
		m.claim(rec, false)
		return m.rebuild
	}
}

// releaseTicket: r's ticket, let go, out of my list at once, but what else
// lists it there (a mention, my duty). back: in it again, its save failed;
// nil: nothing released, it wasn't listed as mine
func (m *model) releaseTicket(r *board.Row) (back func() tea.Cmd) {
	if m.letGoOf == nil || m.rebuild == nil || r.Ticket == nil {
		return nil
	}
	if l := m.listedMine(r.Ticket.ID); l == nil || l.Ticket.Assignee != "me" {
		return nil
	}
	id := r.Ticket.ID
	m.letGoOf(id, true)
	return func() tea.Cmd {
		m.letGoOf(id, false)
		return m.rebuild
	}
}

// zt: the tickets deleted shown, in the projects' view: to it, from another
func (m *model) toggleTrash() {
	m.showTrash = !m.showTrash || m.mode != projectsMode
	if m.mode != projectsMode {
		m.view(projectsMode)
	} else {
		m.refilter()
	}
	if m.showTrash && !slices.ContainsFunc(m.rows, func(r *board.Row) bool { return r.Ticket != nil && r.Ticket.Trashed() }) {
		m.say("Nothing in Linear's trash")
	}
}

// pickRestore: s on a ticket deleted: back to the state it had (states: id,
// name, type a line)
func (m *model) pickRestore(r *board.Row, states []string) {
	typ := "unstarted" // (not among them: till its trackers tell)
	for _, l := range states {
		if f := strings.Split(l, "\t"); len(f) > 2 && f[1] == r.Ticket.State {
			typ = f[2]
		}
	}
	items := []ui.PickItem{{Label: "Deleted", Glyph: faceGlyph("TICKET_TRASHED"), Note: "now"},
		{Label: "Restore", Glyph: faceGlyph(board.TicketFace(&board.Ticket{State: r.Ticket.State, Type: typ}))}}
	m.picker = newPicker(r, headed("status on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		if chosen[0].Note == "now" {
			return nil
		}
		return m.change(r, r.Ticket.ID, "not restored", commentTrackers(r), func(r *board.Row) { retype(r, typ) }, "linear_restore", r.Ticket.ID)
	}).FixedChoices()
	m.picker.Sel = 1
}

func retype(r *board.Row, typ string) {
	r.Ticket.Type = typ
	r.CI = board.TicketFace(r.Ticket)
	r.Faded = r.Ticket.Assignee != "" && r.Ticket.Assignee != "me" || r.Ticket.Closed()
}

// deleteTicket: s, Delete: once confirmed
func (m *model) deleteTicket(r *board.Row) tea.Cmd {
	lines := []string{"Linear keeps it 30 days: zt in the projects' view shows it, s restores it."}
	if r.Session != "" {
		lines = append(lines, "Its agent isn't closed (x closes it).")
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("delete ", rowRef(r)), lines: lines, yes: "Delete it", onYes: func() tea.Cmd {
		return m.change(r, r.Ticket.ID, "not deleted", commentTrackers(r), func(r *board.Row) {
			retype(r, "trashed")
			r.NeedsMe = false
		}, "linear_delete", r.Ticket.ID)
	}}
	return nil
}

// listedMine: id's row in my list (the projects' aside); nil: none
func (m *model) listedMine(id string) *board.Row {
	key := board.TicketKey(id)
	if i := slices.IndexFunc(m.rows, func(x *board.Row) bool { return x.Key == key }); i >= 0 {
		return m.rows[i]
	}
	return nil
}

// a: whom the ticket's assigned to, picked among its team's members. Me
// first, No one, the agents (delegated to, its assignee kept, as Linear
// does), the others by name
func (m *model) assign(r *board.Row) tea.Cmd {
	return m.withList(r, "members", "members", m.openMembers)
}

// s: its status, picked among its team's, in Linear's order; or it deleted
func (m *model) setStatus(r *board.Row) tea.Cmd {
	return m.withList(r, "states", "statuses", m.openStates)
}

func (m *model) openStates(r *board.Row, lines []string) {
	if r.Ticket.Trashed() {
		m.pickRestore(r, lines)
		return
	}
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b string) int { // in Linear's order, a list kept from before too
		fa, fb := strings.Split(a, "\t"), strings.Split(b, "\t")
		if len(fa) < 3 || len(fb) < 3 {
			return 0
		}
		ra, rb := board.StateRank(fa[1], fa[2]), board.StateRank(fb[1], fb[2])
		return cmp.Or(cmp.Compare(ra[0], rb[0]), cmp.Compare(ra[1], rb[1]))
	})
	face := func(state, typ string) string { return board.TicketFace(&board.Ticket{State: state, Type: typ}) }
	m.pickStatus(r, lines, r.Ticket.State, "state", face, func(r *board.Row, state, typ string) {
		r.Ticket.State, r.Ticket.Type = state, typ
		r.CI = board.TicketFace(r.Ticket)
		if r.Group == board.Projects {
			r.Faded = r.Ticket.Assignee != "" && r.Ticket.Assignee != "me" || r.Ticket.Closed()
		}
	})
}

// pickStatus: r's status, now, picked among lines (id, name, type), saved as
// Linear's field. A ticket's: or it deleted, last
func (m *model) pickStatus(r *board.Row, lines []string, now, field string, face func(state, typ string) string, edit func(r *board.Row, state, typ string)) {
	var items []ui.PickItem
	types, sel := map[string]string{}, 0
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 3 || f[0] == "" {
			continue
		}
		types[f[0]] = f[2]
		it := ui.PickItem{Label: f[1], Value: f[0], Glyph: faceGlyph(face(f[1], f[2]))}
		if f[1] == now {
			it.Note, sel = "now", len(items)
		}
		items = append(items, it)
	}
	const gone = "delete" // (a state's: its id)
	if r.Ticket != nil && !m.writing(r) {
		items = append(items, ui.PickItem{Label: "Delete", Value: gone, Risky: true, Glyph: theme.Red.Render(glyphs.Delete + " ")})
	}
	m.picker = newPicker(r, headed("status on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		switch {
		case to.Note == "now":
			return nil
		case to.Value == gone:
			return m.deleteTicket(r)
		}
		return m.saveLinear(r, map[string]any{field: to.Value}, func(r *board.Row) { edit(r, to.Label, types[to.Value]) })
	}).FixedChoices()
	m.picker.Sel = sel
}

// The priorities, in Linear's order: none first
var priorities = []struct {
	n    int
	name string
}{{0, "No priority"}, {1, "Urgent"}, {2, "High"}, {3, "Medium"}, {4, "Low"}}

// p: its priority, picked
func (m *model) setPriority(r *board.Row) tea.Cmd {
	var items []ui.PickItem
	sel, now := 0, 0
	if r.Head != nil {
		now = r.Head.Priority
	} else {
		now = r.Ticket.Priority
	}
	for _, p := range priorities {
		it := ui.PickItem{Label: p.name, Value: strconv.Itoa(p.n), Glyph: faceGlyph(board.PriorityFace(p.n))}
		if p.n == now {
			it.Note, sel = "now", len(items)
		}
		items = append(items, it)
	}
	m.picker = newPicker(r, headed("priority on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		if to.Note == "now" {
			return nil
		}
		n, _ := strconv.Atoi(to.Value)
		return m.saveLinear(r, map[string]any{"priority": n}, func(r *board.Row) {
			if r.Head != nil {
				r.Head.Priority = n
				return
			}
			r.Ticket.Priority, r.Review = n, board.PriorityFace(n)
		})
	}).FixedChoices()
	m.picker.Sel = sel
	return nil
}

// D: its due date, picked in a calendar
func (m *model) setDue(r *board.Row) tea.Cmd {
	now := r.Ticket.Due
	save := func(day time.Time) tea.Cmd {
		var due any // none: null
		if !day.IsZero() {
			due = day.Format("2006-01-02")
		}
		return m.saveLinear(r, map[string]any{"dueDate": due}, func(r *board.Row) { r.Ticket.Due = day })
	}
	from := now
	if now.IsZero() {
		from = m.now
	}
	m.picker = ui.NewCalendar(headed("due date of ", rowRef(r)), m.now, from, func(day time.Time) tea.Cmd {
		if !now.IsZero() && ui.DaysTo(now, day) == 0 {
			return nil
		}
		return save(day)
	})
	if r.Ticket.ID != unwritten {
		m.picker.About = rowKey(r)
	}
	if !now.IsZero() {
		m.picker.Cal.None = func() tea.Cmd { return save(time.Time{}) }
	}
	return nil
}

// faceGlyph: a face's glyph in its style, over two cells (the space after it
// styled too: else a faint glyph shows half faint); "": none
func faceGlyph(name string) string {
	f, ok := faces[name]
	if !ok {
		return ""
	}
	return f.style.Render(f.glyph + " ")
}

// noOne: the No one item's value (null, saved)
const noOne = "-"

// agentPick: an agent's item's value, before its id
const agentPick = "agent:"

// memberItems: a team's members to pick one of: me, no one, the agents
// (delegated to; a project's lead: none), the others by name. now: whose it
// is: me, a name, "" no one's
func memberItems(lines []string, now string, delegates bool) []ui.PickItem {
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
		case len(f) > 2 && f[2] == "agent" && !delegates:
		case len(f) > 2 && f[2] == "agent":
			agents = append(agents, member{f[0], f[1]})
		default:
			others = append(others, member{f[0], f[1]})
		}
	}
	sort.SliceStable(others, func(i, j int) bool { return lower(others[i].name) < lower(others[j].name) })
	assigned := func(it ui.PickItem) ui.PickItem { // mine by my name: a peek's own ticket
		if (it.Value == "me" && (now == "me" || it.Label == now)) || (it.Value == noOne && now == "") ||
			(it.Value != "me" && it.Value != noOne && now != "me" && it.Label == now) {
			it.Note = "assigned"
		}
		return it
	}
	person := theme.Dim.Render(glyphs.Assignee + " ")
	var items []ui.PickItem
	if me != nil {
		items = append(items, assigned(ui.PickItem{Label: me.name, Value: "me", Glyph: person}))
	}
	items = append(items, assigned(ui.PickItem{Label: "No one", Value: noOne, Glyph: theme.Dim.Render(glyphs.Unassigned + " ")}))
	for _, a := range agents {
		items = append(items, ui.PickItem{Label: a.name, Value: agentPick + a.id, Glyph: theme.Dim.Render(gAppUser + " "), Note: "agent"})
	}
	for _, o := range others {
		items = append(items, assigned(ui.PickItem{Label: o.name, Value: o.id, Glyph: person}))
	}
	return items
}

func (m *model) openMembers(r *board.Row, lines []string) {
	now := r.Ticket.Assignee
	items := memberItems(lines, now, true)
	m.picker = newPicker(r, headed("assignee on ", r.Ticket.ID), items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		if to.Note == "assigned" {
			return nil // as it is
		}
		if id, ok := strings.CutPrefix(to.Value, agentPick); ok {
			return m.saveLinear(r, map[string]any{"delegate": id}, func(r *board.Row) { r.Ticket.Delegate = to.Label })
		}
		var assignee any = to.Value // an id, "me"; No one: null
		name := to.Label
		switch to.Value {
		case noOne:
			assignee, name = nil, ""
		case "me":
			name = "me"
		}
		var back func() tea.Cmd // in my list or out of it at once, not once linear-issues tells it
		if name == "me" {
			back = m.claimTicket(r)
		} else {
			back = m.releaseTicket(r)
		}
		var listed tea.Cmd
		if back != nil {
			listed = m.rebuild
		}
		save := m.saveLinearOr(r, map[string]any{"assignee": assignee}, func(r *board.Row) {
			r.Ticket.Assignee, r.Ticket.Unassigned = name, name == ""
			if r.Group == board.Projects || (name != "me" && name != "") {
				r.Faded = name != "me" && name != "" || r.Ticket.Closed()
			}
		}, back)
		return tea.Batch(save, listed)
	})
	if now == "me" && len(items) > 1 { // mine: No one, to let it go
		m.picker.Sel = 1
	}
}

// listsFresh: how long a team's list holds; older, it's used still, asked
// again behind its picker
const listsFresh = 24 * time.Hour

// listFns: each list's helper, taking a team; its lines, as the function
// prints them
var listFns = map[string]string{"labels": "linear_labels", "members": "linear_members", "states": "linear_states",
	projectStates: "linear_project_states", "project_labels": "linear_project_labels",
	"assignees": "sentry_assignees", reviewersList: "github_people"}

// sentryList: Sentry's list, keyed by team as Linear's are: its assignees,
// the organization's all
const sentryList = "sentry"

// projectStates: the projects' statuses, the workspace's: kept under one
// name, whichever the team
const projectStates = "project_states"

const workspaceList = "workspace"

// linearLists: the lists a Linear team has; Sentry's is its own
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

// cachedList: a team's list as last read (this run, else kept), and whether
// it still holds
func (m *model) cachedList(kind, team string) ([]string, bool) {
	c, ok := m.lists[kind+"/"+team]
	if !ok && m.listsDir != "" {
		file := filepath.Join(m.listsDir, kind, url.PathEscape(team))
		if data, err := os.ReadFile(file); err == nil {
			var at time.Time // gone since: as old as can be, refetched
			if info, err := os.Stat(file); err == nil {
				at = info.ModTime()
			}
			c, ok = teamList{strings.Split(strings.TrimSpace(string(data)), "\n"), at}, true
			m.keepList(kind, team, c, false)
		}
	}
	return c.lines, ok && time.Since(c.at) < listsFresh
}

func (m *model) keepList(kind, team string, c teamList, write bool) {
	if m.lists == nil {
		m.lists = map[string]teamList{}
	}
	m.lists[kind+"/"+team] = c
	dir := filepath.Join(m.listsDir, kind)
	if write && m.listsDir != "" && os.MkdirAll(dir, 0o755) == nil {
		_ = files.Write(filepath.Join(dir, url.PathEscape(team)), []byte(strings.Join(c.lines, "\n")+"\n"), 0o644)
	}
}

func (m *model) readList(kind, team string) ([]string, error) {
	out, err := m.sh(listFns[kind], team)
	return strings.Split(strings.TrimSpace(out), "\n"), err
}

// withList: opens at once on the list read before (asked again behind it, if
// older than listsFresh); else read first
func (m *model) withList(r *board.Row, kind, what string, open func(*board.Row, []string)) tea.Cmd {
	team := sentryList
	if onLinear(r) {
		team = linearTeam(r)
	}
	if kind == projectStates {
		team = workspaceList
	}
	if team == "" {
		m.say("%s: in no team, no %s to pick", rowRef(r), what)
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

// l: its labels, picked among its team's; checked added, unchecked removed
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
	theirs := map[string]bool{} // the projects' own: the first team's of each I follow
	for _, r := range m.rows {
		if s := r.Head; s != nil && !s.Team && (!s.Others || s.Pinned || s.Duty) && linearTeam(r) != "" {
			theirs[linearTeam(r)] = true
		}
	}
	for team := range theirs {
		if lists = append(lists, list{"project_labels", team}); !teams[team] {
			lists = append(lists, list{"members", team})
		}
	}
	if len(theirs) > 0 {
		lists = append(lists, list{projectStates, workspaceList})
	}
	if slices.ContainsFunc(m.rows, func(r *board.Row) bool { return r.Issue != nil }) {
		lists = append(lists, list{"assignees", sentryList})
	}
	orgs := map[string]bool{} // GitHub's teams and people, by the organizations of the pull requests listed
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
		return listMsg{kind: kind, team: team, lines: lines, failed: err != nil} // failing: the one kept does
	}
}

// listMsg: a team's list read, kept; row: the picker to open on it; none:
// read behind
type listMsg struct {
	row        *board.Row
	kind, team string
	lines      []string
	open       func(*board.Row, []string)
	failed     bool // read behind, and failed: nothing kept
}

func (m *model) gotList(msg listMsg) {
	if msg.row == nil {
		delete(m.listsReading, msg.kind+"/"+msg.team)
	}
	if msg.failed {
		return
	}
	m.keepList(msg.kind, msg.team, teamList{msg.lines, time.Now()}, true)
	if msg.row == nil { // read behind: the picker open on it, if any, on it now
		m.refill(msg.kind+"/"+msg.team, msg.lines)
	}
	if msg.row != nil {
		m.release(syncKey(msg.row))                                    // read, kept: its key opens it at once
		if r := msg.row; r.Ticket != nil && r.Ticket.ID == unwritten { // for the ticket being written, unless it's closed since
			if m.writing(r) && m.picker == nil && m.confirm == nil {
				msg.open(r, msg.lines)
			}
		} else if !m.dialogOpen(msg.row.Label() + "'s " + msg.kind) {
			msg.open(msg.row, msg.lines)
		}
	}
}

// openLabels: the picker, its ticket's labels checked (also those its team's
// list lacks: a workspace's archived since, say). Those on its team's
// tickets first, the most used first; the others found typing
func (m *model) openLabels(r *board.Row, labels []string) {
	had := map[string]bool{}
	for _, l := range r.Ticket.Labels {
		had[l] = true
	}
	var items []ui.PickItem
	listed, used := map[string]bool{}, m.used(r.Ticket.Team)
	for _, l := range labels {
		if l != "" && !listed[l] {
			listed[l] = true
			items = append(items, ui.PickItem{Label: l, Value: l, Checked: had[l], Rare: used[l] == 0})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return used[items[i].Label] > used[items[j].Label] })
	for _, l := range r.Ticket.Labels {
		if !listed[l] {
			items = append(items, ui.PickItem{Label: l, Value: l, Checked: true})
		}
	}
	m.picker = newPicker(r, headed("labels on ", r.Ticket.ID), items, true, func(chosen []ui.PickItem) tea.Cmd {
		now := map[string]bool{}
		var keep, add, remove []string
		for _, it := range chosen {
			now[it.Value] = true
			keep = append(keep, it.Value)
			if !had[it.Value] {
				add = append(add, it.Value)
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
		return m.saveLinear(r, fields, func(r *board.Row) { r.Ticket.Labels = keep })
	})
}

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

// P: its project, picked among those listed, or none: its team's board then
func (m *model) moveTicket(r *board.Row) tea.Cmd {
	var items []ui.PickItem
	for _, s := range m.status.Spaces {
		if !s.Team && s.Name != r.Ticket.Project && (!m.writing(r) || inTeam(s, r.Ticket.Team)) { // its own: in the title
			items = append(items, ui.PickItem{Label: s.Name, Value: s.ID, Note: s.State})
		}
	}
	if r.Ticket.Project != "" {
		items = append(items, ui.PickItem{Label: "No project", Note: "its team's board"})
	}
	if len(items) == 0 {
		m.say("No other project listed to move it to")
		return nil
	}
	title := headed("project for ", r.Ticket.ID)
	if r.Ticket.Project != "" {
		title += theme.Dim.Render(" · from " + r.Ticket.Project)
	}
	m.picker = newPicker(r, title, items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		var project any // none: null
		if to.Value != "" {
			project = to.Value
		}
		return m.saveLinear(r, map[string]any{"project": project}, func(r *board.Row) {
			r.Ticket.Project = ""
			if to.Value != "" {
				r.Ticket.Project = to.Label
			}
			if r.Group != board.Projects { // in the stages' view: where it was, under its work
				return
			}
			// Out of its parent's space, under nothing; to a board not
			// listed (its team not mine): in no space, out of sight
			r.Space, r.Child, r.Parent = "", false, nil
			if to.Value != "" {
				r.Space = "project:" + to.Value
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
