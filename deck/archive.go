package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/archive"
	"deck/board"
)

// e: a row put away, with what's drawn under it, till something happens on one
// of them (archive.Entry's Back), or an agent starts there; snoozed (b): or its
// time comes. ge: both

// unlistedFor: how long a row is told no more before its entry goes: GitHub's
// search may miss one for a refresh
const unlistedFor = time.Hour

// fetching: how long a tracker may take, from asking to writing
const fetching = time.Minute

// archiveKey: "": not to archive. A ticket's, whichever its row; none for its
// other one (Twin), there for its pull requests
func archiveKey(r *board.Row) string {
	switch {
	case r.Twin != nil:
		return ""
	case r.Ticket != nil:
		return archive.Ticket(r.Ticket.ID)
	case prRow(r):
		return archive.PR(prName(r))
	}
	return ""
}

// put: archived, though maybe shown, for a row under it that isn't
func (m *model) put(r *board.Row) bool {
	_, ok := m.archived[archiveKey(r)]
	return ok
}

func (m *model) isAway(r *board.Row) bool { return m.away[r] || m.put(r) }

// ties: the rows, by what binds them
type ties struct {
	main   map[string]*board.Row       // by archiveKey: the stages' one, else the projects'
	kids   map[*board.Row][]*board.Row // by Parent
	joined map[*board.Row][]*board.Row // by Joined
}

func tie(rows []*board.Row) ties {
	t := ties{map[string]*board.Row{}, map[*board.Row][]*board.Row{}, map[*board.Row][]*board.Row{}}
	for _, r := range rows {
		if key := archiveKey(r); key != "" && (t.main[key] == nil || t.main[key].Group == board.Projects) {
			t.main[key] = r
		}
		if r.Child && r.Parent != nil {
			t.kids[r.Parent] = append(t.kids[r.Parent], r)
		}
		if r.Joined != nil {
			t.joined[r.Joined] = append(t.joined[r.Joined], r)
		}
	}
	return t
}

// over: the join a ticket's drawn over (nil: none)
func over(r *board.Row) *board.Row {
	if r.Ticket != nil && r.Child && r.Parent != nil {
		return r.Parent.Joined
	}
	return nil
}

// allUnder: r's children, theirs…
func (t ties) allUnder(r *board.Row) []*board.Row {
	var out []*board.Row
	for _, k := range t.kids[r] {
		out = append(append(out, k), t.allUnder(k)...)
	}
	return out
}

// awayRows: those not listed for what's archived: these, and those there for
// one of these alone
func (m *model) awayRows(t ties) map[*board.Row]bool {
	away, asked := map[*board.Row]bool{}, map[*board.Row]bool{}
	var is func(r *board.Row) bool
	is = func(r *board.Row) bool {
		if asked[r] {
			return away[r]
		}
		asked[r] = true
		put, j := m.put(r), over(r)
		switch {
		case j != nil: // over pull requests: as long as one is
			away[r] = (put || r.Twin != nil) && !slices.ContainsFunc(t.joined[j], func(p *board.Row) bool { return !is(p) })
		case r.Twin != nil: // on its own, over pull requests: as long as one is
			away[r] = m.put(r.Twin) || len(t.kids[r]) > 0 && !slices.ContainsFunc(t.kids[r], func(p *board.Row) bool { return !m.put(p) })
		case put:
			away[r] = true
		case r.Child && r.Parent != nil && (r.Ticket == nil || r.Ticket.Unassigned || r.Group == board.Projects):
			away[r] = is(r.Parent)
		}
		return away[r]
	}
	if len(m.archived) > 0 {
		for _, r := range m.rows {
			is(r)
		}
	}
	return away
}

