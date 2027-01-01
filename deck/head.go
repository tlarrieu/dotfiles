package main

import (
	"cmp"
	"deck/ui"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"deck/board"
	"deck/clean"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The rows heading the projects' view's sections: a Linear project, a team's
// board.

func spaceGlyph(s board.Space) string {
	switch {
	case s.Duty:
		return gDuty
	case s.Pinned:
		return gPinned
	}
	return kindGlyph(s)
}

// kindGlyph: a team's, else the project's status
func kindGlyph(s board.Space) string {
	if s.Team {
		return gTeam
	}
	if f, ok := faces[projectFace(s)]; ok {
		return f.glyph
	}
	return gProject // not told yet
}

// projectFaces: a project's status type told as a ticket's
var projectFaces = map[string]string{"backlog": "TICKET_BACKLOG", "planned": "TICKET_UNSTARTED", "started": "TICKET_STARTED",
	"completed": "TICKET_COMPLETED", "canceled": "TICKET_CANCELED"}

// projectFace: one paused is of a planned type, told by its name alone
func projectFace(s board.Space) string {
	if strings.EqualFold(s.State, "paused") {
		return "TICKET_HOLD"
	}
	return projectFaces[s.Type]
}

func healthSaid(health string) (string, lipgloss.Style) {
	switch health {
	case "onTrack":
		return "on track", ui.Green
	case "atRisk":
		return "at risk", ui.Yellow
	case "offTrack":
		return "off track", ui.Red
	}
	return health, ui.Dim
}

// projectDetail: its page; its updates (their comments their replies) and
// comments, its history, as a ticket's
type projectDetail struct {
	Project struct {
		Name, URL, Description, Content string // Description: Linear's summary, a line; Content: its page's text
		Status, Health, Lead            string
		StatusType                      string    `json:"statusType"`
		StartDate                       string    `json:"startDate"`
		CreatedAt                       time.Time `json:"createdAt"`
		CreatedBy                       string    `json:"createdBy"`
		Priority, Progress              int
		Initiatives, Labels, Members    []string
		Milestones                      []struct {
			Name, Status, URL string // Status: done, next, unstarted
			Progress          int
			TargetDate        string `json:"targetDate"`
		}
		Documents, Links []struct{ Title, URL string }
	}
	ticketDetail
}

// statusTypes: a project's statuses, told in its history by name alone, as a
// ticket's types
var statusTypes = map[string]string{"Backlog": "backlog", "Planned": "unstarted", "In Progress": "started", "Completed": "completed", "Canceled": "canceled"}

func projectOf(data []byte) (*projectDetail, error) {
	var d projectDetail
	if err := clean.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	d.Issue.CreatedAt, d.Issue.CreatedBy, d.States = d.Project.CreatedAt, d.Project.CreatedBy, statusTypes
	return &d, nil
}

type spaceMsg struct {
	key string
	d   *projectDetail
	err string
}

func (m *model) fetchProject(r *board.Row) tea.Cmd {
	var f *fetched
	if d := m.projects[r.Key]; d != nil {
		f = &d.fetched
	}
	if r.Head.Team || !m.toFetch(r.Key, f, ticketFresh) {
		return nil
	}
	return m.fetchProjectNow(r.Key)
}

func (m *model) fetchProjectNow(key string) tea.Cmd {
	m.fetching[key] = true
	sh, kept := m.sh, m.keptDir
	return func() tea.Msg {
		out, err := sh("linear_project", strings.TrimPrefix(key, "project:"))
		if err != nil {
			return spaceMsg{key: key, err: "Could not fetch it from Linear: " + whyOf(out, err)}
		}
		d, err := projectOf([]byte(out))
		if err != nil {
			return spaceMsg{key: key, err: "Linear's answer made no sense: " + err.Error()}
		}
		keep(kept, key, out)
		return spaceMsg{key: key, d: d}
	}
}

func (m *model) gotProject(msg spaceMsg) {
	delete(m.fetching, msg.key)
	m.prefetched(msg.key)
	if d := m.projects[msg.key]; d != nil && m.outrun(msg.key, &d.fetched) {
		return
	}
	landed(m.projects, msg.key, msg.d, msg.err, m.now)
}

// onLinear: a ticket, or a project: what's said there is
func onLinear(r *board.Row) bool { return r.Ticket != nil || r.Head != nil }

// linearTalk: what's said on r, there; nil: not fetched, or not of Linear
func (m *model) linearTalk(r *board.Row) *ticketDetail {
	switch {
	case r.Ticket != nil:
		return m.tickets[r.Ticket.ID]
	case r.Head != nil && m.projects[r.Key] != nil:
		return &m.projects[r.Key].ticketDetail
	}
	return nil
}

// linearTeam: whose members and lists are for r: its team, a project's first
func linearTeam(r *board.Row) string {
	switch {
	case r.Ticket != nil:
		return r.Ticket.Team
	case r.Head == nil:
		return ""
	case r.Head.Team:
		return r.Head.Name
	}
	team, _, _ := strings.Cut(r.Head.Teams, ", ")
	return team
}

func (m *model) headPane(r *board.Row, width, height int) string {
	if r.Head.Team {
		return m.pane(r, []paneTab{{tabMain, "Team", func() []string { return m.teamTab(r, width) }, true}}, width, height)
	}
	d := m.projects[r.Key]
	talk := "Activity"
	if d != nil && d.has() {
		talk += pillCount(len(d.Comments))
	}
	return m.pane(r, []paneTab{
		{tabMain, "Project", func() []string {
			if d == nil || d.at.IsZero() && !d.static {
				return m.projectTab(r, d, width)
			}
			return m.tabLines(r.Key, tabMain, width, func() []string { return m.projectTab(r, d, width) })
		}, true},
		{tabActivity, talk, func() []string {
			if d == nil {
				return ticketTalk(nil, width, m.now, m.spin.View(), m.lookSince)
			}
			if d.at.IsZero() && !d.static {
				return ticketTalk(&d.ticketDetail, width, m.now, m.spin.View(), m.lookSince)
			}
			return m.tabStops(r.Key, tabActivity, width, func() ([]string, []stop) {
				return ticketTalkStops(&d.ticketDetail, nil, r.URL, width, m.now, m.spin.View(), m.lookSince)
			})
		}, false},
	}, width, height)
}

// projectTab: what linear-projects tells of it, then its page, once fetched
func (m *model) projectTab(r *board.Row, d *projectDetail, width int) []string {
	s, inner := r.Head, max(width-4, 1)
	card := m.projectFacts(r, d, inner)
	part := func(lines []string) {
		if len(lines) > 0 {
			card = append(append(card, cardRule), lines...)
		}
	}
	var state []string
	if d == nil || d.at.IsZero() && !d.static {
		var none *ticketDetail
		if d != nil {
			none = &d.ticketDetail
		}
		state = ticketState(none, width, m.spin.View())
	} else {
		p := d.Project
		var stones, linked []string
		names := 0
		for _, ms := range p.Milestones {
			names = max(names, ui.Width(ms.Name))
		}
		for _, ms := range p.Milestones {
			face := map[string]string{"done": "TICKET_COMPLETED", "next": "TICKET_STARTED"}[ms.Status]
			f, ok := faces[face]
			if !ok {
				f = faces["TICKET_UNSTARTED"]
			}
			told := "  " + progressMark(ms.Progress) + " "
			due := ui.Span{}
			if at, err := time.ParseInLocation("2006-01-02", ms.TargetDate, time.Local); err == nil {
				style := ui.Dim
				if ms.Status != "done" {
					style = dueStyle(at, m.now, ui.Dim)
				}
				due = ui.Span{Text: "  " + gDue + " " + at.Format("Jan 2"), Style: style, Url: ""}
			}
			room := max(min(names, inner-3-ui.Width(told)-ui.Width("  "+gDue+" Jan 02")), 1)
			name := ui.Pad(ui.Hyperlink(ui.Plain().Render(ui.Cut(ms.Name, room)), ms.URL), room)
			stones = append(stones, ui.Cut(f.style.Render(f.glyph+" ")+" "+name+f.style.Render(told)+due.Style.Render(due.Text), inner))
		}
		for _, l := range append(slices.Clone(p.Documents), p.Links...) {
			linked = append(linked, ui.Dim.Render(ui.GlyphPaperclip+" ")+" "+ui.Hyperlink(ui.Plain().Render(ui.Cut(cmp.Or(l.Title, l.URL), max(inner-3, 1))), l.URL))
		}
		if p.Description != "" {
			part(ui.Wrap(p.Description, inner, ui.Soft))
		}
		part(titled("Milestones", stones))
		part(titled("Documents and links", linked))
	}
	part(m.countTickets(s.Key, inner))
	if state == nil {
		desc := []string{ui.Dim.Render("No description")}
		if text := strings.TrimSpace(d.Project.Content); text != "" {
			desc = ui.Markdown(text, inner, ui.Plain())
		}
		part(desc)
	}
	return append(cardBox(card, width), state...)
}

// progressSlices: a hexagon by sixths done: none, one…, all
var progressSlices = [...]string{ui.GlyphHexagon, "󰫃", "󰫄", "󰫅", "󰫆", "󰫇", ui.GlyphHexagonOn}

// progressMark: some done shows, and full is all done only
func progressMark(pct int) string {
	last := len(progressSlices) - 1
	at := (pct*last + 50) / 100
	switch {
	case pct >= 100:
		at = last
	case pct > 0:
		at = min(max(at, 1), last-1)
	}
	return progressSlices[at]
}

// titled: lines under their name; nil: none
func titled(name string, lines []string) []string {
	if lines == nil {
		return nil
	}
	return append([]string{ui.Dim.Bold(true).Render(name)}, lines...)
}

func (m *model) projectFacts(r *board.Row, d *projectDetail, inner int) []string {
	s := r.Head
	var head []string
	bar := ui.Plain()
	if f, ok := faces[projectFace(*s)]; ok {
		bar = f.style
		head = append(head, f.style.Render(f.glyph+" ")+" "+f.style.Render(strings.ToLower(s.State)))
	} else if s.State != "" {
		head = append(head, ui.Plain().Render(strings.ToLower(s.State)))
	}
	if s.Progress >= 0 {
		head = append(head, bar.Render(progressMark(s.Progress)+" "))
	}
	if f, ok := faces[board.PriorityFace(s.Priority)]; ok {
		head = append(head, f.style.Render(f.glyph+" "))
	}
	switch s.Lead {
	case "":
		head = append(head, ui.Dim.Render(gUnassigned+" "))
	case "me":
		head = append(head, ui.Accent.Render(gAssignee+" me"))
	default:
		head = append(head, ui.Dim.Render(gAssignee+" ")+ui.Plain().Render(s.Lead))
	}
	if said, style := healthSaid(s.Health); said != "" {
		head = append(head, style.Render(said))
	}
	if d != nil && len(d.Project.Labels) > 0 {
		head = append(head, ui.Dim.Render(gLabel+" ")+ui.Plain().Render(strings.Join(d.Project.Labels, ", ")))
	}
	out := []string{ui.Cut(strings.Join(head, ui.Dim.Render(" · ")), inner)}
	var where, when facts
	if s.Teams != "" {
		where.add(val(s.Teams))
	}
	if d != nil && len(d.Project.Initiatives) > 0 {
		where.add(lab("initiative "), val(strings.Join(d.Project.Initiatives, ", ")))
	}
	if d != nil && len(d.Project.Members) > 0 {
		where.add(lab("members "), val(strings.Join(d.Project.Members, ", ")))
	}
	if d != nil {
		if at, err := time.ParseInLocation("2006-01-02", d.Project.StartDate, time.Local); err == nil {
			when.add(lab("from "), val(at.Format("Jan 2, 2006")))
		}
	}
	if !s.Due.IsZero() {
		style := ui.Plain()
		if s.Type != "completed" && s.Type != "canceled" {
			style = dueStyle(s.Due, m.now, style)
		}
		when.add(lab("due "), ui.Span{Text: s.Due.Format("Jan 2, 2006"), Style: style, Url: ""})
	}
	for _, f := range []facts{where, when} {
		if len(f) > 0 {
			out = append(out, ui.MdWrap(f, inner, "", "")...)
		}
	}
	return out
}

func (m *model) teamTab(r *board.Row, width int) []string {
	return cardBox(m.countTickets(r.Space, max(width-4, 1)), width)
}

// countTickets: a space's by status, a line each, folded or not; those closed:
// lately (all linear-projects tells)
func (m *model) countTickets(space string, width int) []string {
	type status struct {
		name, face string
		rank       [2]int
		n          int
	}
	by := map[string]*status{}
	var all []*status
	cycle, over := 0, 0
	for _, r := range m.rows {
		if r.Ticket == nil || r.Group != board.Projects || r.Space != space {
			continue
		}
		t := r.Ticket
		if by[t.State] == nil {
			by[t.State] = &status{name: t.State, face: r.CI, rank: board.StateRank(t.State, t.Type)}
			all = append(all, by[t.State])
		}
		by[t.State].n++
		if t.Cycle == "yes" {
			cycle++
			over += b2i(t.Closed())
		}
	}
	if len(all) == 0 {
		return []string{ui.Dim.Render("No open ticket")}
	}
	slices.SortStableFunc(all, func(a, b *status) int {
		return cmp.Or(slices.Compare(a.rank[:], b.rank[:]), strings.Compare(a.name, b.name))
	})
	wide, most := 0, 0
	for _, s := range all {
		wide, most = max(wide, ui.Width(s.name)), max(most, len(itoa(s.n)))
	}
	out := titled("Tickets", []string{})
	for _, s := range all {
		f := faces[s.face]
		out = append(out, ui.Cut(f.style.Render(f.glyph+" ")+" "+ui.Pad(ui.Plain().Render(s.name), wide)+"  "+ui.Plain().Render(fmt.Sprintf("%*d", most, s.n)), width))
	}
	if cycle > 0 {
		out = append(out, "", ui.Cut(ui.Dim.Render("current cycle: ")+ui.Plain().Render(ui.Plural(cycle, "ticket"))+ui.Dim.Render(fmt.Sprintf(", %d closed", over)), width))
	}
	return out
}

// headFacts: what a header tells right of its name, the first to go last as
// it narrows: its marks, then a project's health, target date and progress, in
// columns. Over: none of those
func (m *model) headFacts(r *board.Row) []string {
	marks := m.marks(r, false, plainly, 0)
	if m.noteOf(r) != "" {
		marks = ui.Dim.Render(gAnnotation+" ") + marks
	}
	if m.syncing[syncKey(r)] > 0 {
		marks = m.spin.View() + marks
	}
	s := r.Head
	if s.Team {
		return []string{marks}
	}
	if s.Type == "completed" || s.Type == "canceled" {
		if s.Duty || s.Pinned { // that glyph in its status's place
			return []string{marks, ui.BandDim.Render(strings.ToLower(s.State) + " ")}
		}
		return []string{marks}
	}
	health, due, progress := "", strings.Repeat(" ", len("X Jan 02 ")), "  "
	if said, style := healthSaid(s.Health); said != "" {
		health = style.Render(said) + "  "
	}
	if s.Progress >= 0 {
		progress = ui.BandDim.Render(progressMark(s.Progress) + " ")
	}
	if !s.Due.IsZero() {
		style := dueStyle(s.Due, m.now, ui.BandDim)
		due = style.Render(fmt.Sprintf("%s %s ", gDue, s.Due.Format("Jan 02")))
	}
	return []string{marks, health, due, progress}
}

// fitted: the parts that fit in room, the last ones left out first
func fitted(parts []string, room int) string {
	for ; len(parts) > 0; parts = parts[:len(parts)-1] {
		if s := strings.Join(parts, ""); ui.Width(s) <= room {
			return s
		}
	}
	return ""
}

// editSpace: a key on its fields
func (m *model) editSpace(k string, r *board.Row) tea.Cmd {
	if r.Head.Team {
		m.say("A team's board: nothing to set on it")
		return nil
	}
	switch k {
	case "s":
		return m.withList(r, projectStates, "statuses", m.openProjectStates)
	case "p":
		return m.setPriority(r)
	case "a":
		return m.withList(r, "members", "members", m.openLeads)
	case "l":
		if d := m.projects[r.Key]; d == nil || !d.has() {
			m.say("%s: not fetched yet", ui.Cut(r.Head.Name, 40))
			return nil
		}
		return m.withList(r, "project_labels", "labels", m.openProjectLabels)
	case " ": // read, without opening it
		if sig := rowActivity(r); m.unseen(r) {
			m.seen[r.Key] = seenMark{m.now, sig}
			m.saveSeen()
		}
	}
	return nil
}

func (m *model) openProjectStates(r *board.Row, lines []string) {
	var items []ui.PickItem
	types, sel := map[string]string{}, 0
	for _, l := range lines {
		f := strings.Split(l, "\t") // id, name, type
		if len(f) < 3 || f[0] == "" {
			continue
		}
		types[f[0]] = f[2]
		it := ui.PickItem{Label: f[1], Value: f[0], Glyph: faceGlyph(projectFace(board.Space{State: f[1], Type: f[2]}))}
		if f[1] == r.Head.State {
			it.Note, sel = "now", len(items)
		}
		items = append(items, it)
	}
	m.picker = newPicker(r, headed("status on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		if to.Note == "now" {
			return nil
		}
		return m.saveLinear(r, to.Label+" now", map[string]any{"status": to.Value}, func(r *board.Row) {
			r.Head.State, r.Head.Type = to.Label, types[to.Value]
		})
	}).FixedChoices()
	m.picker.Sel = sel
}

