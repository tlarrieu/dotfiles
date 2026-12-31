package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Said since on a ticket, but mine: marked until space, looked at or not
func TestSeen(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, splitMin-1, 30)
	at := pickKey(t, m, "linear:INV-31")
	r := m.visible[at]
	m.cursor = 0
	row := func() string { return ansi.Strip(m.row(r, m.measure(), 160, false)) }
	if strings.Contains(row(), gUnseen) {
		t.Fatalf("first seen, marked: %q", row())
	}
	r.Since = m.now.Add(time.Minute)
	d := m.tickets["INV-31"]
	c := d.Comments[0]
	c.ID, c.ParentID, c.CreatedAt, c.Body = "c9", "", m.now.Add(time.Minute), "Any news?"
	d.Comments = append(d.Comments, c)
	if !strings.Contains(row(), gUnseen+" ") {
		t.Fatalf("updated, not marked among its icons: %q", row())
	}
	m.now = m.now.Add(2 * time.Minute)
	m.cursor = at
	press(m, "tab")
	if !strings.Contains(row(), gUnseen) {
		t.Errorf("looked at, not marked: %q", row())
	}
	talk := plainText(ticketTalk(d, 70, m.now, "", m.lookSince))
	if strings.Count(talk, "· new") != 1 || !strings.Contains(talk[strings.Index(talk, "· new"):], "Any news?") {
		t.Errorf("not the new one marked:\n%s", talk)
	}
	d.Comments[len(d.Comments)-1].Mine = true // Mine, from deck or not: never new.
	if talk := plainText(ticketTalk(d, 70, m.now, "", m.lookSince)); strings.Contains(talk, "· new") {
		t.Errorf("mine marked new:\n%s", talk)
	}
	d.Comments[len(d.Comments)-1].Mine = false
	press(m, " ")
	if strings.Contains(row(), gUnseen) {
		t.Errorf("space, marked: %q", row())
	}
}

// Marks are kept across runs, those older than seenKeep dropped; written on
// the clock's tick, not as they change.
func TestSeenKept(t *testing.T) {
	m, _ := demoModel(t)
	m.seenFile = filepath.Join(t.TempDir(), "deck", "seen")
	m.seen = map[string]seenMark{"pr:a#1": {m.now.Truncate(time.Second), "1/2"}, "pr:old#1": {m.now.Add(-seenKeep - time.Hour), "0/0"}}
	m.saveSeen()
	if len(loadSeen(m.seenFile)) != 0 {
		t.Error("written as they changed")
	}
	m.Update(clockMsg(m.now))
	got := loadSeen(m.seenFile)
	if len(got) != 1 || got["pr:a#1"] != m.seen["pr:a#1"] {
		t.Errorf("%v", got)
	}
}

// Until I look at it again. Never looked at: as the board had it
func TestSessionDone(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, splitMin-1, 30)
	at := pickKey(t, m, "linear:INV-31")
	r := m.visible[at]
	r.SetLevel(board.None)
	r.Ticket.Delegate, r.Ticket.Session, r.Ticket.SessionAt = "JeanClaude", "done", m.now.Add(-time.Minute)
	delete(m.seen, r.Key)
	delete(m.seen, "space:INV-31")
	m.sessions()
	if r.NeedsMe {
		t.Fatal("never looked at: needing me")
	}
	m.seen[r.Key] = seenMark{m.now.Add(-time.Hour), rowActivity(r)}
	m.sessions()
	if !r.NeedsMe {
		t.Fatal("done since I looked: not needing me")
	}
	press(m, "tab")
	if r.NeedsMe {
		t.Errorf("looked at: needing me still")
	}
	press(m, "tab")
	if r.NeedsMe {
		t.Errorf("seen, gone on: needing me again")
	}
}

// A pull request a bot opened: its glyph before its title, its author
// after it still
func TestBotRow(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	var r *board.Row
	for _, v := range m.visible {
		if v.Number != 0 && v.Ticket == nil && !v.Child {
			r = v
			break
		}
	}
	if r == nil {
		t.Fatal("no pull request row")
	}
	r.Bot, r.Author = true, "pl-jeanclaude"
	row := ansi.Strip(m.row(r, m.measure(), 160, false))
	title := r.Title[:8]
	if i, j := strings.Index(row, gAppUser+" "), strings.Index(row, title); i < 0 || j < i || !strings.Contains(row, "(pl-jeanclaude)") {
		t.Errorf("bot's row: %q", row)
	}
	r.Bot = false
	if row := ansi.Strip(m.row(r, m.measure(), 160, false)); strings.Contains(row, gAppUser) {
		t.Errorf("not a bot's, marked: %q", row)
	}
}

// A pull request's: new once someone says something, not as a thread is
// resolved; what an older deck kept (counts), or a row not told of yet:
// nothing new
func TestSeenPullRequest(t *testing.T) {
	r := &board.Row{Key: "pr:acme/api#1", Repo: "acme/api", Number: 1, Threads: 2, Said: -1}
	other := &board.Row{Key: "pr:acme/api#2", Repo: "acme/api", Number: 2}
	m := newModel([]*board.Row{other, r}, board.Status{}, "")
	is := func(when string, want bool) {
		t.Helper()
		if m.seedSeen(); m.unseen(r) != want {
			t.Errorf("%s: unseen %v", when, !want)
		}
	}
	r.Threads = 1
	is("resolved", false)
	r.Said = 100
	is("the first word", true)
	m.seen[r.Key] = seenMark{m.now, "100"}
	r.Said = 90
	is("the last one deleted", false)
	r.Said = 200
	is("a reply", true)
	r.Said = 0
	is("not told", false)
	m.seen[r.Key] = seenMark{m.now, "2/1"}
	r.Said = 200
	is("an older deck's mark", false)
	r.Said = 201
	is("said since", true)
}

// Two decks' marks: both kept
func TestSeenTwice(t *testing.T) {
	file := filepath.Join(t.TempDir(), "deck", "seen")
	a, _ := demoModel(t)
	b, _ := demoModel(t)
	for key, m := range map[string]*model{"pr:a": a, "pr:b": b} {
		m.seenFile = file
		m.seen[key] = seenMark{m.now, "1"}
		m.saveSeen()
		m.flushSeen()
	}
	a.saveSeen()
	a.flushSeen()
	for name, got := range map[string]map[string]seenMark{"on disk": loadSeen(file), "here": a.seen} {
		if got["pr:a"].sig != "1" || got["pr:b"].sig != "1" {
			t.Errorf("%s: %v", name, got)
		}
	}
}
