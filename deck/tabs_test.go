package main

import (
	"slices"
	"testing"

	"deck/board"
)

// The tabs, in the order the task at hand wants (see tabPriority): each
// row kind, each stage, what needs me first, landed on; shown always in
// the same order (see tabOrder)
func TestTabOrder(t *testing.T) {
	m, _ := demoModel(t)
	const (
		A  = tabAgent
		C  = tabMain
		D  = tabDiscussion
		Co = tabDiff
		P  = tabPending
	)
	pr := func(g board.Group, n int) *board.Row {
		return &board.Row{Key: "pr:o/r#" + string(rune('0'+n)), Group: g, Repo: "o/r", Number: n}
	}
	waiting := &detail{Threads: []thread{{Author: "bob"}}}                                     // bob's, unanswered
	answered := &detail{Threads: []thread{{Author: "bob", Comments: []comment{{Mine: true}}}}} // answered: mine last
	reviewing := &detail{Threads: []thread{{Mine: true, Comments: []comment{{Author: "bob"}}}}}
	check := func(name string, r *board.Row, want []int, land int) {
		t.Helper()
		if got := m.tabPriority(r); !slices.Equal(got, want) {
			t.Errorf("%s: tabs %v, want %v", name, got, want)
		}
		if got := m.tabOrder(r); !slices.IsSorted(got) || !slices.Equal(got, slices.Sorted(slices.Values(want))) {
			t.Errorf("%s: shown %v, not in their order", name, got)
		}
		if got := m.landTab(r); got != land {
			t.Errorf("%s: lands on %d, want %d", name, got, land)
		}
	}

	// Mine: Overview, Discussion, Code; Discussion first when it waits on me,
	// its checks not failing
	mine := pr(board.Iterate, 1)
	check("mine", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = waiting
	check("mine, a thread waiting", mine, []int{D, C, Co}, D)
	mine.Reasons = []string{"conflict"}
	check("mine, a conflict, a thread waiting", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = answered
	mine.Reasons = []string{"feedback"} // (not the checks')
	check("mine, answered", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = &detail{Comments: []comment{{Mine: true}, {Author: "dave"}}}
	check("mine, a comment past my last", mine, []int{D, C, Co}, D)
	m.details[detailKey(mine)] = &detail{Comments: []comment{{Author: "dave", Acked: true}}}
	check("mine, a comment acknowledged", mine, []int{C, D, Co}, C)
	m.details[detailKey(mine)] = &detail{Threads: []thread{{Author: "bob", Resolved: true}}}
	check("mine, a thread resolved", mine, []int{C, D, Co}, C)

	// Its agent: first, landed on
	mine.Session, mine.Agent = "1", "running"
	check("mine, its agent at work", mine, []int{A, C, D, Co}, A)
	mine.Agent = "done"
	mine.SetLevel(board.Done)
	check("mine, its agent done", mine, []int{A, C, D, Co}, A)
	mine.Session, mine.Agent = "", ""
	mine.SetLevel(board.None)

	// Shipping: as mine
	ship := pr(board.Shipping, 2)
	ship.Reasons = []string{"queue"}
	m.details[detailKey(ship)] = waiting
	check("shipping, its queue failing", ship, []int{C, D, Co}, C)

	// One I review: Overview first; a thread of mine answered: Discussion
	// first; one not mine: not
	rev := pr(board.Review, 3)
	check("a review", rev, []int{C, D, Co}, C)
	m.details[detailKey(rev)] = waiting
	check("a review, others' thread", rev, []int{C, D, Co}, C)
	m.details[detailKey(rev)] = reviewing
	check("a review, mine answered", rev, []int{D, C, Co}, D)
	m.details[detailKey(rev)] = &detail{Comments: []comment{{Author: "dave"}}}
	check("a review, a comment", rev, []int{C, D, Co}, C)

	// A bot's: Overview, Code first
	bot := pr(board.Review, 4)
	bot.Bot = true
	check("a bot's", bot, []int{C, Co, D}, C)

	// A checkout of mine: as its pull request
	child := &board.Row{Key: "work:x", Child: true, Parent: mine}
	check("a checkout of mine", child, []int{C, D, Co}, C)

	// A ticket: Ticket, Discussion (first: a comment waiting on me)
	tk := &board.Row{Key: "linear:T-1", Ticket: &board.Ticket{ID: "T-1"}}
	check("a ticket", tk, []int{C, D}, C)
	asked := ticketComment{ID: "c1"}
	answer := ticketComment{ID: "c2", ParentID: "c1", Mine: true, CreatedAt: asked.CreatedAt.Add(1)}
	m.tickets["T-1"] = &ticketDetail{Comments: []ticketComment{asked}}
	check("a ticket, a comment waiting", tk, []int{D, C}, D)
	m.tickets["T-1"] = &ticketDetail{Comments: []ticketComment{asked, answer}}
	check("a ticket, answered", tk, []int{C, D}, C)
	now := asked.CreatedAt
	asked.ResolvedAt = &now
	m.tickets["T-1"] = &ticketDetail{Comments: []ticketComment{asked}}
	check("a ticket, resolved", tk, []int{C, D}, C)
	tk.Session = "1"
	check("a ticket, its agent at work", tk, []int{A, C, D}, A)
	tk.SetLevel(board.Blocked)
	check("a ticket, its agent asking", tk, []int{A, C, D}, A)

	// A Sentry issue: its Issue tab
	is := &board.Row{Key: "sentry:1", Issue: &board.Issue{ID: "1"}}
	check("an issue", is, []int{C}, C)

	// Local work: its Agent tab with an agent on it, its Code once
	// something's in it
	dir := t.TempDir()
	work := &board.Row{Key: "work:" + dir, Dir: dir, Session: "1", Agent: "running"}
	check("local work, its pending work to come", work, []int{A, P}, A) // (its Pending tab there already)
	m.diffs = map[string]*rowDiff{diffKey(work): {files: []diffFile{{}}}}
	check("local work, changes, its pending work to come", work, []int{A, P}, A) // (no Code standing in for Pending meanwhile)
	m.diffs[pendingKey(dir)] = &rowDiff{}
	check("local work, changes", work, []int{A, Co}, A)
	work.Session, work.Agent = "", ""
	check("local work, no agent", work, []int{Co}, Co)
	check("nothing", &board.Row{Key: "x"}, nil, -1)
}

// A row lands on its first tab, whatever was looked at before; the tab
// chosen holds on it as it changes, not once
// moved off it and back
func TestTabLanding(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4120") // one I review
	if m.shownTab() != tabMain {
		t.Fatalf("a review: landed on %d", m.shownTab())
	}
	at := pickKey(t, m, "pr:acme/api#4127") // mine, its agent at work
	if m.shownTab() != tabAgent {
		t.Fatalf("mine: landed on %d", m.shownTab())
	}
	showTab(m, tabDiscussion)
	r := m.selected()
	r.Reasons = nil // its checks fixed, its comments gone: its Overview tab first…
	m.details[detailKey(r)].Comments = nil
	if m.shownTab() != tabDiscussion { // …its tab held
		t.Fatalf("changed under me: tab %d", m.shownTab())
	}
	press(m, "j", "k") // off it and back: its first again
	if m.cursor != at || m.shownTab() != tabAgent {
		t.Errorf("back on it: tab %d, want its Agent tab, first", m.shownTab())
	}
	// Its details coming once landed: no jump
	delete(m.details, detailKey(r))
	press(m, "j", "k")
	landed := m.shownTab()
	m.details[detailKey(r)] = &detail{Threads: []thread{{Author: "bob"}}, fetched: fetched{static: true}}
	if m.shownTab() != landed || m.tabPriority(r)[1] != tabDiscussion {
		t.Errorf("details come: tab %d, was %d; order %v", m.shownTab(), landed, m.tabPriority(r))
	}
}
