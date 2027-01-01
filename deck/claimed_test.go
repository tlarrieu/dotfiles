package main

import (
	"deck/ui"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/board"
	"deck/source"

	tea "github.com/charmbracelet/bubbletea"
)

// claimer: the loader's claims and releases, on a rebuild as the board
// would: the rows as they were, those claimed built in, those released out
type claimer struct {
	claimed  map[string]source.Record
	released map[string]bool
}

func (c *claimer) on(m *model) {
	c.claimed, c.released = map[string]source.Record{}, map[string]bool{}
	base := slices.Clone(m.rows)
	m.claim = func(rec source.Record, on bool) {
		if on {
			c.claimed[rec.Get("id")] = rec
		} else {
			delete(c.claimed, rec.Get("id"))
		}
	}
	m.letGoOf = func(id string, on bool) {
		if on {
			c.released[id] = true
		} else {
			delete(c.released, id)
		}
	}
	m.rebuild = func() tea.Msg {
		rows := slices.DeleteFunc(slices.Clone(base), func(r *board.Row) bool {
			return strings.HasPrefix(r.Key, board.TicketKey("")) && (c.claimed[r.Ticket.ID] != nil || c.released[r.Ticket.ID])
		})
		var recs []source.Record
		for _, rec := range c.claimed {
			recs = append(recs, rec)
		}
		return boardMsg{append(rows, board.Build(board.Inputs{Now: time.Now(), Tickets: recs})...), m.status}
	}
}

// A ticket peeked at, not listed, taken: in my list at once, before Linear
// has saved it; out of it again should the save fail
func TestAssignPeekedListedAtOnce(t *testing.T) {
	for _, fails := range []bool{false, true} {
		m, s := demoModel(t)
		resize(m, 160, 44)
		c := &claimer{}
		c.on(m)
		s.replies["linear_issue"] = ownIssue
		drain(m, m.openPeek("https://linear.app/acme/issue/INV-90/round-vat"))
		screen(m)
		r := m.peekShown().own
		key := board.TicketKey("INV-90")
		if m.visibleAt(key) >= 0 {
			t.Fatal("listed before it's taken")
		}
		m.openMembers(r, []string{"u1\tTom Me\tyes", "u2\tErin\t-"})
		if fails {
			s.replies["linear_save"] = "!no network"
		}
		cmd := m.picker.OnDone([]ui.PickItem{{Label: "Tom Me", Value: "me"}})
		m.picker = nil
		if c.claimed["INV-90"] == nil {
			t.Fatal("not claimed")
		}
		drain(m, m.rebuild)
		screen(m)
		if m.visibleAt(key) < 0 {
			t.Fatalf("fails %v: not listed at once", fails)
		}
		if l := m.rows[slices.IndexFunc(m.rows, func(x *board.Row) bool { return x.Key == key })]; l.Ticket.Assignee != "me" || l.Title != "Round the VAT per line" {
			t.Errorf("listed: %+v", l.Ticket)
		}
		if m.peekRow(m.peekShown()) == r {
			t.Error("the peek not on its listed row")
		}
		drain(m, cmd)
		screen(m)
		if got := m.visibleAt(key) >= 0; got == fails {
			t.Errorf("fails %v: listed %v", fails, got)
		}
		if got := c.claimed["INV-90"] != nil; got == fails {
			t.Errorf("fails %v: claimed %v", fails, got)
		}
	}
}

// Taken from the projects' view: claimed, in my list at once too. Listed in
// it already: nothing claimed
func TestAssignClaimsUnlisted(t *testing.T) {
	m, s := demoModel(t)
	c := &claimer{}
	c.on(m)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\n"
	alicesTicket(t, m)
	press(m, "a", "enter")
	if s.lastOf("linear_save") != `linear_save INV-33 {"assignee":"me"}` || c.claimed["INV-33"] == nil {
		t.Errorf("saved %q, claimed %v", s.lastOf("linear_save"), c.claimed)
	}

	m, s = demoModel(t)
	c.on(m)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\n"
	r := m.visible[pickKey(t, m, "linear:INV-31")]
	m.openMembers(r, []string{"u1\tTom Me\tyes", "u2\tBob Durand\t-"})
	r.Ticket.Assignee = "Bob Durand"
	drain(m, m.picker.OnDone([]ui.PickItem{{Label: "Tom Me", Value: "me"}}))
	if s.lastOf("linear_save") != `linear_save INV-31 {"assignee":"me"}` || len(c.claimed) != 0 {
		t.Errorf("listed: saved %q, claimed %v", s.lastOf("linear_save"), c.claimed)
	}
}

// Mine, let go: out of my list at once, before Linear has saved it; back in
// it should the save fail. Not mine: nothing released
func TestUnassignOutAtOnce(t *testing.T) {
	for _, fails := range []bool{false, true} {
		m, s := demoModel(t)
		c := &claimer{}
		key := board.TicketKey("INV-31")
		r := m.visible[pickKey(t, m, key)]
		r.Ticket.Assignee = "me"
		c.on(m)
		if fails {
			s.replies["linear_save"] = "!no network"
		}
		m.openMembers(r, []string{"u1\tTom Me\tyes", "u2\tBob Durand\t-"})
		cmd := m.picker.OnDone([]ui.PickItem{{Label: "No one", Value: noOne}})
		m.picker = nil
		if !c.released["INV-31"] {
			t.Fatal("not released")
		}
		drain(m, m.rebuild)
		if m.visibleAt(key) >= 0 {
			t.Fatalf("fails %v: listed still", fails)
		}
		drain(m, cmd)
		if s.lastOf("linear_save") != `linear_save INV-31 {"assignee":null}` {
			t.Errorf("saved %q", s.lastOf("linear_save"))
		}
		if got := m.visibleAt(key) >= 0; got != fails {
			t.Errorf("fails %v: listed %v", fails, got)
		}
		if got := c.released["INV-31"]; got == fails {
			t.Errorf("fails %v: released %v", fails, got)
		}
	}

	m, _ := demoModel(t)
	c := &claimer{}
	c.on(m)
	r := m.visible[pickKey(t, m, board.TicketKey("INV-31"))]
	r.Ticket.Assignee = "Bob Durand"
	m.openMembers(r, []string{"u1\tTom Me\tyes", "u2\tBob Durand\t-"})
	drain(m, m.picker.OnDone([]ui.PickItem{{Label: "No one", Value: noOne}}))
	if len(c.released) != 0 {
		t.Errorf("Bob's: released %v", c.released)
	}
}
