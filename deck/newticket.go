package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
)

// C: a ticket written in a form over the board, as Linear's own: its title,
// its description, its fields on pills, each set by the picker its key opens
// on a row, with alt here. Those pickers edit a row of the form's own, in no list: their
// saves end up here (see saveLinearOr).

// unwritten: the id of the form's row, in its pickers' titles
const unwritten = "new ticket"

type newTicket struct {
	row    *board.Row
	fields map[string]any // as linear_save takes them: what isn't said by the row's ticket
	title  ui.Prompt
	body   ui.Prompt
	at     int // the text focused: atTitle, atBody

	// Where it was drawn last, for the mouse: its texts, its pills (atPills,
	// and which)
	spots []formSpot
}

const (
	atTitle = iota
	atBody
	atPills
)

type formSpot struct{ y, x, end, at int }

// created: a ticket just created, to land on once listed, the cursor still
// where it was
type created struct {
	id, from string
	until    time.Time
}

const createdWait = 2 * time.Minute

// writing: whether r is the form's own row
func (m *model) writing(r *board.Row) bool { return m.newticket != nil && m.newticket.row == r }

// newTicket: C: the last one left, back; else one in the team, the project of
// the row under the cursor; none there: in the first board's team
func (m *model) newTicket() tea.Cmd {
	if n := len(m.leftTickets); n > 0 {
		f := m.leftTickets[n-1]
		m.leftTickets = m.leftTickets[:n-1]
		m.newticket = f
		return f.focus()
	}
	team, project, id := m.whereNew()
	if team == "" {
		m.say("No Linear team listed yet to create a ticket in")
		return nil
	}
	f := ticketForm(&board.Ticket{Team: team, Project: project, Assignee: "me"}, map[string]any{"assignee": "me"})
	if id != "" {
		f.fields["project"] = id
	}
	m.toBacklog(f)
	m.newticket, m.note = f, ""
	return f.focus()
}

func ticketForm(t *board.Ticket, fields map[string]any) *newTicket {
	t.ID = unwritten
	input := func(placeholder string) ui.Prompt {
		in := ui.NewInput(placeholder)
		in.SetPromptFunc(0, func(int) string { return "" })
		return ui.Prompt{Input: in}
	}
	f := &newTicket{row: &board.Row{Group: board.Projects, Ticket: t}, fields: fields, title: input("Ticket title"), body: input("Add description…")}
	f.title.Input.CharLimit = 512 // Linear's
	return f
}

// toBacklog: f's status, its team's backlog: what linear_create takes for none
func (m *model) toBacklog(f *newTicket) {
	t := f.row.Ticket
	delete(f.fields, "state")
	t.State, t.Type = "Backlog", "backlog"
	lines, _ := m.cachedList("states", t.Team) // by the name it has there
	for _, l := range lines {
		if s := strings.Split(l, "\t"); len(s) > 2 && s[2] == t.Type {
			t.State = s[1]
			f.fields["state"] = s[0]
			return
		}
	}
}

// inTeam: whether s is a board of team's
func inTeam(s board.Space, team string) bool {
	return s.Team && s.Name == team || !s.Team && (s.Teams == "" || slices.Contains(strings.Split(s.Teams, ", "), team))
}

func (m *model) whereNew() (team, project, id string) {
	spaces := m.status.Spaces
	if r := m.selected(); r != nil && linearTeam(r) != "" {
		name := ""
		if r.Head != nil && !r.Head.Team {
			name = r.Head.Name
		} else if r.Ticket != nil {
			name = r.Ticket.Project
		}
		if i := slices.IndexFunc(spaces, func(s board.Space) bool { return !s.Team && name != "" && s.Name == name }); i >= 0 {
			return linearTeam(r), name, spaces[i].ID
		}
		return linearTeam(r), "", ""
	}
	for _, s := range spaces {
		if s.Others && !s.Pinned && !s.Duty {
			continue
		}
		if team = linearTeam(&board.Row{Head: &s}); team != "" {
			return team, "", ""
		}
	}
	return "", "", ""
}

