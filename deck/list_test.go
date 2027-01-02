package main

import (
	"deck/board"
	"deck/glyphs"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/theme"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// The cursor stays on its row; rows that changed are flagged.
func TestReload(t *testing.T) {
	m, _ := demoModel(t)
	key := "local:1"
	pickKey(t, m, key)
	rows, _ := demoRows(time.Now())
	var kept []*board.Row
	var ci, same *board.Row
	for _, r := range rows {
		switch r.Key {
		case "agent:1":
			continue
		case "pr:acme/api#4133": // its CI passes
			r.CI, ci = "SUCCESS", r
		case "pr:acme/web#981":
			same = r
		}
		kept = append(kept, r)
	}
	m.Update(boardMsg{rows: kept})
	if m.selected().Key != key {
		t.Fatalf("cursor moved to %s", m.selected().Key)
	}
	if !m.now.Before(m.flash[ci.Key]) || m.now.Before(m.flash[same.Key]) {
		t.Fatal("changed row not flagged")
	}
}

func TestWalkInShownOrder(t *testing.T) {
	m, _ := demoModel(t)
	var ranks [][2]int
	for i := range m.visible {
		m.cursor = i
		ranks = append(ranks, listRank(m.selected()))
	}
	for i := 1; i < len(ranks); i++ {
		if a, b := ranks[i-1], ranks[i]; b[0] < a[0] || b[0] == a[0] && b[1] < a[1] {
			t.Fatalf("sections out of order: %v", ranks)
		}
	}
}

// f on a pull request's other checkout: its agent there.
func TestFixChild(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "api-4")
	r := m.selected()
	r.Task, r.At, r.Agent, r.Session = "fix", "/c/api-4", "", ""
	press(m, "f")
	if got := s.last(s.ran); got != "agent-pr --send --in /c/api-4 fix acme/api 4127" {
		t.Fatalf("ran %q", got)
	}
}

// a pull request under its ticket, its checkout under it
func TestLinkTree(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 140, 60
	m.now = m.now.Truncate(2 * time.Second) // an even second: #4127 lit, not faint
	frame := screen(m)
	inOrder(t, frame, glyphs.BulletTie+" "+gTicketReview, "Invoice totals off by a cent (INV-12)", glyphs.LinkLast+glyphs.BulletBend+" ", "Round invoice totals",
		"  "+glyphs.LinkLast+glyphs.BulletEnd+"    api-4 — detached HEAD")
}

// p shows my Linear projects and my teams' boards, a section each: open
// tickets only, sub-issues under their parent, each with its labels' glyphs
// and whether it's assigned, to me in the accent, no name told. Others' are
// folded, as closed ones.
func TestProjectsView(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = splitMin-1, 60
	press(m, "g", "b")
	frame := screen(m)
	einv, credit, team := strings.Index(frame, gTicketStarted+" E-invoicing"), strings.Index(frame, gTicketTodo+" Credit notes"),
		strings.Index(frame, glyphs.Team+" Invoicing")
	if einv < 0 || credit < einv || team < credit || strings.Count(frame[credit:team], "\n") != 2 {
		t.Errorf("not my spaces, in order:\n%s", frame)
	}
	for _, r := range m.visible {
		if r.Group != board.Projects {
			t.Errorf("not a space's ticket: %s", r.Key)
		}
	}
	wantIn(t, frame, glyphs.LinkLast+glyphs.BulletEnd+" ", "Validate Factur-X", gProgress+" 1/2 "+glyphs.Assignee+" ", "2 done · 1 taken", "Invoicing · 1 taken")
	for _, r := range m.visible {
		if takenTicket(r) {
			t.Errorf("someone else's, listed: %s", r.Key)
		}
	}
	press(m, "z", "a")
	if frame := screen(m); !strings.Contains(frame, demoLabels.Glyphs["Bug"]+" "+glyphs.Assignee+" ") || strings.Contains(frame, glyphs.Assignee+" Bob") || strings.Contains(frame, glyphs.Assignee+" me") {
		t.Errorf("za: others' not shown:\n%s", frame)
	}
	press(m, "z", "a")
	if strings.Contains(frame, "Feature") || strings.Contains(frame, glyphs.Label) {
		t.Errorf("labels named in the rows:\n%s", frame)
	}
	if strings.Contains(frame, "dark-mode-toggle") || strings.Contains(frame, "Round invoice totals") {
		t.Errorf("branches, pull requests in the projects' view:\n%s", frame)
	}
	press(m, "g", "b")
	if m.mode != stagesMode || !shown(m, "Inbox") || m.selected().Group == board.Projects {
		t.Errorf("p again: not the stages'")
	}
	press(m, " ", "g", "b")
	if m.mode != projectsMode {
		t.Errorf("p from the agents': not the projects'")
	}
}

