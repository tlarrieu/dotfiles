package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/ui"
	"slices"
	"sort"
	"strings"
)

type mode int

const (
	stagesMode mode = iota
	projectsMode
	nextMode
	archiveMode
)

func (m *model) flat() bool { return m.mode == nextMode }

type section struct{ key, glyph, name string }

func (m *model) sectionKey(r *board.Row) string {
	if m.underHeld(r) {
		return m.held.sec
	}
	switch m.mode {
	case projectsMode:
		return r.Space
	case nextMode:
		return levelWords[r.Level]
	case archiveMode:
		return m.archiveSection(r)
	}
	return groupNames[sectionOf(r)]
}

// sections: the stages, else the spaces (a project, a team's board),
// as linear-projects lists them.
func (m *model) sections() []section {
	var out []section
	if m.mode == projectsMode {
		for _, s := range m.status.Spaces {
			out = append(out, section{s.Key, spaceGlyph(s), s.Name})
		}
		return out
	}
	if m.mode == archiveMode {
		return []section{{archivedMine, glyphs.Archive, archivedMine}, {archivedOthers, glyphs.Archive, archivedOthers}}
	}
	if m.mode == nextMode {
		for _, l := range board.Levels {
			word := levelWords[l]
			out = append(out, section{word, "", strings.ToUpper(word[:1]) + word[1:]})
		}
		return out
	}
	for _, g := range []board.Group{board.Plan, board.Mine, board.Iterate, board.Shipping} {
		out = append(out, section{groupNames[g], groupGlyphs[g], groupNames[g]})
	}
	return out
}

var groupNames = map[board.Group]string{board.Plan: "Inbox", board.Mine: "Bench", board.Iterate: "Audit", board.Shipping: "Outbox"}

var groupGlyphs = map[board.Group]string{board.Plan: gInbox, board.Mine: gBench, board.Iterate: gAudit, board.Shipping: gOutbox}

func topOf(r *board.Row) *board.Row {
	for r.Child && r.Parent != nil {
		r = r.Parent
	}
	return r
}

// sectionOf: Sentry's issues and reviews in the inbox, with Plan's tickets;
// those under way on the bench. A child: its topmost parent's.
func sectionOf(r *board.Row) board.Group {
	r = topOf(r)
	switch {
	case r.Group == board.Errors && r.Bench:
		return board.Mine
	case r.Group == board.Errors:
		return board.Plan
	case r.Group == board.Review && (r.Agent != "" || r.Drafts > 0 || r.Bench):
		return board.Mine
	case r.Group == board.Review:
		return board.Plan
	}
	return r.Group
}

// listRank: the order within a section. In the inbox: Sentry's issues,
// tickets, then reviews. On the bench: my work, Sentry's issues, then reviews.
func listRank(r *board.Row) [2]int {
	section, g := sectionOf(r), topOf(r).Group
	kind := 2 * int(g)
	switch {
	case g == board.Errors && section == board.Mine:
		kind = 2*int(board.Mine) + 1
	case g == board.Errors:
		kind = -1
	}
	return [2]int{int(section), kind}
}

// treeMark: a row's dot, the line of those under it down from there; branch:
// what it hangs from, the line of the one it's under, past the lines of those
// further up with a row still to come. A join's tickets, several, are under
// none: the first starts their line. No tree in the focus view.
func (m *model) treeMark(r *board.Row) (branch, dot string) {
	if m.flat() {
		return "", glyphs.Bullet
	}
	at := slices.Index(m.visible, r)
	over := at >= 0 && at+1 < len(m.visible) && m.treeOver(m.visible[at+1]) == r // the first under it comes right after
	if m.treeOver(r) == nil {
		if over {
			return "", glyphs.BulletTie
		}
		return "", glyphs.Bullet
	}
	branch, dot = glyphs.LinkLast, glyphs.BulletEnd
	if m.followed(r) {
		branch = glyphs.LinkTee
	}
	if r.Parent != nil && m.joins[r.Parent.Joined] != nil && m.joins[r.Parent.Joined].first == r && m.joins[r.Parent.Joined].many {
		branch = glyphs.LinkFirst
	}
	if over {
		dot = glyphs.BulletBend
	}
	for p := m.treeOver(r); p != nil && m.treeOver(p) != nil; p = m.treeOver(p) {
		if m.followed(p) {
			branch = "│ " + branch
		} else {
			branch = "  " + branch
		}
	}
	return branch, dot
}

// join: pull requests drawn as one tree with their tickets. over: what the pull
// requests are under there: their ticket; several: no row of the list's, those
// tickets under it too (stacked on another: the last ticket, all of them under
// that other)
type join struct {
	over  *board.Row
	first *board.Row // the first ticket
	many  bool
}

