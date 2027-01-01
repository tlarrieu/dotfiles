package main

import (
	"deck/board"
	"deck/glyphs"
	"strings"
	"testing"
	"time"
)

// A key for an agent, on a ticket's second row: its agent's, not one more. Its
// own row gone, the second one's selection goes to the one left
func TestTwin(t *testing.T) {
	m, _ := demoModel(t)
	own := &board.Row{Key: "linear:X-1", Group: board.Mine, Ticket: &board.Ticket{ID: "X-1"}, Title: "own", Agent: "running", Session: "s9"}
	pr := &board.Row{Key: "pr:1", Group: board.Iterate, Repo: "acme/api", Number: 1, Title: "first"}
	twin := &board.Row{Key: board.TwinKey("X-1"), Group: board.Iterate, Ticket: own.Ticket, Title: "own", Child: true, Parent: pr, Twin: own}
	m.rows = []*board.Row{own, pr, twin}
	m.refilter()
	m.cursor = 2
	m.action("f", twin)
	if m.ask != nil || !strings.Contains(m.note, "on it already") {
		t.Errorf("f: %q, asked %+v", m.note, m.ask)
	}
	if p, ok := m.action("i", twin)().(promptPlan); !ok || p.session != "s9" {
		t.Errorf("i: %+v", p)
	}
	left := &board.Row{Key: own.Key, Group: board.Iterate, Ticket: own.Ticket, Title: "own", Child: true, Parent: pr}
	m.rows = []*board.Row{pr, left}
	m.relist()
	if r := m.selected(); r != left {
		t.Errorf("selected: %+v", r)
	}
}

// A ticket's rows: marked the same, told as seen or acknowledged together
func TestTwinMarks(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 50)
	ticket := func() *board.Ticket { return &board.Ticket{ID: "X-1"} }
	own := &board.Row{Key: "linear:X-1", Group: board.Mine, Ticket: ticket(), Title: "own", Agent: "done", Session: "s9",
		Ahead: 2, Mention: "c9", Since: m.now}
	pr := &board.Row{Key: "pr:1", Group: board.Iterate, Repo: "acme/api", Number: 1, Title: "first"}
	twin := &board.Row{Key: board.TwinKey("X-1"), Group: board.Iterate, Ticket: ticket(), Title: "own", Child: true, Parent: pr, Twin: own,
		Mention: "c9", Since: m.now}
	m.rows = []*board.Row{own, twin, pr}
	m.refilter()
	m.seen[own.Key] = seenMark{m.now.Add(-time.Hour), "100"}
	same := func(when string, has ...string) {
		t.Helper()
		a, b := m.marks(own, false, plainly, 0), m.marks(twin, false, plainly, 0)
		if a != b {
			t.Errorf("%s: %q, its other row %q", when, a, b)
		}
		for _, glyph := range has {
			if !strings.Contains(b, glyph) {
				t.Errorf("%s: no %q in %q", when, glyph, b)
			}
		}
	}
	m.cursor = 2
	m.look()
	same("new", glyphs.Mention, glyphs.Unpushed, gUnseen, agentFaces["done"].glyph)

	m.cursor = 1
	m.look()
	if same("looked at", gUnseen); !m.unseen(own) {
		t.Error("looked at: seen")
	}

	press(m, " ")
	if same("space"); m.unseen(own) {
		t.Error("seen on its other row, new still")
	}

	press(m, " ")
	if same("acknowledged", glyphs.Mention); own.Asks() || twin.Asks() {
		t.Error("acknowledged on its other row, asking still")
	}
}

// dots: a tree's, for tests to read: ○ with rows under it
var dots = strings.NewReplacer(glyphs.BulletTie, "○", glyphs.BulletBend, "○", glyphs.BulletEnd, "●", glyphs.Bullet, ".")