func (m *model) openLeads(r *board.Row, lines []string) {
	m.picker = newPicker(r, headed("lead on ", rowRef(r)), memberItems(lines, r.Head.Lead, false), false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		var lead any = to.Value // an id, "me"; No one: null
		name, done := to.Label, "led by "+to.Label+" now"
		switch {
		case to.Note == "assigned":
			return nil
		case to.Value == noOne:
			lead, name, done = nil, "", "no lead now"
		case to.Value == "me":
			name, done = "me", "led by me now"
		}
		return m.saveLinear(r, done, map[string]any{"lead": lead}, func(r *board.Row) { r.Head.Lead = name })
	})
}

func (m *model) openProjectLabels(r *board.Row, lines []string) {
	d := m.projects[r.Key]
	had, listed := map[string]bool{}, map[string]bool{}
	for _, l := range d.Project.Labels {
		had[l] = true
	}
	var items []ui.PickItem
	for _, l := range lines {
		if id, name, ok := strings.Cut(l, "\t"); ok && !listed[name] {
			listed[name] = true
			items = append(items, ui.PickItem{Label: name, Value: id, Checked: had[name]})
		}
	}
	for _, l := range d.Project.Labels { // another team's, say
		if !listed[l] {
			items = append(items, ui.PickItem{Label: l, Checked: true})
		}
	}
	if len(items) == 0 {
		m.say("No label for projects in %s", linearTeam(r))
		return
	}
	m.picker = newPicker(r, headed("labels on ", rowRef(r)), items, true, func(chosen []ui.PickItem) tea.Cmd {
		now := map[string]bool{}
		var keep, add, ids, remove []string
		for _, it := range chosen {
			now[it.Label] = true
			keep = append(keep, it.Label)
			if !had[it.Label] {
				add, ids = append(add, it.Label), append(ids, it.Value)
			}
		}
		for _, l := range d.Project.Labels {
			if !now[l] {
				remove = append(remove, l)
			}
		}
		if len(add) == 0 && len(remove) == 0 {
			return nil
		}
		fields := map[string]any{}
		if len(ids) > 0 {
			fields["addLabels"] = ids
		}
		if len(remove) > 0 {
			fields["removeLabels"] = remove
		}
		return m.saveLinear(r, labelNote(add, remove), fields, func(r *board.Row) {
			if d := m.projects[r.Key]; d != nil {
				d.Project.Labels = keep
			}
		})
	})
}