// joinUp: those with a ticket in sight; none for a row held where it no longer
// belongs, away from the others
func (m *model) joinUp() {
	m.joins, m.nests = map[*board.Row]*join{}, map[*board.Row]bool{}
	if !m.flat() && m.mode != archiveMode { // a stack's: each archived on its own
		in := map[*board.Row]bool{}
		for _, r := range m.visible {
			in[r] = true
		}
		for _, r := range m.visible {
			m.nests[r] = r.Nests() && in[r.On] && !m.strayed(r) && !m.strayed(r.On)
		}
	}
	for _, r := range m.visible {
		if r.Ticket == nil || !r.Child || r.Parent == nil || r.Parent.Joined == nil || m.torn(r) {
			continue
		}
		if j := m.joins[r.Parent.Joined]; j == nil {
			m.joins[r.Parent.Joined] = &join{over: r, first: r}
		} else if m.hung(r.Parent) {
			j.over = r
		} else if !j.many {
			j.over, j.many = &board.Row{}, true
		}
	}
}

func (m *model) strayed(r *board.Row) bool { return m.held != nil && m.held.stray && m.underHeld(r) }

// torn: strayed from the join it's in
func (m *model) torn(r *board.Row) bool { return m.strayed(r) && !m.held.whole }

// hung: r stacked on another, its own tickets between the two
func (m *model) hung(r *board.Row) bool { return m.nests[r] && !r.Shares }

// treeOver: what r is drawn under: its parent, but in a join or a stack
func (m *model) treeOver(r *board.Row) *board.Row {
	p := m.anyOver(r)
	if m.mode != archiveMode || p == nil {
		return p
	}
	in := p
	if j := m.joins[r.Joined]; j != nil && j.over == p {
		in = j.first
	} else if r.Parent != nil && m.joins[r.Parent.Joined] != nil && m.joins[r.Parent.Joined].over == p {
		in = m.joins[r.Parent.Joined].first
	}
	if m.groups[in] != m.groups[r] || m.groups[r] == "" { // a tree: those archived together alone
		return nil
	}
	return p
}

func (m *model) anyOver(r *board.Row) *board.Row {
	if m.torn(r) {
		return m.parentOf(r)
	}
	if m.nests[r] && (r.Shares || m.joins[r.Joined] == nil) {
		return r.On
	}
	if j := m.joins[r.Joined]; r.Joined != nil && j != nil {
		return j.over
	}
	if p := r.Parent; r.Ticket != nil && r.Child && p != nil && p.Joined != nil && m.joins[p.Joined] != nil {
		if m.hung(p) {
			return p.On
		}
		if j := m.joins[p.Joined]; j.many {
			return j.over
		}
		return nil
	}
	return m.parentOf(r)
}