// Pull requests sharing a ticket: one tree, their own children in from them
func TestJoinDrawn(t *testing.T) {
	m, _ := demoModel(t)
	pr := func(key, title string, n int) *board.Row {
		return &board.Row{Key: key, Group: board.Iterate, Repo: "acme/api", Number: n, Title: title, Search: title}
	}
	one, two, other := pr("pr:1", "first", 1), pr("pr:2", "second", 2), pr("pr:3", "other", 3)
	one.Joined, two.Joined, one.Shares, two.Shares = one, one, true, true
	under := func(p *board.Row, key string) *board.Row {
		return &board.Row{Key: key, Group: board.Iterate, Child: true, Parent: p, Title: key, Search: key}
	}
	tree1, tree2, ticket, sub := under(one, "wt1"), under(two, "wt2"), under(one, "ticket"), (*board.Row)(nil)
	ticket.Ticket = &board.Ticket{ID: "X-1"}
	sub = under(ticket, "sub")
	sub.Ticket = &board.Ticket{ID: "X-2"}
	also := under(one, "also")
	also.Ticket = &board.Ticket{ID: "X-3"}
	marks := func(filter string, rows ...*board.Row) string {
		m.rows = rows
		m.filter.SetValue(filter)
		m.refilter()
		var out []string
		for _, r := range m.visible {
			branch, dot := m.treeMark(r)
			out = append(out, dots.Replace(branch+dot)+r.Key)
		}
		return strings.Join(out, "\n")
	}
	for name, c := range map[string]struct{ got, want string }{
		"a ticket":       {marks("", ticket, sub, one, tree1, two, tree2, other), "○ticket\n├─●sub\n├─○pr:1\n│ ╰─●wt1\n╰─○pr:2\n  ╰─●wt2\n.pr:3"},
		"several":        {marks("", ticket, sub, also, one, tree1, two, other), "╭─○ticket\n│ ╰─●sub\n├─●also\n├─○pr:1\n│ ╰─●wt1\n╰─●pr:2\n.pr:3"},
		"the ticket's":   {marks("ticket", ticket, one, two), "○ticket\n╰─●pr:1"},
		"one, no ticket": {marks("second", ticket, one, two), ".pr:2"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, c.got, c.want)
		}
	}
}

// A stacked pull request: under the one it's on, a mark telling which when
// it can't be
func TestStackDrawn(t *testing.T) {
	m, _ := demoModel(t)
	pr := func(key, title string, n int) *board.Row {
		return &board.Row{Key: key, Group: board.Iterate, Repo: "acme/api", Number: n, Title: title, Search: title}
	}
	base, top, last := pr("pr:1", "base", 1), pr("pr:2", "top", 2), pr("pr:3", "last", 3)
	ticket := &board.Row{Key: "ticket", Group: board.Iterate, Child: true, Parent: base, Title: "ticket", Search: "ticket", Ticket: &board.Ticket{ID: "X-1"}}
	base.Joined, top.Joined, last.Joined = base, base, base
	base.Shares, top.Shares, last.Shares = true, true, true
	top.Base, top.On = "b1", base
	draw := func(filter string) string {
		m.rows = []*board.Row{ticket, base, top, last}
		m.filter.SetValue(filter)
		m.refilter()
		var out []string
		for _, r := range m.visible {
			branch, dot := m.treeMark(r)
			out = append(out, dots.Replace(branch+dot)+r.Key+m.baseMark(r))
		}
		return strings.Join(out, "\n")
	}
	if got, want := draw(""), "○ticket\n├─○pr:1\n│ ╰─●pr:2\n╰─●pr:3"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got, want := draw("top"), ".pr:2"+glyphs.Stack+" #1 "; got != want {
		t.Errorf("alone: %q, want %q", got, want)
	}
	if head := strings.Join(m.titleHead(top, 100), "\n"); !strings.Contains(head, "on #1") {
		t.Errorf("its head: %s", head)
	}
	top.On = nil
	if head := strings.Join(m.titleHead(top, 100), "\n"); !strings.Contains(head, "on b1") {
		t.Errorf("its head, the other not listed: %s", head)
	}
}