// teams: those of the boards listed, and the form's own
func (m *model) teams() []string {
	var out []string
	add := func(name string) {
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if m.newticket != nil {
		add(m.newticket.row.Ticket.Team)
	}
	for _, s := range m.status.Spaces {
		if s.Team {
			add(s.Name)
			continue
		}
		for _, t := range strings.Split(s.Teams, ", ") {
			add(t)
		}
	}
	slices.Sort(out)
	return out
}

// input: the text focused
func (f *newTicket) input() *ui.Prompt {
	if f.at == atBody {
		return &f.body
	}
	return &f.title
}

func (f *newTicket) focus() tea.Cmd {
	f.title.Input.Blur()
	f.body.Input.Blur()
	return f.input().Input.Focus()
}

func (f *newTicket) to(at int) tea.Cmd {
	f.at = at
	return f.focus()
}

// update: the text focused takes msg; a title is one line, whatever's pasted
func (f *newTicket) update(msg tea.Msg) tea.Cmd {
	cmd := f.input().Update(msg)
	if v := f.title.Input.Value(); strings.Contains(v, "\n") {
		f.title.Input.SetValue(strings.Join(strings.Fields(v), " "))
		f.title.Fit()
	}
	return cmd
}

func (f *newTicket) written() bool {
	return strings.TrimSpace(f.title.Input.Value()+f.body.Input.Value()) != ""
}

// set: a picker's choice: null unsets a field. Labels are the row's ticket's
func (f *newTicket) set(fields map[string]any, edit func(*board.Row)) {
	for k, v := range fields {
		switch {
		case k == "addLabels" || k == "removeLabels":
		case v == nil:
			delete(f.fields, k)
		default:
			f.fields[k] = v
		}
	}
	edit(f.row)
}

// pill: one of the form's fields. key: with alt, opens its picker, as alone on
// a row
type pill struct {
	key, glyph, text string
	style            lipgloss.Style
	set              bool
	open             func() tea.Cmd
}

func (m *model) pills() []pill {
	f := m.newticket
	r, t := f.row, f.row.Ticket
	var out []pill
	if len(m.teams()) > 1 {
		out = append(out, pill{key: "T", glyph: glyphs.Team, text: t.Team, set: true, open: m.pickTeam})
	}
	face := faces[board.TicketFace(t)]
	state := pill{key: "s", glyph: cmp.Or(face.glyph, gTicketTodo), style: face.style, text: t.State, set: true,
		open: func() tea.Cmd { return m.setStatus(r) }}
	priority := pill{key: "p", glyph: glyphs.NoPriority, text: "Priority", open: func() tea.Cmd { return m.setPriority(r) }}
	if t.Priority > 0 {
		face := faces[board.PriorityFace(t.Priority)]
		priority.glyph, priority.style, priority.set = face.glyph, face.style, true
		for _, p := range priorities {
			if p.n == t.Priority {
				priority.text = p.name
			}
		}
	}
	whose := pill{key: "a", glyph: glyphs.Unassigned, text: "No one", open: func() tea.Cmd { return m.assign(r) }}
	if t.Assignee != "" {
		whose.glyph, whose.text, whose.set = glyphs.Assignee, t.Assignee, true
		if t.Assignee == "me" {
			whose.text, whose.style = m.myName(t.Team), theme.Accent
		}
	}
	if t.Delegate != "" {
		whose.text, whose.set = whose.text+" · "+t.Delegate, true
	}
	labels := pill{key: "l", glyph: glyphs.Label, text: "Labels", open: func() tea.Cmd { return m.labels(r) }}
	if len(t.Labels) > 0 {
		labels.text, labels.set = strings.Join(t.Labels, ", "), true
	}
	project := pill{key: "P", glyph: glyphs.Project, text: "No project", open: func() tea.Cmd { return m.moveTicket(r) }}
	if t.Project != "" {
		project.text, project.set = t.Project, true
	}
	due := pill{key: "d", glyph: glyphs.Due, text: "No due date", open: func() tea.Cmd { return m.setDue(r) }}
	if !t.Due.IsZero() {
		due.text, due.set = t.Due.Format("Mon 2 Jan"), true
	}
	return append(out, state, priority, whose, labels, project, due)
}

// myName: as team's members have it, once read
func (m *model) myName(team string) string {
	lines, _ := m.cachedList("members", team)
	for _, l := range lines {
		if f := strings.Split(l, "\t"); len(f) > 2 && f[2] == "yes" {
			return f[1]
		}
	}
	return "Me"
}

// pickTeam: another: what's of the former's goes
func (m *model) pickTeam() tea.Cmd {
	f := m.newticket
	t := f.row.Ticket
	var items []ui.PickItem
	sel := 0
	for i, name := range m.teams() {
		it := ui.PickItem{Label: name, Glyph: theme.Dim.Render(glyphs.Team + " ")}
		if name == t.Team {
			it.Note, sel = "now", i
		}
		items = append(items, it)
	}
	m.picker = newPicker(f.row, headed("team for ", unwritten), items, false, func(chosen []ui.PickItem) tea.Cmd {
		if chosen[0].Note == "now" {
			return nil
		}
		t.Team, t.Labels = chosen[0].Label, nil
		m.toBacklog(f)
		delete(f.fields, "delegate")
		t.Delegate = ""
		if t.Assignee != "" {
			t.Assignee, f.fields["assignee"] = "me", "me"
		}
		if !slices.ContainsFunc(m.status.Spaces, func(s board.Space) bool { return !s.Team && s.Name == t.Project && inTeam(s, t.Team) }) {
			t.Project = ""
			delete(f.fields, "project")
		}
		return nil
	}).FixedChoices()
	m.picker.Sel = sel
	return nil
}

func (m *model) newTicketKeys() [][2]string {
	next := "description"
	if m.newticket.at == atBody {
		next = "title"
	}
	keys := ""
	for _, p := range m.pills() {
		keys += "/" + p.key
	}
	return [][2]string{{"ctrl+enter", "create"}, {"tab", next}, {"alt+" + keys[1:], "properties"}, {"esc", "keep for later"}, {"ctrl+c", "discard"}}
}

func (m *model) newTicketKey(msg tea.KeyMsg) tea.Cmd {
	f, k := m.newticket, msg.String()
	in := &f.input().Input
	line := in.LineInfo()
	switch k {
	case "esc":
		m.leaveTicket(f)
		m.newticket = nil
		return nil
	case "ctrl+j": // ctrl+enter, as kitty sends it in deck
		return m.createTicket()
	case "tab", "shift+tab":
		return f.to(atTitle + atBody - f.at)
	case "enter", "alt+enter", "shift+enter":
		if f.at == atTitle {
			return f.to(atBody)
		}
		msg = tea.KeyMsg{Type: tea.KeyEnter, Alt: true} // a new line
	case "down":
		if f.at == atTitle && line.RowOffset >= line.Height-1 {
			return f.to(atBody)
		}
	case "up":
		if f.at == atBody && in.Line() == 0 && line.RowOffset == 0 {
			return f.to(atTitle)
		}
	}
	if key, ok := strings.CutPrefix(k, "alt+"); ok {
		pills := m.pills()
		if i := slices.IndexFunc(pills, func(p pill) bool { return p.key == key }); i >= 0 {
			return pills[i].open()
		}
	}
	return f.update(msg)
}

func (m *model) leaveTicket(f *newTicket) {
	if f.written() {
		m.leftTickets = append(m.leftTickets, f)
		m.say("Ticket not created · C to go back to it")
	}
}

// discardTicket: ctrl+c: ctrl+z brings it back
func (m *model) discardTicket() {
	f := m.newticket
	m.newticket, m.discard = nil, nil
	if f.written() {
		m.discard = &discarded{ticket: f, until: time.Now().Add(discardLife)}
		m.say("Ticket discarded · ctrl+z to bring it back")
		m.noteUntil = m.discard.until
	}
}

// createTicket: closed at once, its form back should Linear refuse it
func (m *model) createTicket() tea.Cmd {
	f := m.newticket
	title := strings.TrimSpace(f.title.Input.Value())
	if title == "" {
		m.warn("No title")
		return f.to(atTitle)
	}
	t := f.row.Ticket
	fields := maps.Clone(f.fields)
	fields["title"], fields["team"] = title, t.Team
	if body := strings.TrimSpace(f.body.Input.Value()); body != "" {
		fields["description"] = body
	}
	if len(t.Labels) > 0 {
		fields["labels"] = t.Labels
	}
	data, _ := json.Marshal(fields)
	m.newticket = nil
	from := rowKey(m.selected())
	return m.workOn(f.row, func() tea.Msg {
		id, err := m.sh("linear_create", string(data))
		if err != nil {
			return doneMsg{note: "“" + ui.Cut(title, 40) + "”: not created: " + err.Error(), failed: true, undo: func() { m.takeBack(f) }}
		}
		id = strings.TrimSpace(id)
		return doneMsg{note: id + ": created", said: true, rerun: []string{"linear-projects --ticket " + id, "linear-issues"}, saved: func() {
			m.created = created{id, from, time.Now().Add(createdWait)}
		}}
	})
}

// takeBack: f, refused: open again, but over something else: C then
func (m *model) takeBack(f *newTicket) {
	if m.newticket != nil && !m.newticket.written() {
		m.newticket = nil
	}
	if m.dialogUp() || m.help || m.pool != nil || m.peekShown() != nil {
		m.leftTickets = append(m.leftTickets, f)
		return
	}
	m.newticket = f
	f.focus()
}

// toCreated: on the ticket just created, now it's listed
func (m *model) toCreated() {
	c := m.created
	if c.id == "" {
		return
	}
	if time.Now().After(c.until) || rowKey(m.selected()) != c.from || m.dialogUp() || m.talkOn() || m.lineOn() {
		m.created = created{}
		return
	}
	if at := slices.IndexFunc(m.visible, func(r *board.Row) bool { return r.Ticket != nil && r.Ticket.ID == c.id }); at >= 0 {
		m.created = created{}
		m.move(at)
	}
}

const (
	bodyRows = 3   // a description's least
	formWide = 120 // the form's, its pills fitting it
)

// chips: the pills, on a line room wide: too narrow a window, those unset are
// their glyph alone, then the longest are cut
func (m *model) chips(room int) []string {
	pills := m.pills()
	draw := func(most int, bare bool) []string {
		var out []string
		for _, p := range pills {
			text := ui.Cut(p.text, most)
			if bare && !p.set {
				text = ""
			}
			out = append(out, ui.Chip(p.glyph, text, p.style, p.set))
		}
		return out
	}
	fits := func(chips []string) bool { return ui.Width(strings.Join(chips, " ")) <= room }
	const long = 40
	out := draw(long, false)
	for most := long; !fits(out) && most > 0; most-- {
		out = draw(most, true)
	}
	return out
}

// viewNewTicket: its card, and where each of its stops is on it
func (m *model) viewNewTicket(width int) []string {
	f := m.newticket
	most := max(width-8, 20)
	chips := m.chips(most - 4)
	outer := min(max(formWide, ui.Width(strings.Join(chips, " "))+4), most)
	inner := outer - 4
	f.spots = f.spots[:0]
	lines := []string{theme.Dim.Render("new ticket in ") + theme.Bold.Render(f.row.Ticket.Team), ui.CardRule}
	text := func(p *ui.Prompt, at, least int) {
		p.Input.SetWidth(inner)
		p.Fit()
		p.StyleCursor()
		rows := p.Lines("")
		for _, l := range rows {
			if f.at != at {
				l = strings.ReplaceAll(l, ui.BoxMark, "")
			} else if least == 1 {
				l = theme.Bold.Render(l)
			}
			f.spots = append(f.spots, formSpot{len(lines) + 1, 0, outer, at})
			lines = append(lines, l)
		}
		for range max(least-len(rows), 0) {
			f.spots = append(f.spots, formSpot{len(lines) + 1, 0, outer, at})
			lines = append(lines, "")
		}
		lines = append(lines, ui.CardRule)
	}
	text(&f.title, atTitle, 1)
	text(&f.body, atBody, bodyRows)
	row := ""
	for i, chip := range chips {
		if row != "" {
			row += " "
		}
		x := 2 + ui.Width(row)
		f.spots = append(f.spots, formSpot{len(lines) + 1, x, x + ui.Width(chip), atPills + i})
		row += chip
	}
	lines = append(lines, row)
	return ui.CardBox(lines, outer)
}

// overNewTicket: the form over the board, faded
func (m *model) overNewTicket(frame string) string {
	box := m.viewNewTicket(m.width)
	lines := strings.Split(frame, "\n")
	for i := range min(m.listHeight(), len(lines)) {
		lines[i] = ui.Dimmed(ui.Unlinked(lines[i]))
	}
	left, top := max((m.width-ui.Width(box[0]))/2, 0), max((m.listHeight()-len(box))/2, 0)
	for i := range m.newticket.spots {
		s := &m.newticket.spots[i]
		s.y, s.x, s.end = s.y+top, s.x+left, s.end+left
	}
	return ui.Overlay(strings.Join(lines, "\n"), box, left, top)
}

func (m *model) newTicketMouse(msg tea.MouseMsg) tea.Cmd {
	f := m.newticket
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return nil
	}
	for _, s := range f.spots {
		if msg.Y != s.y || msg.X < s.x || msg.X >= s.end {
			continue
		}
		if s.at >= atPills {
			return m.pills()[s.at-atPills].open()
		}
		return f.to(s.at)
	}
	return nil
}