func (m *model) followed(r *board.Row) bool {
	at := -1
	for i, x := range m.visible {
		if x == r {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	parent := m.treeOver(r)
	for _, x := range m.visible[at+1:] {
		p := m.treeOver(x)
		if p == parent {
			return true
		}
		for ; p != nil && p != r; p = m.treeOver(p) {
		}
		if p == nil {
			return false
		}
	}
	return false
}

func (m *model) refilter() {
	m.held = nil
	m.list(false)
}

// typed: the filter's text changed: off a header, a parent there for what's
// under it, on the first ticket it matches
func (m *model) typed() {
	m.refilter()
	terms := ui.ParseTerms(m.filter.Value())
	if r := m.selected(); m.mode != projectsMode || r == nil || m.filter.Value() == "" || terms.Match(r.Search) {
		return
	}
	for i, r := range m.visible {
		if i > m.cursor && r.Head == nil && terms.Match(r.Search) {
			m.move(i)
			return
		}
	}
}

func (m *model) relist() { m.list(true) }

func (m *model) list(hold bool) { m.listFrom(hold, m.selectedIn()) }

// selectedIn: the selected row's section
func (m *model) selectedIn() string {
	if r := m.selected(); r != nil {
		return m.sectionKey(r)
	}
	return ""
}

// listFrom: sec: where the selected row was, before its edit
func (m *model) listFrom(hold bool, sec string) {
	keep, at := m.keptKey(), m.cursor
	shown := m.listable()
	m.visible = m.visible[:0]
	for _, r := range m.rows {
		if shown[r] {
			m.visible = append(m.visible, r)
		}
	}
	m.sortListed()
	if hold && m.shipped(keep, sec) {
		hold, keep, m.cursor = false, "", at
		m.held = nil
	}
	if hold {
		m.keepHeld(keep, at, sec)
	}
	m.joinUp()
	m.cursor = min(m.cursor, max(len(m.visible)-1, 0))
	for i, r := range m.visible {
		if r.Key == keep {
			m.cursor = i
		}
	}
	r := m.selected()
	if r == nil || r.Key != keep {
		m.scroll = 0
	}
	// Its row gone (no longer listed at all): the prompt inline closed
	// (kept as a draft), the request's card left
	if a := m.ask; a != nil && a.pane && m.inlineOn(r) == nil {
		m.closeInline()
	}
	if m.answer != nil && (r == nil || r.Session != m.answer.session) {
		m.leaveAnswer()
	}
}

// keptKey: the row the cursor stays on: the selected one, or the one it became
func (m *model) keptKey() string {
	r := m.selected()
	if r == nil {
		return ""
	}
	if there := m.cameOf(r); there != nil {
		return there.Key
	}
	// Its work a pull request now: its one row left is there
	if r.Twin != nil && !slices.ContainsFunc(m.rows, func(x *board.Row) bool { return x.Key == r.Key }) {
		return r.Twin.Key
	}
	return r.Key
}

// listable: the rows this view has, filtered; those it hides, counted by
// section
func (m *model) listable() map[*board.Row]bool {
	typed := ui.ParseTerms(m.filter.Value())
	clear(m.hiddenDone)
	clear(m.hiddenTaken)
	clear(m.hiddenOpen)
	m.hiddenAway, m.awayMatch = map[string]int{}, 0
	t := tie(m.rows)
	m.away = m.awayRows(t)
	if m.mode == archiveMode {
		return m.groupUp(t, func(r *board.Row) bool { return typed.Match(r.Search) })
	}
	others := map[string]bool{} // the projects not mine: folded, but those pinned or on duty for, asked for
	for _, s := range m.status.Spaces {
		others[s.Key] = s.Others && !s.Pinned && !s.Duty
	}
	// The rows a child alone matches under are listed too: under no header,
	// it wouldn't be drawn
	shown := map[*board.Row]bool{}
	var folded, away []*board.Row
	for _, r := range m.rows {
		if r.Head != nil { // once its tickets are told
			continue
		}
		ok := m.inView(r) && typed.Match(r.Search)
		switch {
		case !ok:
		case r.Ticket != nil && r.Ticket.Trashed():
			ok = m.showTrash && m.mode == projectsMode
		case m.mode != projectsMode && (m.away[r] || m.flat() && m.put(r)): // the boards show all of theirs
			if m.put(r) {
				away = append(away, r)
			}
			ok = false
		case m.mode == stagesMode && closedTicket(r) && sectionOf(r) == board.Plan:
			ok = false // nothing left to do there: the projects' view has it
		case !m.showDone && (closedTicket(r) || m.mode == projectsMode && (takenTicket(r) || others[r.Space] && !ticketOf(r, "me"))):
			folded = append(folded, r)
			ok = false
		}
		if m.flat() {
			shown[r] = ok
			continue
		}
		for ; ok && r != nil && !shown[r]; r = r.Parent {
			shown[r] = true
			if j := over(r); j != nil && m.away[r.Parent] && slices.ContainsFunc(t.joined[j], func(p *board.Row) bool { return !m.away[p] }) {
				break // there for another of them
			}
		}
	}
	m.countHidden(shown, folded, away)
	if m.mode == projectsMode {
		m.listHeads(shown, typed.Match)
	}
	return shown
}

// inView: whether this view has r, unfiltered
func (m *model) inView(r *board.Row) bool {
	switch m.mode {
	case projectsMode:
		return r.Group == board.Projects
	case nextMode:
		return r.Group != board.Projects && (r.NeedsMe || r.Leaving > 0 && r.Level.Lit())
	}
	return r.Group != board.Projects
}

func (m *model) countHidden(shown map[*board.Row]bool, folded, away []*board.Row) {
	told := map[string]bool{}
	for _, r := range away { // a group once
		if with := m.archived[archiveKey(r)].With; !shown[r] && !told[with] {
			told[with] = true
			m.awayMatch++
			m.hiddenAway[m.sectionKey(r)]++
		}
	}
	for _, r := range folded {
		switch {
		case shown[r]:
		case closedTicket(r):
			m.hiddenDone[m.sectionKey(r)]++
		case takenTicket(r):
			m.hiddenTaken[m.sectionKey(r)]++
		default:
			m.hiddenOpen[m.sectionKey(r)]++
		}
	}
}

// listHeads: the projects' own rows: those with tickets listed or hidden, or
// matched themselves; all of them, unfiltered
func (m *model) listHeads(shown map[*board.Row]bool, match func(string) bool) {
	full := map[string]bool{}
	for r, ok := range shown {
		full[r.Space] = full[r.Space] || ok
	}
	for _, r := range m.rows {
		if r.Head != nil {
			shown[r] = full[r.Space] || m.filter.Value() == "" || match(r.Search) ||
				m.hiddenDone[r.Space]+m.hiddenTaken[r.Space]+m.hiddenOpen[r.Space] > 0
		}
	}
}

// sortListed: in the order the sections show: the projects' as board.Spaces
// orders them; the next view ranked
func (m *model) sortListed() {
	switch m.mode {
	case nextMode:
		m.ranked(m.visible)
	case archiveMode:
		m.byArchived(m.visible)
	default:
		sort.SliceStable(m.visible, func(i, j int) bool {
			ra, rb := listRank(m.visible[i]), listRank(m.visible[j])
			return ra[0] < rb[0] || ra[0] == rb[0] && ra[1] < rb[1]
		})
	}
}

// sameIn: the row of view v standing for r ("": none). Between the stages'
// and focus views, keys are the same
func (m *model) sameIn(v mode, r *board.Row) string {
	if r == nil || (v == projectsMode) == (r.Group == board.Projects) {
		return ""
	}
	key := func(id string) string {
		if v == projectsMode {
			return "space:" + id
		}
		return board.TicketKey(id)
	}
	if r.Ticket != nil {
		return key(r.Ticket.ID)
	}
	r = detailRow(r)
	if r.Number == 0 {
		return ""
	}
	pr := prName(r)
	attached := ""
	for _, t := range m.rows {
		switch {
		case t.Ticket == nil || t.Group == board.Projects:
		case t.Parent == r && (!r.Shares || t.Ticket.PRs[pr] != ""): // sharing: maybe another's
			return key(t.Ticket.ID)
		case attached == "" && t.Ticket.PRs[pr] != "":
			attached = key(t.Ticket.ID)
		}
	}
	return attached
}

// parentOf: the row r shows under, nil when none (heading its unit)
func (m *model) parentOf(r *board.Row) *board.Row {
	if r.Child {
		return r.Parent
	}
	return nil
}

// shipped: whether the row has just moved to the Outbox: not held then, the
// cursor goes on down the list
func (m *model) shipped(key, sec string) bool {
	outbox := groupNames[board.Shipping]
	if key == "" || sec == outbox || m.mode != stagesMode {
		return false
	}
	i := slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == key })
	return i >= 0 && groupNames[sectionOf(m.visible[i])] == outbox
}

