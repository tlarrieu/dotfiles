package main

import (
	"cmp"
	"slices"

	"deck/board"
)

// tabPick: the tab picked, holding on its row until the cursor leaves it; a
// peek's its own, apart from the row's under it
type tabPick struct {
	tab    int
	tabRow string // the row it's on (another: its own)
	// The row whose Jobs tab I chose over its Agent one, whose Activity one over
	// its news, whose code whole over what's new in it
	overAgent, overNews, overNew string
	early                        int // tab, shown before what's on it was there
}

// moved: p, its row's key now another (a peek's row, listed since)
func (p *tabPick) moved(key string) {
	was := p.tabRow
	if was == "" || was == key {
		return
	}
	for _, on := range []*string{&p.tabRow, &p.overAgent, &p.overNews, &p.overNew} {
		if *on == was {
			*on = key
		}
	}
}

// settleSide: a tab opened before what's on it was there, its new side unknown
// then: on that one once it is, as if opened then. But for what's opened on it
// since, or a comment linked: on the other
func (m *model) settleSide(r *board.Row) {
	if p := m.peekShown(); m.peekOn != nil && p != nil && p.comment != "" || m.ask != nil || m.talk != nil || m.lines != nil {
		m.early = 0
		return
	}
	if m.tabBlank(r, m.tab) {
		switch m.early = m.tab; m.tab {
		case tabActivity:
			m.overNews = ""
		case tabDiff:
			m.overNew = ""
		}
		return
	}
	was := m.early
	m.early = 0
	switch {
	case was != m.tab:
	case was == tabActivity && m.newsOf(r).any():
		m.tab, m.scroll = tabNews, 0
	case was == tabDiff && m.newOf(r) != nil:
		m.tab, m.scroll = tabNew, 0
	}
}

// tabBlank: whether what's on t, all of a tab's two sides, isn't there yet
func (m *model) tabBlank(r *board.Row, t int) bool {
	switch t {
	case tabActivity:
		return newsRow(r) && m.talkCount(r) == ""
	case tabDiff:
		d := m.wholeOf(r)
		return d == nil || !d.has()
	}
	return false
}

func (m *model) tabOrder(r *board.Row) []int {
	out := m.tabPriority(r)
	if i := slices.Index(out, tabAgent); i >= 0 && m.jobsUp(r) {
		out[i] = tabJobs
	}
	slices.SortFunc(out, func(a, b int) int { return cmp.Compare(tabPlace(a), tabPlace(b)) })
	return out
}

// tabPlace: the News tab where the Activity one is, the Unseen one where the Code
// one is; the others as numbered (kept on disk: not renumbered)
func tabPlace(t int) int {
	switch t {
	case tabNews:
		return tabActivity
	case tabNew:
		return tabDiff
	}
	return t
}

// r's tabs, in the order its task wants them
func (m *model) tabPriority(r *board.Row) []int {
	if r == nil {
		return nil
	}
	return m.withNew(r, m.withNews(r, m.tabsWanted(r)))
}

func (m *model) tabsWanted(r *board.Row) []int {
	var out []int
	if m.agentTabShown(r) {
		out = append(out, tabAgent)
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
		if r.Asks() || m.newsOf(r).ticket.threads > 0 {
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
		if order[0] == tabAgent && m.jobsUp(r) {
			return tabJobs
		}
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

// tabKeys: each tab's key: the picker's digits (bépo's too), $ for the Agent
// tab. Its glyph: the digit in a circle (md has no $ circle).
var tabKeys = map[int]pickDigitKey{
	tabMain:     {pickDigits[0].digit, pickDigits[0].bepo, "󰲠"},
	tabActivity: {pickDigits[1].digit, pickDigits[1].bepo, "󰲢"},
	tabDiff:     {pickDigits[2].digit, pickDigits[2].bepo, "󰲤"},
	tabNew:      {pickDigits[2].digit, pickDigits[2].bepo, "󰲤"},
	tabNews:     {pickDigits[1].digit, pickDigits[1].bepo, "󰲢"},
	tabAgent:    {"$", "$", gDollar},
	tabJobs:     {"$", "$", gDollar},
}

// pillName: t's, the same on both its sides: sideMark tells them apart
func pillName(t int) string {
	switch t {
	case tabNews:
		t = tabActivity
	case tabNew:
		t = tabDiff
	case tabJobs:
		t = tabAgent
	}
	return tabNames[t]
}

// sideMark: which of its two sides t is, before its name; "": nothing on the
// other
func (m *model) sideMark(r *board.Row, t int) string {
	if _, ok := m.sideCount(r, t); !ok {
		return ""
	}
	if t == tabNews || t == tabNew || t == tabJobs {
		return gSideOn + " "
	}
	return gSideOff + " "
}

func tabOfKey(k string) int {
	for t, d := range tabKeys {
		if t != tabNews && t != tabNew && t != tabJobs && (k == d.digit || k == d.bepo) { // the Activity one's, the Code one's, the Agent one's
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
	if t == tabActivity && m.newsOf(r).any() {
		shown := m.detailShown() && talkTab(m.shownTab())
		if m.newsUp(r) != shown { // on it: the other one
			t = tabNews
		}
	} else if t == tabDiff && m.newOf(r) != nil {
		shown := m.detailShown() && codeTab(m.shownTab())
		if m.newUp(r) != shown { // on it: the other one
			t = tabNew
		}
	} else if t == tabAgent && m.jobsShown(r) {
		shown := m.detailShown() && agentSide(m.shownTab())
		if m.jobsUp(r) != shown {
			t = tabJobs
		}
	} else if !slices.Contains(m.tabOrder(r), t) {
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
