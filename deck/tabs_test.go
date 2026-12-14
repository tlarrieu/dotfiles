package main

import (
	"slices"
	"testing"

	"deck/board"
)

// The tabs, in the order the task at hand wants (see tabOrder): each row
// kind, each stage, what needs me first
func TestTabOrder(t *testing.T) {
	m, _ := demoModel(t)
	const (
		A  = tabAgent
		C  = tabChecks
		D  = tabDiscussion
		De = tabDescription
		Co = tabDiff
	)
	pr := func(g board.Group, n int) *board.Row {
		return &board.Row{Key: "pr:o/r#" + string(rune('0'+n)), Group: g, Repo: "o/r", Number: n}
	}
	waiting := &detail{Threads: []thread{{Author: "bob"}}}                                     // bob's, unanswered
	answered := &detail{Threads: []thread{{Author: "bob", Comments: []comment{{Mine: true}}}}} // answered: mine last
	reviewing := &detail{Threads: []thread{{Mine: true, Comments: []comment{{Author: "bob"}}}}}
	check := func(name string, r *board.Row, want []int, land int) {
		t.Helper()
		if got := m.tabOrder(r); !slices.Equal(got, want) {
			t.Errorf("%s: tabs %v, want %v", name, got, want)
		}
		if got := m.landTab(r); got != land {
			t.Errorf("%s: lands on %d, want %d", name, got, land)
		}
	}

	// Mine: Checks, Discussion, Code, Description; those needing me first
	mine := pr(board.Iterate, 1)
	check("mine", mine, []int{C, D, Co, De}, C)
	m.details[detailKey(mine)] = waiting
	check("mine, a thread waiting", mine, []int{D, C, Co, De}, D)
	mine.Reasons = []string{"conflict"}
	check("mine, a conflict, a thread waiting", mine, []int{C, D, Co, De}, C)
	m.details[detailKey(mine)] = answered
	mine.Reasons = []string{"feedback"} // (not the checks')
	check("mine, answered", mine, []int{C, D, Co, De}, C)
	m.details[detailKey(mine)] = &detail{Comments: []comment{{Mine: true}, {Author: "dave"}}}
	check("mine, a comment past my last", mine, []int{D, C, Co, De}, D)
	m.details[detailKey(mine)] = &detail{Comments: []comment{{Author: "dave", Acked: true}}}
	check("mine, a comment acknowledged", mine, []int{C, D, Co, De}, C)
	m.details[detailKey(mine)] = &detail{Threads: []thread{{Author: "bob", Resolved: true}}}
	check("mine, a thread resolved", mine, []int{C, D, Co, De}, C)

	// Its agent: first, landed on only when it waits on me
	mine.Session, mine.Agent = "1", "running"
	check("mine, its agent at work", mine, []int{A, C, D, Co, De}, C)
	mine.Agent = "done"
	mine.SetLevel(board.Done)
	check("mine, its agent done", mine, []int{A, C, D, Co, De}, A)
	mine.Session, mine.Agent = "", ""
	mine.SetLevel(board.None)

	// Shipping: as mine
	ship := pr(board.Shipping, 2)
	ship.Reasons = []string{"queue"}
	m.details[detailKey(ship)] = waiting
	check("shipping, its queue failing", ship, []int{C, D, Co, De}, C)

	// One I review: Description first, Checks last; a thread of mine
	// answered: Discussion first; one not mine: not
	rev := pr(board.Review, 3)
	check("a review", rev, []int{De, D, Co, C}, De)
	m.details[detailKey(rev)] = waiting
	check("a review, others' thread", rev, []int{De, D, Co, C}, De)
	m.details[detailKey(rev)] = reviewing
	check("a review, mine answered", rev, []int{D, De, Co, C}, D)
	m.details[detailKey(rev)] = &detail{Comments: []comment{{Author: "dave"}}}
	check("a review, a comment", rev, []int{De, D, Co, C}, De)

	// A bot's: Checks, Code first
	bot := pr(board.Review, 4)
	bot.Bot = true
	check("a bot's", bot, []int{C, Co, De, D}, C)

	// A checkout of mine: as its pull request
	child := &board.Row{Key: "work:x", Child: true, Parent: mine}
	check("a checkout of mine", child, []int{C, D, Co, De}, C)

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
	check("a ticket, its agent at work", tk, []int{A, C, D}, C)
	tk.SetLevel(board.Blocked)
	check("a ticket, its agent asking", tk, []int{A, C, D}, A)

	// A Sentry issue: its Issue tab
	is := &board.Row{Key: "sentry:1", Issue: &board.Issue{ID: "1"}}
	check("an issue", is, []int{C}, C)

	// Local work: its Agent tab always, its Code once something's in it
	dir := t.TempDir()
	work := &board.Row{Key: "work:" + dir, Dir: dir, Session: "1", Agent: "running"}
	check("local work", work, []int{A}, A)
	m.diffs = map[string]*rowDiff{diffKey(work): {files: []diffFile{{}}}}
	check("local work, changes", work, []int{A, Co}, A)
	work.Session, work.Agent = "", ""
	check("local work, no agent", work, []int{Co}, Co)
	check("nothing", &board.Row{Key: "x"}, nil, -1)
}

// A row lands on its first tab, whatever was looked at before; the tab
// chosen holds on it as it changes (pills reordering under it), not once
// moved off it and back
func TestTabLanding(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4120") // one I review
	press(m, "tab")
	if m.shownTab() != tabDescription {
		t.Fatalf("a review: landed on %d", m.shownTab())
	}
	showTab(m, tabChecks)
	at := pickKey(t, m, "pr:acme/api#4127") // mine, a check failing
	if m.shownTab() != tabChecks {
		t.Fatalf("mine: landed on %d", m.shownTab())
	}
	showTab(m, tabDescription)
	r := m.selected()
	r.Reasons = nil // its checks fixed: Checks no more first…
	m.details[detailKey(r)].Comments = nil
	if m.shownTab() != tabDescription { // …its tab held
		t.Fatalf("changed under me: tab %d", m.shownTab())
	}
	press(m, "j", "k") // off it and back: its first again
	if m.cursor != at || m.shownTab() != m.tabOrder(r)[1] {
		t.Errorf("back on it: tab %d, want %d (its first, past its agent at work)", m.shownTab(), m.tabOrder(r)[1])
	}
	// Its details coming once landed: no jump
	delete(m.details, detailKey(r))
	press(m, "j", "k")
	landed := m.shownTab()
	m.details[detailKey(r)] = &detail{Threads: []thread{{Author: "bob"}}, fetched: fetched{static: true}}
	if m.shownTab() != landed || m.tabOrder(r)[1] != tabDiscussion {
		t.Errorf("details come: tab %d, was %d; order %v", m.shownTab(), landed, m.tabOrder(r))
	}
}