func (m *model) describeProject(r *board.Row) tea.Cmd {
	d := m.projects[r.Key]
	if r.Head.Team {
		m.say("A team's board: nothing to write there")
		return nil
	}
	if d == nil || !d.has() {
		m.say("%s: not fetched yet", ui.Cut(r.Head.Name, 40))
		return nil
	}
	id, title, body := r.Head.ID, cmp.Or(d.Project.Name, r.Head.Name), d.Project.Content
	return m.describe(syncKey(r), title, body, func(t, b string) tea.Cmd {
		fields := map[string]any{}
		if t != strings.TrimSpace(title) {
			fields["name"] = t
		}
		helper, over := "linear_save_project", []string{}
		if b != strings.TrimSpace(body) {
			fields["content"] = b
			helper, over = "linear_describe_project", []string{body}
		}
		data, _ := json.Marshal(fields)
		apply := func(t, b string) func() {
			return func() { d.Project.Name, d.Project.Content = t, b }
		}
		return m.describeSave(r, ui.Cut(title, 40), t, apply(t, b), m.undescribe(r, title, body, t, b, apply(title, body)), helper, append([]string{id, string(data)}, over...)...)
	})
}

var healths = []string{"onTrack", "atRisk", "offTrack"}

// updateProject: v: a status update: its health picked, then its text
func (m *model) updateProject(r *board.Row) tea.Cmd {
	if r.Head.Team {
		m.say("A team's board: no status to update")
		return nil
	}
	var items []ui.PickItem
	sel := 0
	for i, h := range healths {
		said, style := healthSaid(h)
		it := ui.PickItem{Label: strings.ToUpper(said[:1]) + said[1:], Value: h, Glyph: style.Render(gHealth + " ")}
		if h == r.Head.Health {
			it.Note, sel = "now", i
		}
		items = append(items, it)
	}
	m.picker = newPicker(r, headed("status update on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		health, key := chosen[0].Value, "update\x00"+r.Key
		cmd := m.openText(rowRef(r), "a status update, in markdown", func(text string) tea.Cmd {
			sh := m.sh
			edit := func(r *board.Row) { r.Head.Health = health }
			unedit := m.editNow(syncKey(r), edit)
			return m.workOn(r, func() tea.Msg {
				what := ui.Cut(r.Head.Name, 40)
				if out, err := sh("linear_update_project", r.Head.ID, health, text); err != nil {
					return doneMsg{note: what + ": update not posted (v again: back to it): " + whyOf(out, err), failed: true,
						undo: func() { unedit(); m.leave(key, leftText{text: text}) }}
				}
				return doneMsg{note: what + ": update posted", rerun: commentTrackers(r), edit: edit, shown: true}
			})
		})
		m.ask.lead = ui.Dim.Render(lower(chosen[0].Label) + ", status update on ")
		m.ask.glyphPrompt(gComment)
		m.backTo(key)
		people, read := m.mentionsFor(r)
		m.ask.people = people
		return tea.Batch(cmd, read)
	}).FixedChoices()
	m.picker.Sel = sel
	return nil
}

