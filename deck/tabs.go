package main

import (
	"cmp"
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/ui"
	"slices"
)

const (
	tabAgent = iota
	tabJobs  // what its agent runs in the background: in the Agent tab's place, $ going from one to the other
	tabMain  // what the row is: a pull request's checks and description, a ticket's, an issue's
	tabActivity
	tabDiff // a pull request's, the work checked out (local, a ticket's, an issue's)
	_       // Pending and Uncommitted once: kept on disk by number
	_
	tabNews // of the Activity tab, what's to read: in its place, 2 going from one to the other
	tabNew  // of the Code tab, what's new: in its place, 3 going from one to the other
	tabCount
)

var tabNames = [tabCount]string{"Agent", "Jobs", "Overview", "Activity", "Code", "", "", "News", "Unseen"}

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
var tabKeys = map[int]ui.PickDigitKey{
	tabMain:     {Digit: ui.PickDigits[0].Digit, Bepo: ui.PickDigits[0].Bepo, Glyph: glyphs.Count(1)},
	tabActivity: {Digit: ui.PickDigits[1].Digit, Bepo: ui.PickDigits[1].Bepo, Glyph: glyphs.Count(2)},
	tabDiff:     {Digit: ui.PickDigits[2].Digit, Bepo: ui.PickDigits[2].Bepo, Glyph: glyphs.Count(3)},
	tabNew:      {Digit: ui.PickDigits[2].Digit, Bepo: ui.PickDigits[2].Bepo, Glyph: glyphs.Count(3)},
	tabNews:     {Digit: ui.PickDigits[1].Digit, Bepo: ui.PickDigits[1].Bepo, Glyph: glyphs.Count(2)},
	tabAgent:    {Digit: "$", Bepo: "$", Glyph: gDollar},
	tabJobs:     {Digit: "$", Bepo: "$", Glyph: gDollar},
}

// pillName: t's, the same on both its sides: its side pill tells them apart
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

func tabOfKey(k string) int {
	for t, d := range tabKeys {
		if t != tabNews && t != tabNew && t != tabJobs && (k == d.Digit || k == d.Bepo) { // the Activity one's, the Code one's, the Agent one's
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

// tabBar: its tabs' pills, their spots noted
func (m *model) tabBar(build func(keys bool) []string, tabs []int, on, width int) []string {
	sides := map[int]string{}
	for _, t := range tabs {
		if count, ok := m.sideCount(m.selected(), t); ok {
			sides[t] = count
		}
	}
	pills, spots := ui.PillBar(build, tabs, sides, on, newSide(on), width)
	m.tabSpots = spots
	return pills
}

// tabPill: keys: its key told
func tabPill(tab int, name string, on, keys bool) string {
	key := ""
	if keys {
		key = tabKeys[tab].Glyph
	}
	return ui.Pill(key, name, on)
}

// newSide: whether t is the side of a tab its side pill is for: what's new,
// unseen, or the jobs
func newSide(t int) bool { return t == tabNews || t == tabNew || t == tabJobs }

// sideCount: what the side pill of t's tab counts, the same from both its
// sides; ok false: none, nothing there. 0: something it doesn't count (jobs all
// over, still listed; my drafts alone)
func (m *model) sideCount(r *board.Row, t int) (count string, ok bool) {
	if r == nil {
		return "", false
	}
	switch {
	case talkTab(t):
		n := m.newsOf(r)
		count, ok = ui.PillCount(n.count()), n.any()
	case codeTab(t):
		count, ok = m.codeCount(r, tabNew), m.newOf(r) != nil
	case agentSide(t):
		count, ok = m.jobsCount(r), m.jobsShown(r)
	}
	if !ok {
		return "", false
	}
	return count, true
}

// talkCount: the Activity tab's: a ticket's comments, a pull request's open
// threads
func (m *model) talkCount(r *board.Row) string {
	if r.Ticket != nil {
		if d := m.tickets[r.Ticket.ID]; d != nil && d.has() {
			return ui.PillCount(len(d.Comments))
		}
		return ""
	}
	if d := m.details[detailKey(r)]; d != nil && (d.has() || d.Checks != nil) {
		return ui.PillCount(unresolved(d.Threads))
	}
	return ""
}

func unresolved(threads []pullrequest.Thread) int {
	return count(threads, func(t pullrequest.Thread) bool { return !t.Resolved && !t.Draft })
}

// drafts: the comments in my pending review, the threads it starts and the
// replies to others'
func drafts(threads []pullrequest.Thread) int {
	n := 0
	for _, t := range threads {
		n += ui.B2i(t.Draft)
		for _, c := range t.Comments {
			n += ui.B2i(c.Draft)
		}
	}
	return n
}

func (m *model) setTab(t int) {
	m.tab = (t + tabCount) % tabCount
	m.scroll = 0
	if r := m.selected(); r != nil {
		m.tabRow = r.Key
		switch m.tab {
		case tabActivity:
			m.overNews = r.Key
		case tabNews:
			m.overNews = ""
		case tabDiff:
			m.overNew = r.Key
		case tabNew:
			m.overNew = ""
		case tabJobs:
			m.overAgent = r.Key
		case tabAgent:
			m.overAgent = ""
		}
	}
}

func (m *model) stepTab(d int) {
	order := m.tabOrder(m.selected())
	if len(order) == 0 {
		return
	}
	at := max(slices.Index(order, m.shownTab()), 0)
	m.setTab(order[(at+d+len(order))%len(order)])
}

// noPR: r a row with no pull request (local work, its branch not pushed),
// not a Sentry issue's, a ticket's nor a space's: no Overview tab, no Activity tab
func noPR(r *board.Row) bool {
	return r != nil && r.Issue == nil && r.Ticket == nil && r.Head == nil && detailKey(r) == ""
}

// agentTabShown: whether r's Agent tab has anything to show: its agent's
// transcript, or why one wasn't started
func (m *model) agentTabShown(r *board.Row) bool {
	return r != nil && (r.Session != "" || m.eggFor(r) != noEgg || m.checkAlone(r))
}

// shownTab: the tab shown: the one chosen on the row, while it has it; else
// where the row lands (-1: none). A Code or Unseen tab chosen before its diff is
// fetched lands meanwhile; the choice kept till it's there
func (m *model) shownTab() int {
	r := m.selected()
	if r == nil {
		return m.tab
	}
	early := m.tab == tabDiff && workDiff(r) && m.wholeOf(r) == nil && !m.codeShown(r) ||
		m.tab == tabJobs && r.Session != "" && !m.crewRead(r.Session)
	if m.tabRow == r.Key && early {
		return m.landTab(r)
	}
	order := m.tabOrder(r)
	if m.tabRow == r.Key && m.tab == tabNew && !slices.Contains(order, tabNew) {
		if key, d := m.seeing(r); d == nil && key != "" && slices.Contains(order, tabDiff) { // chosen early: all of it meanwhile
			return tabDiff
		}
		m.tab = tabDiff // all seen
	}
	if m.tabRow == r.Key && m.tab == tabNews && !slices.Contains(order, tabNews) {
		m.tab = tabActivity // all read
	}
	if m.tabRow != r.Key {
		m.overNews, m.overAgent, m.overNew = "", "", ""
	}
	if m.tabRow != r.Key || !slices.Contains(order, m.tab) {
		m.tab, m.tabRow, m.early = m.landTab(r), r.Key, 0
	}
	m.settleSide(r)
	return m.tab
}
