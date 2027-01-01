package main

import (
	"cmp"
	"deck/board"
	"deck/diff"
	"deck/glyphs"
	"deck/pullrequest"
	"slices"
	"strings"
	"testing"
)

func TestTabOrder(t *testing.T) {
	m, _ := demoModel(t)
	const (
		A   = tabAgent
		C   = tabMain
		D   = tabActivity
		Co  = tabDiff
		New = tabNew
		N   = tabNews
	)
	pr := func(g board.Group, n int) *board.Row {
		return &board.Row{Key: "pr:o/r#" + string(rune('0'+n)), Group: g, Repo: "o/r", Number: n}
	}
	waiting := &detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{Author: "bob"}}}}
	answered := &detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{Author: "bob", Comments: []pullrequest.Comment{{Mine: true}}}}}}
	reviewing := &detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{Mine: true, Comments: []pullrequest.Comment{{Author: "bob"}}}}}}
	check := func(name string, r *board.Row, want []int, land int) {
		t.Helper()
		if got := m.tabPriority(r); !slices.Equal(got, want) {
			t.Errorf("%s: tabs %v, want %v", name, got, want)
		}
		if got := m.tabOrder(r); !slices.Equal(got, slices.SortedFunc(slices.Values(want), func(a, b int) int { return cmp.Compare(tabPlace(a), tabPlace(b)) })) {
			t.Errorf("%s: shown %v, not in their order", name, got)
		}
		if got := m.landTab(r); got != land {
			t.Errorf("%s: lands on %d, want %d", name, got, land)
		}
	}

	// News first when something waits on me, its checks not failing.
	mine := pr(board.Iterate, 1)
	check("mine", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = waiting
	check("mine, a thread waiting", mine, []int{N, C, Co}, N)
	mine.Reasons = []string{"conflict"}
	check("mine, a conflict, a thread waiting", mine, []int{C, N, Co}, C)
	m.details[detailKey(mine)] = answered
	mine.Reasons = []string{"feedback"}
	check("mine, answered", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = &detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{Mine: true}, {Author: "dave"}}}}
	check("mine, a comment past my last", mine, []int{D, C, Co}, D)
	m.details[detailKey(mine)] = &detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{Author: "dave", Acked: true}}}}
	check("mine, a comment acknowledged", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = &detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{Author: "bob", Resolved: true}}}}
	check("mine, a thread resolved", mine, []int{C, D, Co}, C)

	mine.Session, mine.Agent = "1", "running"
	check("mine, its agent at work", mine, []int{A, C, D, Co}, A)
	mine.Agent = "done"
	mine.SetLevel(board.Done)
	check("mine, its agent done", mine, []int{A, C, D, Co}, A)
	mine.Session, mine.Agent = "", ""
	mine.SetLevel(board.None)

	ship := pr(board.Shipping, 2)
	ship.Reasons = []string{"queue"}
	m.details[detailKey(ship)] = waiting
	check("shipping, its queue failing", ship, []int{C, N, Co}, C)

	rev := pr(board.Review, 3)
	check("a review", rev, []int{C, D, Co}, C)
	m.details[detailKey(rev)] = waiting
	check("a review, others' thread", rev, []int{N, C, Co}, N)
	m.details[detailKey(rev)] = reviewing
	check("a review, mine answered", rev, []int{N, C, Co}, N)
	m.details[detailKey(rev)] = &detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{Author: "dave"}}}}
	check("a review, a comment", rev, []int{C, D, Co}, C)

	bot := pr(board.Review, 4)
	bot.Bot = true
	check("a bot's", bot, []int{C, Co, D}, C)

	child := &board.Row{Key: "work:x", Child: true, Parent: mine}
	check("a checkout of mine", child, []int{C, D, Co}, C)

	tk := &board.Row{Key: "linear:T-1", Ticket: &board.Ticket{ID: "T-1"}}
	check("a ticket", tk, []int{C, D}, C)
	asked := ticketComment{ID: "c1"}
	answer := ticketComment{ID: "c2", ParentID: "c1", Mine: true, CreatedAt: asked.CreatedAt.Add(1)}
	m.tickets["T-1"] = &ticketDetail{fetched: fetched{static: true}, Comments: []ticketComment{asked}}
	check("someone's ticket, a comment", tk, []int{C, D}, C)
	tk.Ticket.Assignee = "me"
	check("a ticket, a comment waiting", tk, []int{N, C}, N)
	m.tickets["T-1"] = &ticketDetail{fetched: fetched{static: true}, Comments: []ticketComment{asked, answer}}
	check("a ticket, answered", tk, []int{C, D}, C)
	now := asked.CreatedAt
	asked.ResolvedAt = &now
	m.tickets["T-1"] = &ticketDetail{fetched: fetched{static: true}, Comments: []ticketComment{asked}}
	check("a ticket, resolved", tk, []int{C, D}, C)
	tk.Session = "1"
	check("a ticket, its agent at work", tk, []int{A, C, D}, A)
	tk.SetLevel(board.Blocked)
	check("a ticket, its agent asking", tk, []int{A, C, D}, A)

	is := &board.Row{Key: "sentry:1", Issue: &board.Issue{ID: "1"}}
	check("an issue", is, []int{C}, C)

	dir := t.TempDir()
	work := &board.Row{Key: "work:" + dir, Dir: dir, Session: "1", Agent: "running"}
	check("local work, its code to come", work, []int{A, Co}, A)
	m.diffs = map[string]*rowDiff{diffKey(work): {Diff: diff.Diff{Files: []diff.File{{}}}}}
	check("local work, changes", work, []int{A, Co}, A)
	m.diffs[workKey(dir)].fresh = &rowDiff{Diff: diff.Diff{Files: []diff.File{{}}}}
	check("local work, some new", work, []int{A, New}, A)
	m.diffs[workKey(dir)].fresh = nil
	work.Session, work.Agent = "", ""
	check("local work, no agent", work, []int{Co}, Co)
	check("nothing", &board.Row{Key: "x"}, nil, -1)
}