// projectContext: what its agent is told of it, in its system prompt; its page
// only when fetched
func (m *model) projectContext(r *board.Row) string {
	s, d := r.Head, m.projects[r.Key]
	var b strings.Builder
	fmt.Fprintf(&b, "You work on the Linear project %s (%s), id %s.\n", s.Name, s.URL, s.ID)
	fmt.Fprintf(&b, "Status %s, teams %s", cmp.Or(s.State, "?"), cmp.Or(s.Teams, "?"))
	if s.Lead != "" {
		fmt.Fprintf(&b, ", lead %s", map[bool]string{true: "the user", false: s.Lead}[s.Lead == "me"])
	}
	if said, _ := healthSaid(s.Health); said != "" {
		fmt.Fprintf(&b, ", %s", said)
	}
	if s.Progress >= 0 {
		fmt.Fprintf(&b, ", %d%% done", s.Progress)
	}
	if !s.Due.IsZero() {
		fmt.Fprintf(&b, ", due %s", s.Due.Format("2006-01-02"))
	}
	b.WriteString(".\n")
	if d == nil || !d.has() {
		b.WriteString("Read it in full on Linear (its page, its updates, its documents): what is above is all deck knew.\n")
		return b.String()
	}
	if d.Project.Description != "" {
		fmt.Fprintf(&b, "In short: %s\n", d.Project.Description)
	}
	if text := strings.TrimSpace(d.Project.Content); text != "" {
		fmt.Fprintf(&b, "Its page:\n%s\n", text)
	}
	for _, ms := range d.Project.Milestones {
		fmt.Fprintf(&b, "Milestone %s: %s, %d%% done", ms.Name, cmp.Or(ms.Status, "not begun"), ms.Progress)
		if ms.TargetDate != "" {
			fmt.Fprintf(&b, ", due %s", ms.TargetDate)
		}
		b.WriteString("\n")
	}
	for _, l := range append(slices.Clone(d.Project.Documents), d.Project.Links...) {
		fmt.Fprintf(&b, "Attached: %s (%s)\n", cmp.Or(l.Title, l.URL), l.URL)
	}
	for _, c := range d.Comments {
		what := "A comment"
		if c.Update {
			what = "A status update"
		}
		fmt.Fprintf(&b, "%s by %s (%s):\n%s\n", what, cmp.Or(c.Author.Name, "someone"), c.CreatedAt.Format(time.RFC3339), c.Body)
	}
	return b.String()
}

func (m *model) spawnOnProject(r *board.Row, prompt string) tea.Cmd {
	if r.Home == "" || !dirExists(r.Home) {
		m.say("No main checkout here for an agent to work in (see ~/.project)")
		return nil
	}
	return m.spawnFresh(r, mainCloneOf(r.Home), rowRef(r), prompt, "AGENT_PR="+r.Key, "AGENT_CONTEXT="+m.projectContext(r))
}

func (m *model) startProject(r *board.Row) tea.Cmd {
	if r.Session != "" {
		m.say("An agent is on it already (i: prompt it)")
		return nil
	}
	prompt := fmt.Sprintf("Look into the Linear project %s (%s). Read its page, its updates, its documents and its open tickets, "+
		"explore the code it is about, then tell me where it stands and what you would do next, before changing anything.", r.Head.Name, r.URL)
	return m.toldAs(r, prompt, "deck: start "+rowRef(r), m.spawnOnProject(r, prompt))
}

func (m *model) promptOnProject(r *board.Row) tea.Cmd {
	return m.openAgentAsk("agent on ", rowRef(r), r.Home, func(text string) tea.Cmd {
		return m.spawnOnProject(r, text)
	})
}
