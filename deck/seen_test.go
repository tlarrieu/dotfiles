package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// A row first seen: seen (unmarked); its activity since (a comment, a
// ticket's update): its sparkles, last of its icons, until I look at it (selected, the details
// shown); what was said since my previous look, marked new there (but
// mine)
func TestSeen(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: splitMin - 1, Height: 30}) // (the list alone: not looked at)
	at := pickKey(t, m, "linear:INV-31")
	r := m.visible[at]
	m.cursor = 0
	row := func() string { return ansi.Strip(m.row(r, m.measure(), 160, false)) }
	if strings.Contains(row(), gUnseen) {
		t.Fatalf("first seen, marked: %q", row())
	}
	r.Since = m.now.Add(time.Minute) // (updated: a comment, say)
	d := m.tickets["INV-31"]
	c := d.Comments[0]
	c.ID, c.ParentID, c.CreatedAt, c.Body = "c9", "", m.now.Add(time.Minute), "Any news?"
	d.Comments = append(d.Comments, c)
	if !strings.Contains(row(), gUnseen+" ") {
		t.Fatalf("updated, not marked among its icons: %q", row())
	}
	m.now = m.now.Add(2 * time.Minute)
	m.cursor = at
	press(m, "tab") // looked at
	if strings.Contains(row(), gUnseen) {
		t.Errorf("looked at, marked: %q", row())
	}
	talk := ansi.Strip(strings.Join(ticketTalk(d, 70, m.now, "", m.lookSince), "\n"))
	if strings.Count(talk, "· new") != 1 || !strings.Contains(talk[strings.Index(talk, "· new"):], "Any news?") {
		t.Errorf("not the new one marked:\n%s", talk)
	}
	d.Comments[len(d.Comments)-1].Mine = true // mine (from deck or not): never new
	if talk := ansi.Strip(strings.Join(ticketTalk(d, 70, m.now, "", m.lookSince), "\n")); strings.Contains(talk, "· new") {
		t.Errorf("mine marked new:\n%s", talk)
	}
	press(m, "j") // gone on: seen as it is
	if strings.Contains(row(), gUnseen) {
		t.Errorf("left, marked: %q", row())
	}
}

// The marks kept across runs, those seenKeep old dropped; written on the
// clock's tick, not as they change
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

// A ticket's agent (Linear's) done since I last looked at it: needing me,
// as my own agents once done, until I look at it again; never looked at:
// as the board had it
func TestSessionDone(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: splitMin - 1, Height: 30}) // (the list alone: not looked at)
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
	press(m, "tab") // looked at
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
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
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