// A row lands on its first tab; a tab chosen holds as the row changes, until
// moved off and back.
func TestTabLanding(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4120")
	if m.shownTab() != tabMain {
		t.Fatalf("a review: landed on %d", m.shownTab())
	}
	at := pickKey(t, m, "pr:acme/api#4127")
	if m.shownTab() != tabAgent {
		t.Fatalf("mine: landed on %d", m.shownTab())
	}
	showTab(m, tabActivity)
	r := m.selected()
	r.Reasons = nil
	m.details[detailKey(r)].Comments = nil
	if m.shownTab() != tabActivity {
		t.Fatalf("changed under me: tab %d", m.shownTab())
	}
	press(m, "j", "k")
	if m.cursor != at || m.shownTab() != tabAgent {
		t.Errorf("back on it: tab %d, want its Agent tab, first", m.shownTab())
	}
	// Its details coming once landed: no jump.
	delete(m.details, detailKey(r))
	press(m, "j", "k")
	landed := m.shownTab()
	m.details[detailKey(r)] = &detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{Author: "bob"}}}, fetched: fetched{static: true}}
	if m.shownTab() != landed || m.tabPriority(r)[1] != tabNews {
		t.Errorf("details come: tab %d, was %d; order %v", m.shownTab(), landed, m.tabPriority(r))
	}
}

// A backup under a pull request: none of its tabs, nor its number
func TestBackupNoTabs(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "api-4")
	r := m.selected()
	if len(m.tabPriority(r)) == 0 {
		t.Fatal("a checkout: no tabs")
	}
	r.Backup, r.Dir, r.At, r.Session, r.Agent, r.Task, r.URL = true, "", "", "", "", "", ""
	if tabs := m.tabPriority(r); len(tabs) != 0 || m.shownTab() != -1 {
		t.Errorf("tabs %v, shown %d", tabs, m.shownTab())
	}
	n := len(s.ran)
	press(m, "p")
	if len(s.ran) != n {
		t.Errorf("p: ran %q", s.ran[n:])
	}
	if v := m.View(); !strings.Contains(v, glyphs.Local+" branch") {
		t.Error("not told as a branch")
	}
}