// archivedWith: the rows e on r archives: a ticket's sub-issues and the pull
// requests it's over; a pull request's tickets, when over no other still listed
func (m *model) archivedWith(t ties, r *board.Row) []*board.Row {
	var out []*board.Row
	take := func(r *board.Row) {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	ticket := func(r *board.Row) {
		if archiveKey(r) != "" {
			take(r)
		}
		for _, k := range t.allUnder(r) {
			if k.Ticket != nil && k.Twin == nil && !k.Ticket.Unassigned {
				take(k)
			}
		}
	}
	join := r.Joined
	if r.Ticket != nil {
		ticket(r)
		if join = over(r); join != nil {
			for _, p := range t.joined[join] {
				take(p)
			}
		} else if r.Twin != nil {
			for _, p := range t.kids[r] {
				take(p)
			}
		}
	} else {
		take(r)
		if slices.ContainsFunc(t.joined[join], func(p *board.Row) bool { return p != r && !m.away[p] }) {
			join = nil
		}
	}
	if join != nil {
		for _, k := range t.kids[join] {
			if k.Ticket != nil {
				ticket(k)
			}
		}
	}
	return out
}

// archivedGroup: those archived together, back together: what ge draws as one
// tree
type archivedGroup struct {
	at, until time.Time // until: the first of them due
	mine      bool
	top       *board.Row // the first listed
}

// groupOf: what r's archived with (With), or there for ("": listed still)
func (m *model) groupOf(t ties, r *board.Row) string {
	switch e, ok := m.archived[archiveKey(r)]; {
	case ok:
		return e.With
	case !m.away[r]:
	case over(r) != nil:
		for _, p := range t.joined[over(r)] {
			if with := m.groupOf(t, p); with != "" {
				return with
			}
		}
	case r.Twin != nil:
		if e, ok := m.archived[archiveKey(r.Twin)]; ok {
			return e.With
		}
		return m.archived[archiveKey(t.kids[r][0])].With
	case r.Parent != nil:
		return m.groupOf(t, r.Parent)
	}
	return ""
}

// inArchive: a ticket once, by its stages' row when it has one; what's under it
// with it
func (m *model) inArchive(t ties, r *board.Row) bool {
	switch {
	case m.put(r):
		return t.main[archiveKey(r)] == r
	case m.groupOf(t, r) == "" || r.Group == board.Projects && ticketOf(r, "me"):
		return false
	}
	return over(r) != nil || r.Twin != nil || m.inArchive(t, r.Parent)
}

// groupUp: the archive's rows, whole trees of those the filter matches
func (m *model) groupUp(t ties, match func(*board.Row) bool) map[*board.Row]bool {
	m.groups, m.groupNamed = map[*board.Row]string{}, map[string]*archivedGroup{}
	matched, pulls, shown := map[string]bool{}, map[string]bool{}, map[*board.Row]bool{}
	for _, r := range m.rows {
		if !m.inArchive(t, r) {
			continue
		}
		with := m.groupOf(t, r)
		m.groups[r] = with
		matched[with] = matched[with] || match(r)
		g := m.groupNamed[with]
		if g == nil {
			g = &archivedGroup{mine: rowMine(r)}
			m.groupNamed[with] = g
		}
		e, ok := m.archived[archiveKey(r)]
		if !ok {
			continue
		}
		g.at = e.At
		if !e.Until.IsZero() && (g.until.IsZero() || e.Until.Before(g.until)) {
			g.until = e.Until
		}
		if prRow(r) && !pulls[with] { // whose work it is, over whose ticket
			pulls[with], g.mine = true, rowMine(r)
		}
	}
	for r, with := range m.groups {
		shown[r] = matched[with]
	}
	return shown
}

func rowMine(r *board.Row) bool {
	if r.Ticket != nil {
		return r.Ticket.Assignee == "me"
	}
	return r.Group != board.Review
}

// stateOf: as review-queue tells it too (its archived column)
func stateOf(r *board.Row) archive.State {
	s := archive.State{Said: r.Spoken, Mention: r.Mention}
	if t := r.Ticket; t != nil {
		s.Over = t.Closed()
		s.Owed = t.Assignee == "me" && !s.Over
		return s
	}
	s.Draft = r.Draft || r.Review == "DRAFT"
	s.Over = r.Closed || r.Stage == board.StDeploying || r.Stage == board.StDeployed || r.Review == "MERGED" || r.Review == "CLOSED"
	if rowMine(r) {
		s.Owed = !s.Over
		return s
	}
	s.Asked, s.AskedAt = r.Asked, r.Since.Unix()
	s.Owed = !s.Draft && (r.Asked == archive.Me || r.Review == "REVIEW_CHANGED" && !r.Approved)
	return s
}

// worked: an agent on r, or a row under it
func (t ties) worked(r *board.Row) bool {
	return slices.ContainsFunc(append(t.allUnder(r), r), func(x *board.Row) bool {
		return x.Session != "" || x.Lead != nil && x.Lead.Session != ""
	})
}

func (t ties) unpushed(r *board.Row) bool {
	return slices.ContainsFunc(append(t.allUnder(r), r), func(x *board.Row) bool { return x.Unpushed || x.Ahead > 0 || x.Changed > 0 })
}

// archive: e; on one archived: back
func (m *model) archive(r *board.Row) tea.Cmd {
	if m.put(r) || m.mode == archiveMode {
		return m.unarchive(r, m.groupOf(tie(m.rows), r))
	}
	return m.putAway(r, time.Time{})
}

// toPutAway: r and what goes with it. ok false: not to, why said
func (m *model) toPutAway(r *board.Row) (rows []*board.Row, ok bool) {
	t := tie(m.rows)
	rows = m.archivedWith(t, r)
	for i, x := range rows {
		if main := t.main[archiveKey(x)]; main != nil { // the projects' one tells less
			rows[i] = main
		}
		switch x = rows[i]; {
		case t.worked(x) || m.eggFor(x) == eggSpawning:
			m.warn("%s: not archived: an agent is on it", x.Label())
			return nil, false
		case t.unpushed(x):
			m.warn("%s: not archived: work not pushed there", x.Label())
			return nil, false
		}
	}
	return rows, true
}

// putAway: until: snoozed; zero: archived
func (m *model) putAway(r *board.Row, until time.Time) tea.Cmd {
	rows, ok := m.toPutAway(r)
	if !ok || len(rows) == 0 {
		return nil
	}
	if m.archived == nil {
		m.archived = map[string]archive.Entry{}
	}
	head := cmp.Or(archiveKey(r), archiveKey(rows[0]))
	var with []string
	for _, x := range rows {
		e := archive.Entry{At: m.now, Until: until, With: head, State: stateOf(x)}
		if x.Ticket != nil {
			// Its comments' time is asked for once archived: those it was
			// updated by were shown. Linear may date that before a comment:
			// those from before it was last fetched too, and the last one known
			e.Said = max(x.Since.Unix(), m.status.TicketsAt.Add(-fetching).Unix(), x.Spoken)
		}
		m.archived[archiveKey(x)] = e
		if x.Label() != r.Label() {
			with = append(with, x.Label())
		}
	}
	m.keepArchive()
	m.relistPast()
	said := r.Label() + " archived"
	if !until.IsZero() {
		said = r.Label() + " snoozed"
	}
	if len(with) > 0 {
		said += ", " + strings.Join(with, ", ") + " with it,"
	}
	if !until.IsZero() {
		said += " till " + wakes(m.now, until)
	}
	m.say("%s · ge: see them", strings.TrimSuffix(said, ","))
	return m.hush(r, rows)
}

// relistPast: the list anew, the cursor on the row after, r's gone
func (m *model) relistPast() {
	var next []string
	for _, v := range m.visible[min(m.cursor, len(m.visible)):] {
		next = append(next, v.Key)
	}
	for i := min(m.cursor, len(m.visible)) - 1; i >= 0; i-- {
		next = append(next, m.visible[i].Key)
	}
	m.refilter()
	for _, key := range next {
		if at := m.visibleAt(key); at >= 0 {
			m.move(at)
			return
		}
	}
}

// hush: what was said on rows so far marked handled, as space does, but the
// flags; what came since, not shown yet, counts once they're back
func (m *model) hush(r *board.Row, rows []*board.Row) tea.Cmd {
	var calls [][]string
	var rerun []string
	again := func(tracker string) {
		if !slices.Contains(rerun, tracker) {
			rerun = append(rerun, tracker)
		}
	}
	for _, x := range rows {
		n := len(calls)
		if t := x.Ticket; t != nil {
			for _, id := range talkOf(x) {
				calls = append(calls, []string{"linear_acknowledge", t.ID, id})
			}
			if len(calls) > n {
				again("linear-issues")
			}
			continue
		}
		if x.Asks() {
			calls = append(calls, []string{"github_acknowledge_mention", x.Mention})
		}
		if x.Threads+x.Comments > 0 {
			shown := x.Said
			if shown == 0 {
				shown = m.now.Unix()
			}
			calls = append(calls, []string{"github_acknowledge", x.Repo, itoa(x.Number), fmt.Sprint(shown)})
		}
		if !rowMine(x) { // archived or not: told there, for awesome's counter
			again("review-queue")
		} else if len(calls) > n {
			again("merge-queue --pr " + prName(x))
		}
	}
	if len(calls)+len(rerun) == 0 {
		return nil
	}
	name := r.Label()
	return m.workOn(r, func() tea.Msg {
		for _, c := range calls {
			if _, err := m.sh(c[0], c[1:]...); err != nil {
				return doneMsg{note: name + ": archived, what was said not marked handled: " + err.Error(), failed: true}
			}
		}
		return doneMsg{rerun: rerun}
	})
}

// unarchive: r's whole group
func (m *model) unarchive(r *board.Row, with string) tea.Cmd {
	t := tie(m.rows)
	reviews := false
	var others []string
	for key, e := range m.archived {
		if e.With == with {
			delete(m.archived, key)
			x := t.main[key]
			reviews = reviews || x != nil && x.Ticket == nil && !rowMine(x)
			if x != nil && x.Label() != r.Label() {
				others = append(others, x.Label())
			}
		}
	}
	m.keepArchive()
	m.relistPast()
	said := r.Label() + " back on the list"
	if slices.Sort(others); len(others) > 0 {
		said += ", " + strings.Join(others, ", ") + " with it"
	}
	m.say("%s", said)
	if !reviews {
		return nil
	}
	return m.workOn(r, func() tea.Msg { return doneMsg{rerun: []string{"review-queue"}} })
}

// comeBack: the entries over: their rows back, marked new; or their work done,
// or told no more: gone. Whether any was
func (m *model) comeBack() bool {
	if len(m.archived) == 0 {
		return false
	}
	t := tie(m.rows)
	gone, anew := map[string]bool{}, map[string]bool{} // by With
	dropped := false
	for key, e := range m.archived {
		r := t.main[key]
		if r == nil {
			if m.unlisted(key) {
				delete(m.archived, key)
				dropped = true
			}
			continue
		}
		delete(m.missing, key)
		switch s := stateOf(r); {
		case s.Over && !e.Over:
			gone[e.With] = true
		case t.worked(r) || e.Back(s, m.now):
			gone[e.With], anew[e.With] = true, true
		}
	}
	for key, e := range m.archived {
		if !gone[e.With] {
			continue
		}
		delete(m.archived, key)
		dropped = true
		if !anew[e.With] {
			continue
		}
		for _, r := range m.rows {
			if at, told := toldAt(rowActivity(r)); told && archiveKey(r) == key {
				back := fmt.Sprint(at - 1)
				if r.Ticket != nil {
					back = backSig
				}
				m.seen[r.Key] = seenMark{m.seen[r.Key].at, back}
				m.saveSeen()
			}
		}
	}
	if dropped {
		m.keepArchive()
	}
	return dropped
}

// unlisted: long enough, its trackers all well
func (m *model) unlisted(key string) bool {
	st := m.status
	if st.Failed != "" || strings.HasPrefix(key, archive.PR("")) && st.Stale+st.Unwatched != "" ||
		strings.HasPrefix(key, archive.Ticket("")) && st.LinearStale+st.LinearOut != "" {
		return false
	}
	if m.missing == nil {
		m.missing = map[string]time.Time{}
	}
	since, ok := m.missing[key]
	if !ok {
		m.missing[key] = m.now
	}
	return ok && m.now.Sub(since) > unlistedFor
}

// snoozeOver: each second
func (m *model) snoozeOver() {
	for _, e := range m.archived {
		if e.Due(m.now) {
			if m.comeBack() {
				m.relist()
			}
			return
		}
	}
}

func (m *model) keepArchive() {
	if m.saveArchive == nil {
		return
	}
	if err := m.saveArchive(m.archived); err != nil {
		m.warn("The archive isn't saved: %v", err)
	}
}

// view: v shown, the cursor on the row there standing for the selected one
func (m *model) view(v mode) {
	m.detailFull = false
	same := m.sameIn(v, m.selected())
	m.mode = v
	m.refilter()
	if at := m.visibleAt(same); at >= 0 {
		m.cursor = at
	}
}

// toggleArchive: ge, back where I was once there
func (m *model) toggleArchive() {
	if m.mode == archiveMode {
		m.view(m.beforeArchive)
		m.goBack(m.archiveFrom)
		return
	}
	m.beforeArchive, m.archiveFrom = m.mode, m.here()
	m.view(archiveMode)
}

const (
	archivedMine   = "Mine"
	archivedOthers = "Others'"
)

func (m *model) archiveSection(r *board.Row) string {
	if g := m.groupNamed[m.groups[r]]; g != nil && g.mine {
		return archivedMine
	}
	return archivedOthers
}

// byArchived: mine first, the latest first, a group's in the board's order
func (m *model) byArchived(rows []*board.Row) {
	slices.SortStableFunc(rows, func(a, b *board.Row) int {
		x, y := m.groupNamed[m.groups[a]], m.groupNamed[m.groups[b]]
		return cmp.Or(b2i(y.mine)-b2i(x.mine), y.at.Compare(x.at), strings.Compare(m.groups[a], m.groups[b]))
	})
	for _, r := range rows {
		if g := m.groupNamed[m.groups[r]]; g.top == nil {
			g.top = r
		}
	}
}

func (m *model) treeTop(r *board.Row) bool {
	g := m.groupNamed[m.groups[r]] // nil: back meanwhile, the cursor on it
	return g != nil && g.top == r
}

// timeOf: a row's time column; in the archive, a tree's first row's alone: how
// long till it's back, snoozed; else since when it's there
func (m *model) timeOf(r *board.Row) string {
	if m.mode != archiveMode {
		return when(r, m.now)
	}
	if !m.treeTop(r) {
		return ""
	}
	g := m.groupNamed[m.groups[r]]
	if g.until.IsZero() {
		return board.Span(m.now.Sub(g.at), false, false)
	}
	return gSnooze + " " + board.Span(g.until.Sub(m.now), false, true)
}
