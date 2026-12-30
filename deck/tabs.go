package main

import (
	"cmp"
	"slices"

	"deck/board"
)

// The tab picked holds on its row until the cursor leaves it.

func (m *model) tabOrder(r *board.Row) []int {
	out := m.tabPriority(r)
	if m.jobsShown(r) { // never landed on
		out = append(out, tabJobs)
	}
	slices.SortFunc(out, func(a, b int) int { return cmp.Compare(tabPlace(a), tabPlace(b)) })
	return out
}

// tabPlace: the Uncommitted tab right after the Agent one, its latest go; the
// News one where the Activity one is; the others as numbered (kept on disk: not renumbered)
func tabPlace(t int) float64 {
	switch t {
	case tabUncommitted:
		return tabAgent + 0.5
	case tabNews:
		return tabActivity
	}
	return float64(t)
}

// r's tabs, in the order its task wants them
func (m *model) tabPriority(r *board.Row) []int {
	if r == nil {
		return nil
	}
	return m.withNews(r, m.tabsWanted(r))
}

func (m *model) tabsWanted(r *board.Row) []int {
	var out []int
	if m.agentTabShown(r) {
		out = append(out, tabAgent)
	}
	if m.uncommittedShown(r) {
		out = append(out, tabUncommitted)
	}
	if m.pendingShown(r) {
		out = append(out, tabPending)
	}
	code := func() []int {
		if m.codeShown(r) {
			return []int{tabDiff}
		}
		return nil
	}
	switch p := detailRow(r); {
	case r.Issue != nil:
		return append(append(out, tabMain), code()...)
	case r.Ticket != nil:
		talk := []int{tabMain, tabActivity}
		if d := m.tickets[r.Ticket.ID]; r.Asks() || d != nil && ticketTalkWaits(d) {
			talk = []int{tabActivity, tabMain}
		}
		return append(append(out, talk...), code()...)
	case r.Head != nil && r.Head.Team:
		return append(out, tabMain)
	case r.Head != nil:
		return append(out, tabMain, tabActivity)
	case noPR(r):
		return append(out, code()...)
	case p.Asks():
		return append(out, tabActivity, tabMain, tabDiff)
	case p.Group == board.Review && p.Bot:
		return append(out, tabMain, tabDiff, tabActivity)
	case p.Group == board.Review:
		if d := m.details[detailKey(r)]; d != nil && talkWaits(d, true) {
			return append(out, tabActivity, tabMain, tabDiff)
		}
		return append(out, tabMain, tabActivity, tabDiff)
	}
	// Mine: activity first when it waits on me, unless its checks fail.
	if d := m.details[detailKey(r)]; d != nil && talkWaits(d, false) && !checksNeedMe(detailRow(r)) {
		return append(out, tabActivity, tabMain, tabDiff)
	}
	return append(out, tabMain, tabActivity, tabDiff)
}

// -1: no tab at all.
func (m *model) landTab(r *board.Row) int {
	if order := m.tabPriority(r); len(order) > 0 {
		return order[0]
	}
	return -1
}

// checksNeedMe: my pull request's checks need me: one failed (its merge
// queue's too), or a conflict holds the merge.
func checksNeedMe(r *board.Row) bool {
	return slices.ContainsFunc(r.Reasons, func(s string) bool { return s == "ci" || s == "conflict" || s == "queue" })
}

// talkWaits: whether a pull request's discussion waits on me: an unresolved
// thread whose last word isn't mine (on one I review: one I took part in).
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

// ticketTalkWaits: whether a ticket's discussion waits on me: an unresolved
// thread, its last word not mine.
func ticketTalkWaits(d *ticketDetail) bool {
	last := map[string]ticketComment{} // by thread: its first comment's id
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

// tabKeys: each tab's key: the picker's digits (bépo's too), $ for the Agent
// tab; none for the Uncommitted one. Its glyph: the digit in a circle (md has no $ circle).
var tabKeys = map[int]pickDigitKey{
	tabMain:     {pickDigits[0].digit, pickDigits[0].bepo, "󰲠"},
	tabActivity: {pickDigits[1].digit, pickDigits[1].bepo, "󰲢"},
	tabDiff:     {pickDigits[2].digit, pickDigits[2].bepo, "󰲤"},
	tabPending:  {pickDigits[3].digit, pickDigits[3].bepo, "󰲦"},
	tabNews:     {pickDigits[1].digit, pickDigits[1].bepo, "󰲢"},
	tabAgent:    {"$", "$", gDollar},
}

func tabOfKey(k string) int {
	for t, d := range tabKeys {
		if t != tabNews && (k == d.digit || k == d.bepo) { // the Activity one's
			return t
		}
	}
	return -1
}

// held as a ctrl+tab pick; in a narrow window the details go full screen.
func (m *model) showTabKind(t int) {
	r := m.selected()
	if r == nil {
		return
	}
	if t == tabActivity && prRow(r) && m.newsOf(r).count() > 0 {
		shown := m.detailShown() && talkTab(m.shownTab())
		if m.newsUp(r) != shown { // on it: the other one
			t = tabNews
		}
	} else if !slices.Contains(m.tabOrder(r), t) {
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

func mainName(r *board.Row) string {
	switch {
	case r.Issue != nil:
		return "Issue"
	case r.Ticket != nil:
		return "Ticket"
	case r.Head != nil && r.Head.Team:
		return "Team"
	case r.Head != nil:
		return "Project"
	}
	return tabNames[tabMain]
}

func (m *model) noTab(r *board.Row, t int) string {
	switch t {
	case tabAgent:
		return "No Agent tab: no agent on it"
	case tabPending:
		return "No Pending tab: nothing waiting to be pushed"
	case tabActivity:
		if r.Issue != nil {
			return "No Activity tab on a Sentry issue"
		}
		if r.Head != nil {
			return "No Activity tab on a team"
		}
		return "No Activity tab on local work"
	case tabMain:
		return "No " + mainName(r) + " tab on local work"
	}
	// Code: always there for a pull request; for work, as codeShown has it.
	switch d := m.diffs[diffKey(r)]; {
	case !workDiff(r):
		return "No Code tab: no work checked out for it"
	case m.pendingAwaited(r) || d == nil:
		return "No Code tab yet: its changes are being fetched"
	case m.pendingShown(r):
		if p := m.pendingOf(r); p != nil && p.whole {
			return "No Code tab: all of it in Pending"
		}
	case r.Ticket != nil && len(d.files)+d.left > 0:
		return "No Code tab: all of it on its pull requests"
	}
	return "No Code tab: nothing changed there"
}