// p keeps the row in focus where one stands for it: a ticket's own row in
// the other view; from a pull request, its ticket, else the one Linear
// attaches to it; none, the cursor stays.
func TestSwitchKeepsRow(t *testing.T) {
	m, _ := demoModel(t)
	pr := &board.Row{Key: "pr:o/api#1", Group: board.Iterate, Repo: "o/api", Number: 1, Title: "PR 1"}
	checkout := &board.Row{Key: "place:9", Group: board.Iterate, Child: true, Parent: pr, Title: "its checkout"}
	under := &board.Row{Key: "linear:X-1", Group: board.Iterate, Child: true, Parent: pr, Ticket: &board.Ticket{ID: "X-1"}}
	merged := &board.Row{Key: "pr:o/api#2", Group: board.Shipping, Repo: "o/api", Number: 2, Title: "PR 2"}
	alone := &board.Row{Key: "linear:X-2", Group: board.Plan, Ticket: &board.Ticket{ID: "X-2", PRs: map[string]string{"o/api#2": "MERGED"}}}
	other := &board.Row{Key: "pr:o/api#3", Group: board.Review, Repo: "o/api", Number: 3, Title: "PR 3"}
	space := func(id string) *board.Row {
		return &board.Row{Key: "space:" + id, Group: board.Projects, Ticket: &board.Ticket{ID: id}, Space: "project:p1"}
	}
	m.setRows([]*board.Row{alone, pr, checkout, under, merged, other, space("X-0"), space("X-1"), space("X-2")}, m.status, false)
	for _, c := range []struct{ from, there, back string }{
		{"linear:X-1", "space:X-1", "linear:X-1"},
		{"pr:o/api#1", "space:X-1", "linear:X-1"},
		{"place:9", "space:X-1", "linear:X-1"},
		{"pr:o/api#2", "space:X-2", "linear:X-2"},
	} {
		if m.mode == projectsMode {
			press(m, "g", "b")
		}
		pickKey(t, m, c.from)
		press(m, "g", "b")
		if got := m.selected().Key; got != c.there {
			t.Errorf("b from %s: on %s, want %s", c.from, got, c.there)
		}
		press(m, "g", "b")
		if got := m.selected().Key; got != c.back {
			t.Errorf("b back from %s: on %s, want %s", c.there, got, c.back)
		}
	}
	pickKey(t, m, "pr:o/api#3")
	at := m.cursor
	press(m, "g", "b")
	if m.mode != projectsMode || m.cursor != min(at, len(m.visible)-1) {
		t.Errorf("no ticket: cursor %d, was %d", m.cursor, at)
	}
}

// Cut, not wrapped: wrapped, it pushed the view past the terminal's height.
func TestLongSectionName(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "g", "b")
	for i := range m.status.Spaces {
		m.status.Spaces[i].Name = strings.Repeat("A very long project name ", 6)
	}
	m.width, m.height = 90, 30
	lines := strings.Split(m.View(), "\n")
	if len(lines) != m.height {
		t.Errorf("%d lines, the terminal %d high", len(lines), m.height)
	}
	fitsWidth(t, lines, m.width)
}

// A project I'm no member of: its section there, its tickets folded (za),
// typed for or not; but mine there, or it pinned, or on duty for it
func TestProjectsNotMine(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = splitMin-1, 60
	i := slices.IndexFunc(m.status.Spaces, func(s board.Space) bool { return s.Name == "E-invoicing" })
	s := &m.status.Spaces[i]
	s.Others = true
	press(m, "g", "b")
	listed := func() bool {
		return slices.ContainsFunc(m.visible, func(r *board.Row) bool { return r.Space == s.Key && r.Head == nil && !ticketOf(r, "me") })
	}
	section := func() string {
		_, after, _ := strings.Cut(ansi.Strip(m.viewList(m.width)), "E-invoicing ·")
		before, _, _ := strings.Cut(after, "Credit notes")
		return before
	}
	if got := section(); listed() || !strings.Contains(got, "2 open · 2 done · 1 taken") {
		t.Errorf("not folded:\n%s", got)
	}
	m.filter.SetValue("schematron")
	m.refilter()
	if got := section(); listed() || !strings.Contains(got, "1 open") {
		t.Errorf("filtered:\n%s", got)
	}
	m.filter.SetValue("")
	press(m, "z", "a")
	if view := m.viewList(m.width); !listed() || strings.Contains(view, "1 taken") {
		t.Errorf("za: not shown:\n%s", view)
	}
	press(m, "z", "a")
	for _, asked := range []*bool{&s.Pinned, &s.Duty} {
		*asked = true
		m.refilter()
		if got := section(); !listed() || strings.Contains(got, " open ·") {
			t.Errorf("pinned, on duty: folded:\n%s", got)
		}
		*asked = false
	}
}

