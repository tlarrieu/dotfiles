package main

import (
	"slices"

	"deck/board"
)

// The detail pane's tabs, always in the same order: Agent, Jobs (what it
// runs, right after it: see jobs.go), Overview (Ticket, Issue), Discussion,
// Code, Pending; each its key (see tabKeys: $ 1 2 3 4 on bépo's number row)
// but Jobs; ctrl+tab walks them. A row lands on the one its task wants
// first (see tabPriority, landTab). The tab chosen holds on that row until
// the cursor leaves it

// tabOrder: r's tabs, in their order (see above)
func (m *model) tabOrder(r *board.Row) []int {
	out := m.tabPriority(r)
	if m.jobsShown(r) { // (never landed on)
		out = append(out, tabJobs)
	}
	slices.Sort(out) // (the tabs' constants: in that order)
	return out
}

// tabPriority: r's tabs, in the order the task at hand wants them (the
// first: landed on, see landTab). Its Agent tab first (when it has
// something to show), its Pending tab (something in it, see pending.go),
// then:
//   - my pull request's (Iterate, Shipping): Overview (its checks,
//     its description: see overviewTab), Discussion, Code; Discussion first
//     when it waits on me and its checks don't (see checksNeedMe,
//     talkWaits)
//   - one I review: Overview, Discussion, Code; Discussion first when
//     a thread of mine waits on me; a bot's: Overview, Code,
//     Discussion
//   - a ticket's: Ticket, Discussion (first when a comment waits on me),
//     its agent's Code; an issue's: Issue, its agent's Code
//   - local work's: its Code
func (m *model) tabPriority(r *board.Row) []int {
	if r == nil {
		return nil
	}
	var out []int
	if m.agentTabShown(r) {
		out = append(out, tabAgent)
	}
	if m.pendingShown(r) { // (right after its agent's: its work, not pushed yet)
		out = append(out, tabPending)
	}
	code := func() []int { // (its agent's work: something in it, see codeShown)
		if m.codeShown(r) {
			return []int{tabDiff}
		}
		return nil
	}
	switch p := detailRow(r); {
	case r.Issue != nil: // (its Issue tab: tabMain, see issuePane)
		return append(append(out, tabMain), code()...)
	case r.Ticket != nil: // (its Ticket tab: tabMain, see ticketPane)
		talk := []int{tabMain, tabDiscussion}
		if d := m.tickets[r.Ticket.ID]; d != nil && ticketTalkWaits(d) {
			talk = []int{tabDiscussion, tabMain}
		}
		return append(append(out, talk...), code()...)
	case noPR(r):
		return append(out, code()...)
	case p.Group == board.Review && p.Bot:
		return append(out, tabMain, tabDiff, tabDiscussion)
	case p.Group == board.Review:
		if d := m.details[detailKey(r)]; d != nil && talkWaits(d, true) {
			return append(out, tabDiscussion, tabMain, tabDiff)
		}
		return append(out, tabMain, tabDiscussion, tabDiff)
	}
	// Mine: its discussion first when it waits on me, its checks not
	// failing (those first)
	if d := m.details[detailKey(r)]; d != nil && talkWaits(d, false) && !checksNeedMe(detailRow(r)) {
		return append(out, tabDiscussion, tabMain, tabDiff)
	}
	return append(out, tabMain, tabDiscussion, tabDiff)
}

// landTab: the tab r opens on, moved to: the one its task wants first (an
// agent on it: its Agent tab, see tabPriority). -1: no tab at all
func (m *model) landTab(r *board.Row) int {
	if order := m.tabPriority(r); len(order) > 0 {
		return order[0]
	}
	return -1
}

// checksNeedMe: whether my pull request's checks need me: one failed (its
// merge queue's too), or a conflict holds its merge
func checksNeedMe(r *board.Row) bool {
	return slices.ContainsFunc(r.Reasons, func(s string) bool { return s == "ci" || s == "conflict" || s == "queue" })
}

