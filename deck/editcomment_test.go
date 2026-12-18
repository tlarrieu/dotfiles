package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// C on a ticket: my latest comment, its text in the input; ctrl+n my
// older one (none newer than the latest: no new comment), what's typed in
// each kept; Enter: saved by its id, the ticket fetched again; unchanged:
// nothing done
func TestEditCommentTicket(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	mk := func(id, parent, body string, ago time.Duration, mine bool) ticketComment {
		c := ticketComment{ID: id, ParentID: parent, Body: body, CreatedAt: m.now.Add(-ago), Mine: mine}
		c.Author.Name = "Erin"
		if mine {
			c.Author.Name = "Me"
		}
		return c
	}
	d.Comments = []ticketComment{mk("c0", "", "Old one of mine", 3*time.Hour, true), mk("c1", "", "Erin's", 2*time.Hour, false),
		mk("c2", "c1", "Latest of mine", time.Hour, true)}
	press(m, "tab", "C")
	if m.ask == nil || len(m.ask.replies) != 2 || m.ask.input.Value() != "Latest of mine" {
		t.Fatalf("not my latest: %+v", m.ask)
	}
	if view := ansi.Strip(m.viewAsk(160, 40)); !strings.Contains(view, "Erin's") || !strings.Contains(view, "1/2") {
		t.Fatalf("its thread not shown:\n%s", view)
	}
	press(m, "ctrl+p") // (none newer)
	if m.ask.reply != 0 {
		t.Fatalf("ctrl+p past the latest: %d", m.ask.reply)
	}
	typed(m, " (edited)")
	press(m, "ctrl+n")
	if m.ask.input.Value() != "Old one of mine" {
		t.Fatalf("ctrl+n: %q", m.ask.input.Value())
	}
	press(m, "ctrl+p")
	if m.ask.input.Value() != "Latest of mine (edited)" {
		t.Fatalf("what's typed not kept: %q", m.ask.input.Value())
	}
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_edit_comment c2 Latest of mine (edited)") {
		t.Errorf("called: %q", s.called)
	}
	if s.last(s.called) != "linear_issue INV-31" || !strings.Contains(m.note, "INV-31: comment edited") {
		t.Errorf("not fetched again (%q), note %q", s.called, m.note)
	}
	m.tickets["INV-31"] = d // (as fetched again)
	d.at, d.err = m.now, ""
	s.called = nil
	press(m, "C", "enter")
	if strings.Contains(strings.Join(s.called, "\n"), "linear_edit_comment") || !strings.Contains(m.note, "unchanged") {
		t.Errorf("unchanged, called: %q, note %q", s.called, m.note)
	}
	d.Comments = d.Comments[1:2]
	press(m, "C")
	if m.ask != nil || !strings.Contains(m.note, "no comment of mine") {
		t.Errorf("none of mine: %+v, %q", m.ask, m.note)
	}
}

// C on a pull request: mine in its threads, on its conversation, my
// reviews' summaries, my drafts too, the latest first, saved by id
func TestEditCommentPR(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	d.Threads[0].Comments[0].ID = "PRRC_1"
	d.Threads = append(d.Threads, thread{Path: "a.rb", Body: "My draft", Mine: true, Draft: true, Comment: "PRRC_2", At: m.now})
	d.Comments = append(d.Comments, comment{ID: "IC_1", Author: "alice", Body: "Rates refreshed", At: m.now.Add(-time.Minute), Mine: true})
	d.Reviews = append(d.Reviews, review{ID: "PRR_1", Author: "alice", State: "COMMENTED", Body: "Looks fine", At: m.now.Add(-time.Hour), Mine: true})
	press(m, "tab", "C")
	if m.ask == nil {
		t.Fatal("no prompt")
	}
	var ids []string
	for _, a := range m.ask.replies {
		ids = append(ids, a.edit)
	}
	if strings.Join(ids, " ") != "PRRC_2 IC_1 PRR_1 PRRC_1" {
		t.Fatalf("mine, the latest first: %q", ids)
	}
	press(m, "ctrl+n", "ctrl+n", "ctrl+n")
	if m.ask.input.Value() != "Fair: moving it in the next commit." {
		t.Fatalf("the thread's: %q", m.ask.input.Value())
	}
	typed(m, " Done.")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "github_edit_comment PRRC_1 Fair: moving it in the next commit. Done.") {
		t.Errorf("called: %q", s.called)
	}
}