// A closed ticket under an open pull request is listed, done ones hidden or
// not; under a merged one, hidden
func TestClosedTicketUnderOpen(t *testing.T) {
	m, _ := demoModel(t)
	i := slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == "linear:INV-12" })
	r := m.rows[i]
	if r.Parent == nil || r.Parent.Number == 0 {
		t.Fatalf("the demo: INV-12 under a pull request, not %+v", r.Parent)
	}
	r.Ticket.Type, r.Ticket.State = "completed", "Done"
	m.list(false)
	if m.showDone || !m.shows(r) {
		t.Error("under an open one: not listed")
	}
	r.Parent.Stage = board.StDeployed
	m.list(false)
	if m.shows(r) {
		t.Error("under a deployed one: listed")
	}
}

// A review under way (an agent on it, drafts in my pending review) goes on
// the bench, its children with it; a Sentry issue with an agent too
func TestSectionOf(t *testing.T) {
	review := &board.Row{Group: board.Review}
	working := &board.Row{Group: board.Review, Agent: "running"}
	drafted := &board.Row{Group: board.Review, Drafts: 2}
	child := &board.Row{Group: board.Review, Child: true, Parent: working}
	taken := &board.Row{Group: board.Errors, Bench: true}
	issue, ticket, mine := &board.Row{Group: board.Errors}, &board.Row{Group: board.Plan}, &board.Row{Group: board.Mine}
	for _, c := range []struct {
		name string
		r    *board.Row
		want board.Group
	}{
		{"review", review, board.Plan}, {"agent on it", working, board.Mine}, {"drafts", drafted, board.Mine},
		{"its child", child, board.Mine}, {"issue", issue, board.Plan}, {"agent on an issue", taken, board.Mine}, {"ticket", ticket, board.Plan}, {"mine", mine, board.Mine},
	} {
		if got := sectionOf(c.r); got != c.want {
			t.Errorf("%s: in %v, not %v", c.name, got, c.want)
		}
	}
	before := func(a, b *board.Row) bool {
		ra, rb := listRank(a), listRank(b)
		return ra[0] < rb[0] || ra[0] == rb[0] && ra[1] < rb[1]
	}
	if !before(issue, ticket) || !before(ticket, review) || !before(mine, taken) || !before(taken, working) {
		t.Errorf("out of order: issue %v, ticket %v, review %v; mine %v, issue taken %v, working %v",
			listRank(issue), listRank(ticket), listRank(review), listRank(mine), listRank(taken), listRank(working))
	}
}

// Mine, in my projects' view: listed, alone, in a project not mine too, its
// glyph lit, someone else's dimmed; no one's told too
func TestProjectsMine(t *testing.T) {
	colorsOn(t, termenv.ANSI)
	m, _ := demoModel(t)
	for i := range m.status.Spaces {
		m.status.Spaces[i].Others = true
	}
	press(m, "g", "b")
	at := m.visibleAt("space:INV-28")
	if at < 0 || m.inkOf(m.visible[at]).faint {
		t.Fatalf("mine: at %d", at)
	}
	press(m, "z", "a")
	mark := func(key string) string { return m.marks(m.visible[pickKey(t, m, key)], false, m.pulsing, 0) }
	if mine := theme.Accent.Render(glyphs.Assignee + " "); !strings.Contains(mark("space:INV-28"), mine) || strings.Contains(mark("space:INV-33"), mine) || !strings.Contains(mark("space:INV-29"), glyphs.Unassigned) {
		t.Errorf("%q, %q", mark("space:INV-28"), mark("space:INV-33"))
	}
}

// Whose each ticket is, mine too: in a column, whatever else its row tells,
// in the stages' view as in the projects'
func TestWhoseColumn(t *testing.T) {
	m, _ := demoModel(t)
	check := func(view string) {
		mine := 0
		for _, r := range m.visible {
			if r.Ticket == nil {
				continue
			}
			want := glyphs.Assignee
			switch r.Ticket.Assignee {
			case "":
				want = glyphs.Unassigned
			case "me":
				mine++
			}
			r.Ticket.Due = m.now.Add(time.Duration(len(r.Title)) * time.Hour)
			if got := strings.TrimSpace(ansi.Strip(m.marks(r, false, m.pulsing, 0))); !strings.HasSuffix(got, want) {
				t.Errorf("%s, %s: %q", view, r.Key, got)
			}
		}
		if mine == 0 {
			t.Errorf("%s: none of mine", view)
		}
	}
	check("stages")
	press(m, "g", "b", "z", "a")
	check("projects")
}