// Stacked, with tickets of their own: those between the two; held where it no
// longer belongs, a pull request's still over it
func TestStackTicketsDrawn(t *testing.T) {
	m, _ := demoModel(t)
	pr := func(key string, n int) *board.Row {
		r := &board.Row{Key: key, Group: board.Iterate, Repo: "acme/api", Number: n, Title: key, Search: key}
		r.Joined = r
		return r
	}
	ticket := func(key string, p *board.Row) *board.Row {
		return &board.Row{Key: key, Group: p.Group, Child: true, Parent: p, Title: key, Search: key, Ticket: &board.Ticket{ID: key}}
	}
	base, top := pr("pr:1", 1), pr("pr:2", 2)
	top.Base, top.On = "b1", base
	a, b, c := ticket("A", base), ticket("B", top), ticket("C", top)
	drawn := func() string {
		var out []string
		for _, r := range m.visible {
			branch, dot := m.treeMark(r)
			out = append(out, dots.Replace(branch+dot)+r.Key)
		}
		return strings.Join(out, "\n")
	}
	for want, rows := range map[string][]*board.Row{
		"○A\n╰─○pr:1\n  ╰─○B\n    ╰─●pr:2":         {a, base, b, top},
		"○A\n╰─○pr:1\n  ├─●B\n  ╰─○C\n    ╰─●pr:2": {a, base, b, c, top},
		"○pr:1\n╰─○B\n  ╰─●pr:2":                   {base, b, top},
	} {
		m.rows = rows
		m.refilter()
		if got := drawn(); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	}

	m.rows = []*board.Row{a, base}
	m.refilter()
	pickKey(t, m, "pr:1")
	moved := pr("pr:1", 1)
	moved.Group = board.Mine
	m.rows = []*board.Row{ticket("A", moved), moved}
	m.relist()
	if got := drawn(); m.held == nil || !m.held.stray || got != "○A\n╰─●pr:1" || m.selected() != moved {
		t.Errorf("held: %+v\n%s", m.held, got)
	}
}

// Its ticket's agent in a pull request's checkout: f and i there are for one
// of its own, p for that agent, the changes being its; they're told there
func TestLead(t *testing.T) {
	m, s := demoModel(t)
	dir := t.TempDir()
	pr := &board.Row{Key: "pr:1", Group: board.Iterate, Repo: "acme/api", Number: 1, Title: "first", Task: "fix", Dir: dir, At: dir, Changed: 2}
	ticket := &board.Row{Key: "linear:X-1", Group: board.Iterate, Ticket: &board.Ticket{ID: "X-1"}, Title: "own", Project: "X-1",
		Agent: "running", Session: "s9", Dir: dir, Child: true, Parent: pr}
	pr.Lead = ticket
	m.rows = []*board.Row{ticket, pr}
	m.refilter()
	m.cursor = 1
	if p, ok := m.action("i", pr)().(promptPlan); !ok || p.session != "" {
		t.Errorf("i: %+v", p)
	}
	s.replies["pr_agent"] = "s10"
	if p, ok := m.action("i", pr)().(promptPlan); !ok || p.session != "s10" {
		t.Errorf("i, one of its own there: %+v", p)
	}
	if m.action("x", pr); m.confirm != nil {
		t.Error("x: closing its ticket's agent")
	}
	drain(m, m.pushFor(pr)) // nothing there to check
	if got := s.last(s.ran); got != "agent-pr --in "+dir+" push acme/api 1" || len(m.spawns) != 0 {
		t.Errorf("p: %s, on their way %v", got, m.spawns)
	}
	m.action("f", pr)
	if got := s.last(s.ran); got != "agent-pr --send fix acme/api 1" || len(m.spawns) != 1 {
		t.Errorf("f: %s, on their way %v", got, m.spawns)
	}
	if at := m.agentDirs(); len(at) != 1 || at[pr] != dir {
		t.Errorf("its changes told on: %v", at)
	}
}

