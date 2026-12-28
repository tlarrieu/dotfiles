package main

import (
	"strings"
	"testing"

	"deck/board"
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

// Pull requests sharing a ticket: one tree, their own children in from them
func TestJoinDrawn(t *testing.T) {
	m, _ := demoModel(t)
	pr := func(key, title string, n int) *board.Row {
		return &board.Row{Key: key, Group: board.Iterate, Repo: "acme/api", Number: n, Title: title, Search: title}
	}
	one, two, other := pr("pr:1", "first", 1), pr("pr:2", "second", 2), pr("pr:3", "other", 3)
	one.Joined, two.Joined = one, one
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
			mark := "."
			if m.treeOver(r) != nil {
				mark = m.linkMark(r)
			}
			out = append(out, mark+r.Key)
		}
		return strings.Join(out, "\n")
	}
	for name, c := range map[string]struct{ got, want string }{
		"a ticket":       {marks("", ticket, sub, one, tree1, two, tree2, other), ".ticket\n├─sub\n├─pr:1\n│  ╰─wt1\n╰─pr:2\n   ╰─wt2\n.pr:3"},
		"several":        {marks("", ticket, sub, also, one, tree1, two, other), "╭─ticket\n│  ╰─sub\n├─also\n├─pr:1\n│  ╰─wt1\n╰─pr:2\n.pr:3"},
		"the ticket's":   {marks("ticket", ticket, one, two), ".ticket\n╰─pr:1"},
		"one, no ticket": {marks("second", ticket, one, two), ".pr:2"},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, c.got, c.want)
		}
	}
}