type heldRow struct {
	key, sec string
	stray    bool
	whole    bool // a pull request, its tickets with it, none shared
}

// keepHeld: the row kept listed as the data changed: where it belongs, else
// where it was, in its section, faded
func (m *model) keepHeld(key string, at int, sec string) {
	m.held = nil
	i := slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == key })
	if key == "" || i < 0 {
		return
	}
	r := m.rows[i]
	j := slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == key })
	if j >= 0 && m.sectionKey(r) == sec {
		m.held = &heldRow{key: key, sec: sec}
		return
	}
	var under []*board.Row
	m.visible = slices.DeleteFunc(m.visible, func(v *board.Row) bool {
		if m.below(v, key) {
			under = append(under, v)
			return true
		}
		return v.Key == key
	})
	order := map[string]int{}
	for k, s := range m.sections() {
		order[s.key] = k
	}
	lo, hi := 0, len(m.visible)
	for k, v := range m.visible {
		switch o := order[m.sectionKey(v)]; {
		case o < order[sec], o == order[sec] && v.Head != nil:
			lo = k + 1
		case o > order[sec] && hi == len(m.visible):
			hi = k
		}
	}
	m.visible = slices.Insert(m.visible, max(min(at, hi), lo), board.TicketsFirst(append([]*board.Row{r}, under...))...)
	m.held = &heldRow{key: key, sec: sec, stray: true, whole: r.Joined != nil && !r.Shares}
}

// below: whether r is listed under the row of that key (the views of rows
// on their own: none is)
func (m *model) below(r *board.Row, key string) bool {
	if m.flat() || m.mode == archiveMode {
		return false
	}
	for p := r.Parent; p != nil; p = p.Parent {
		if p.Key == key {
			return true
		}
	}
	return false
}

func (m *model) underHeld(r *board.Row) bool {
	return m.held != nil && (r.Key == m.held.key || m.below(r, m.held.key))
}