// A review's ticket, its sub-issue under it: all on the Bench once an agent is
// on that review
func TestSubIssueFollows(t *testing.T) {
	m, _ := demoModel(t)
	review := &board.Row{Key: "pr:1", Group: board.Review, Repo: "acme/api", Number: 1, Title: "open"}
	review.Joined = review
	under := func(p *board.Row, id string) *board.Row {
		return &board.Row{Key: "linear:" + id, Group: board.Review, Child: true, Parent: p, Title: id, Ticket: &board.Ticket{ID: id, Type: "started"}}
	}
	ticket := under(review, "X-1")
	sub := under(ticket, "X-2")
	m.rows = []*board.Row{ticket, sub, review, {Key: "pr:3", Group: board.Review, Repo: "acme/api", Number: 3, Title: "other"}}
	for agent, want := range map[string]board.Group{"": board.Plan, "running": board.Mine} {
		review.Agent = agent
		m.refilter()
		for _, r := range []*board.Row{review, ticket, sub} {
			if got := sectionOf(r); got != want {
				t.Errorf("agent %q: %s in %s, want %s", agent, r.Key, groupNames[got], groupNames[want])
			}
		}
		if at := m.visibleAt(sub.Key); at < 1 || m.visible[at-1] != ticket {
			t.Errorf("agent %q: not right after its ticket", agent)
		}
	}
}

// A done ticket on the Bench with a review, its merged pull requests under its
// other row in the inbox: archived from there, or with the ticket
func TestTwinAlone(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 50)
	ticket := &board.Ticket{ID: "X-1", Type: "completed"}
	review := &board.Row{Key: "pr:1", Group: board.Review, Repo: "acme/api", Number: 1, Title: "open", Agent: "running", Session: "s9"}
	review.Joined = review
	own := &board.Row{Key: "linear:X-1", Group: board.Review, Child: true, Parent: review, Title: "ticket", Ticket: ticket}
	twin := &board.Row{Key: board.TwinKey("X-1") + ":reviews", Group: board.Review, Title: "ticket", Ticket: ticket, Twin: own}
	merged := func(n int) *board.Row {
		return &board.Row{Key: "pr:acme/api#" + itoa(n), Group: board.Review, Child: true, Parent: twin, Repo: "acme/api", Number: n, Title: "merged", Review: "MERGED"}
	}
	m.rows = []*board.Row{own, review, twin, merged(2), merged(3)}
	keys := func() string {
		var out []string
		for _, r := range m.visible {
			branch, dot := m.treeMark(r)
			out = append(out, dots.Replace(branch+dot)+r.Key)
		}
		return strings.Join(out, "\n")
	}
	inbox, bench := "○prs:X-1:reviews\n├─●pr:acme/api#2\n╰─●pr:acme/api#3", "○linear:X-1\n╰─●pr:1"
	check := func(when, want string) {
		t.Helper()
		if got := keys(); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", when, got, want)
		}
	}
	m.refilter()
	check("listed", inbox+"\n"+bench)

	pickKey(t, m, twin.Key)
	press(m, "e")
	check("archived", bench)
	press(m, "g", "e")
	check("in the archive", inbox)
	press(m, "e")
	press(m, "g", "e")
	check("back", inbox+"\n"+bench)

	pickKey(t, m, "pr:acme/api#2")
	press(m, "e")
	check("one archived", "○prs:X-1:reviews\n╰─●pr:acme/api#3\n"+bench)
	clear(m.archived)

	review.Agent, review.Session, review.Drafts = "", "", 1 // on the Bench for its drafts
	m.refilter()
	pickKey(t, m, own.Key)
	press(m, "e")
	check("the ticket archived", "")
	press(m, "g", "e")
	if len(m.visible) != 5 {
		t.Errorf("the ticket's, in the archive:\n%s", keys())
	}
}
