package board

import (
	"strings"
	"testing"
	"time"

	"deck/source"
)

// A ticket just taken: built as one of mine at once, till linear-issues lists
// it, it's unclaimed, or it's held too long
func TestClaimed(t *testing.T) {
	now := time.Now()
	taken := &Row{URL: "https://linear.app/acme/issue/X-2/y", Since: now.Add(-time.Hour),
		Ticket: &Ticket{ID: "X-2", Title: "Taken", State: "Todo", Type: "unstarted", Priority: 2, Team: "Team"}}
	l := &Loader{in: Inputs{Now: now, Tickets: records(ticketHeader, joinTicket("X-1", "-"))}}
	l.Claim(TicketRecord(taken))
	r := find(t, Build(l.withKept()), TicketKey("X-2"))
	if r.Group != Plan || r.Title != "Taken" || r.URL != taken.URL || r.Ticket.Assignee != "me" || r.Ticket.Priority != 2 || !r.Since.Equal(taken.Since.Truncate(time.Second)) {
		t.Errorf("claimed: %+v %+v", r, r.Ticket)
	}
	find(t, Build(l.withKept()), TicketKey("X-1"))

	l.in.Tickets = records(ticketHeader, joinTicket("X-1", "-"), joinTicket("X-2", "-"))
	rows := Build(l.withKept())
	if n := count(rows, TicketKey("X-2")); n != 1 || len(l.claimed) != 0 {
		t.Errorf("listed: %d rows, %d claimed", n, len(l.claimed))
	}

	l.in.Tickets = nil
	l.Claim(TicketRecord(taken))
	l.Unclaim("x-2")
	if n := count(Build(l.withKept()), TicketKey("X-2")); n != 0 {
		t.Errorf("unclaimed: %d rows", n)
	}

	l.Claim(TicketRecord(taken))
	l.in.Now = now.Add(claimFor + time.Minute)
	if n := count(Build(l.withKept()), TicketKey("X-2")); n != 0 || len(l.claimed) != 0 {
		t.Errorf("held too long: %d rows, %d claimed", n, len(l.claimed))
	}
}

func count(rows []*Row, key string) (n int) {
	for _, r := range rows {
		if r.Key == key {
			n++
		}
	}
	return n
}

// A ticket just let go: left out at once, till linear-issues lists it as mine
// no more, it's unreleased, or it's held too long. Claimed again: back
func TestReleased(t *testing.T) {
	now := time.Now()
	mine := records(ticketHeader, joinTicket("X-1", "-"), joinTicket("X-2", "-"))
	l := &Loader{in: Inputs{Now: now, Tickets: mine}}
	l.Release("x-2")
	rows := Build(l.withKept())
	if n := count(rows, TicketKey("X-2")); n != 0 {
		t.Errorf("released: %d rows", n)
	}
	find(t, rows, TicketKey("X-1"))

	l.Unrelease("X-2")
	find(t, Build(l.withKept()), TicketKey("X-2"))

	l.Release("X-2")
	l.Claim(source.Record{"id": "X-2", "title": "Again"})
	if len(l.released) != 0 {
		t.Error("claimed again: released still")
	}
	l.claimed = nil

	l.Release("X-2")
	theirs := records(ticketHeader, strings.TrimSuffix(joinTicket("X-2", "-"), "me")+"Bob")
	l.in.Tickets = append(records(ticketHeader, joinTicket("X-1", "-")), theirs...)
	Build(l.withKept())
	if len(l.released) != 0 {
		t.Error("listed as Bob's: released still")
	}

	l.in.Tickets = mine
	l.Release("X-2")
	l.in.Now = now.Add(claimFor + time.Minute)
	if find(t, Build(l.withKept()), TicketKey("X-2")); len(l.released) != 0 {
		t.Error("held too long: released still")
	}
}