// talkWaits: whether a pull request's discussion waits on me: a thread
// unresolved, its last word not mine (one I review: a thread I took part
// in); mine, a comment on it too, past my last (acknowledged: not)
func talkWaits(d *detail, review bool) bool {
	for _, t := range d.Threads {
		if t.Resolved {
			continue
		}
		mine, last := t.Mine, t.Mine
		for _, c := range t.Comments {
			mine, last = mine || c.Mine, c.Mine
		}
		if !last && (!review || mine) {
			return true
		}
	}
	if review {
		return false
	}
	for _, c := range slices.Backward(d.Comments) {
		if c.Mine {
			break
		}
		if !c.Acked {
			return true
		}
	}
	return false
}

// ticketTalkWaits: whether a ticket's discussion waits on me: a thread
// unresolved, its last word not mine
func ticketTalkWaits(d *ticketDetail) bool {
	last := map[string]ticketComment{} // by thread (its first comment's id)
	resolved := map[string]bool{}
	for _, c := range d.Comments {
		id := c.ID
		if c.ParentID != "" {
			id = c.ParentID
		} else {
			resolved[id] = c.ResolvedAt != nil
		}
		if l, ok := last[id]; !ok || !c.CreatedAt.Before(l.CreatedAt) {
			last[id] = c
		}
	}
	for id, c := range last {
		if !resolved[id] && !c.Mine {
			return true
		}
	}
	return false
}

// tabKeys: each kind of tab's key: a small picker's digits (bépo's
// unshifted keys too, see pickDigits), $ (left of 1 on bépo) the Agent
// tab; its pill's glyph, the digit in a circle (md has no dollar in one:
// its plain one)
var tabKeys = map[int]pickDigitKey{
	tabMain:       {pickDigits[0].digit, pickDigits[0].bepo, "󰲠"}, // md numeric 1 circle
	tabDiscussion: {pickDigits[1].digit, pickDigits[1].bepo, "󰲢"}, // md numeric 2 circle
	tabDiff:       {pickDigits[2].digit, pickDigits[2].bepo, "󰲤"}, // md numeric 3 circle
	tabPending:    {pickDigits[3].digit, pickDigits[3].bepo, "󰲦"}, // md numeric 4 circle
	tabAgent:      {"$", "$", gDollar},
}

// tabOfKey: the tab k shows (-1: none)
func tabOfKey(k string) int {
	for t, d := range tabKeys {
		if k == d.digit || k == d.bepo {
			return t
		}
	}
	return -1
}

// showTabKind: tab t on the row selected (its key, see tabKeys): shown,
// held as a ctrl+tab pick (see setTab), line mode and comment mode left;
// the list alone (a narrow window): its details full screen on it. The
// row without it: nothing moves, why said. Already shown: nothing
func (m *model) showTabKind(t int) {
	r := m.selected()
	if r == nil {
		return
	}
	if !slices.Contains(m.tabOrder(r), t) {
		m.say("%s", m.noTab(r, t))
		return
	}
	if m.detailShown() && m.shownTab() == t {
		return
	}
	if !m.detailShown() {
		m.detailFull = true
	}
	m.lines, m.talk = nil, nil
	m.setTab(t)
}

// mainName: r's main tab's name (tabMain): its Issue, its Ticket, its
// Overview
func mainName(r *board.Row) string {
	switch {
	case r.Issue != nil:
		return "Issue"
	case r.Ticket != nil:
		return "Ticket"
	}
	return tabNames[tabMain]
}

// noTab: why r has no tab t (see showTabKind)
func (m *model) noTab(r *board.Row, t int) string {
	switch t {
	case tabAgent:
		return "No Agent tab: no agent on it"
	case tabPending:
		return "No Pending tab: nothing waiting to be pushed"
	case tabDiscussion:
		if r.Issue != nil {
			return "No Discussion tab on a Sentry issue"
		}
		return "No Discussion tab on local work"
	case tabMain:
		return "No " + mainName(r) + " tab on local work"
	}
	// Code: a pull request's always there; work's, as codeShown has it
	switch d := m.diffs[diffKey(r)]; {
	case !workDiff(r):
		return "No Code tab: no work checked out for it"
	case m.pendingAwaited(r) || d == nil:
		return "No Code tab yet: its changes are being fetched"
	case m.pendingShown(r):
		if p := m.pendingOf(r); p != nil && p.unpushed {
			return "No Code tab: its branch isn't pushed, all of it in Pending"
		}
	}
	return "No Code tab: nothing changed there"
}
