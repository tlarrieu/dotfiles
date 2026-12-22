package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// cc on a ticket's Discussion tab: my latest comment selected, its text
// in the input; Enter: saved by its id, the ticket fetched again;
// unchanged: nothing done; none of mine: said so, the cursor kept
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
	showTab(m, tabDiscussion)
	m.View()
	press(m, "c", "c")
	if m.ask == nil || m.ask.input.Value() != "Latest of mine" || m.paneStops[m.talkAt()].key != "c2" {
		t.Fatalf("not my latest: %+v", m.ask)
	}
	// Its box in its place, its thread around it
	view := ansi.Strip(m.View())
	if strings.Count(view, "Latest of mine") != 1 || !strings.Contains(view, "Erin's") || !strings.Contains(view, "Me commented · 1h ago") { // (its head kept)
		t.Fatalf("not edited in place, in its thread:\n%s", view)
	}
	typed(m, " (edited)")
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
	m.talk = nil
	m.View()
	press(m, "c", "c", "enter")
	if strings.Contains(strings.Join(s.called, "\n"), "linear_edit_comment") || !strings.Contains(m.note, "unchanged") {
		t.Errorf("unchanged, called: %q, note %q", s.called, m.note)
	}
	d.Comments = d.Comments[1:2]
	m.talk = nil
	m.View()
	press(m, "c", "c")
	if m.ask != nil || !strings.Contains(m.note, "No comment of mine") || !m.talkOn() {
		t.Errorf("none of mine: %+v, %q", m.ask, m.note)
	}
}

// On a pull request: cc my latest (a draft of mine too); c on one of mine
// in comment mode: it edited, saved by its id
func TestEditCommentPR(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	d.Threads[0].Comments[0].ID = "PRRC_1"
	d.Threads = append(d.Threads, thread{ID: "t9", Path: "a.rb", Line: 3, Body: "My draft", Mine: true, Draft: true, Comment: "PRRC_2", At: m.now})
	d.Comments = append(d.Comments, comment{ID: "IC_1", Author: "alice", Body: "Rates refreshed", At: m.now.Add(-time.Minute), Mine: true})
	m.gen++
	showTab(m, tabDiscussion)
	m.View()
	press(m, "c", "c")
	if m.ask == nil || m.ask.input.Value() != "My draft" {
		t.Fatalf("cc, not my latest: %+v", m.ask)
	}
	press(m, "esc")
	talkOnKey(t, m, "PRRC_1")
	press(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Fair: moving it in the next commit." {
		t.Fatalf("c on mine: %+v", m.ask)
	}
	typed(m, " Done.")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "github_edit_comment PRRC_1 Fair: moving it in the next commit. Done.") {
		t.Errorf("called: %q", s.called)
	}
	// Not taken: as it was, what's typed back in its box
	m.details["pr:acme/api#4127"] = d
	d.at, d.err = m.now, ""
	s.replies["github_edit_comment"] = "!HTTP 502"
	talkOnKey(t, m, "PRRC_2")
	press(m, "c")
	typed(m, " anew")
	press(m, "enter")
	if d.Threads[len(d.Threads)-1].Body != "My draft" || len(m.talkDrafts) != 1 {
		t.Fatalf("failing: %q, drafts %v", m.note, m.talkDrafts)
	}
	for _, k := range m.talkDrafts {
		if k.text != "My draft anew" {
			t.Errorf("kept: %q", k.text)
		}
	}
}
