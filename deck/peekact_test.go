package main

import (
	"deck/board"
	"deck/ui"
	"errors"
	"slices"
	"strings"
	"testing"
)

const ownIssue = `{"issue":{"title":"Round the VAT per line","status":"Todo","statusType":"unstarted","priority":{"value":2},"team":"Invoicing","assignee":"Erin"},"comments":[]}`

// A listed ticket's priority changed from its peek, over it: on its row at
// once; deck's selection left where it was
func TestPeekActListed(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 44)
	pickKey(t, m, "pr:acme/api#4127")
	drain(m, m.openPeek("https://linear.app/acme/issue/INV-31/x"))
	if v := screen(m); !strings.Contains(v, "s status · a assign · p priority") {
		t.Errorf("its keys not told:\n%s", v)
	}
	press(m, "p")
	if m.picker == nil {
		t.Fatal("no picker")
	}
	if v := screen(m); !strings.Contains(v, "priority on INV-31") || !strings.Contains(v, "Urgent") || !strings.Contains(v, "esc close the picker") {
		t.Errorf("not over the peek:\n%s", v)
	}
	press(m, "esc")
	if m.picker != nil || m.peekShown() == nil {
		t.Fatal("esc: not the picker alone closed")
	}
	press(m, "p", "5")
	if !strings.Contains(s.lastOf("linear_save"), `INV-31 {"priority":4}`) {
		t.Errorf("saved %q", s.lastOf("linear_save"))
	}
	if m.peekShown() == nil || m.selected().Key != "pr:acme/api#4127" {
		t.Errorf("peek %v, on %s", m.peekShown() != nil, m.selected().Key)
	}
}

// A ticket not listed: changed at once, so until it's fetched again (no
// tracker tells it), as it was should it fail
func TestPeekActOwn(t *testing.T) {
	for _, fails := range []bool{false, true} {
		m, s := demoModel(t)
		resize(m, 160, 44)
		s.replies["linear_issue"] = ownIssue
		p := peekOf("https://linear.app/acme/issue/INV-90/round-vat")
		m.peeks = []*peek{p}
		r := m.peekRow(p)
		if press(m, "p"); m.picker != nil || !strings.Contains(m.note, "not fetched yet") {
			t.Fatalf("picked before it's fetched: %q", m.note)
		}
		drain(m, m.peekFetch())
		screen(m)
		m.openStates(r, []string{"s1\tTodo\tunstarted", "s2\tIn Progress\tstarted"})
		if fails {
			s.replies["linear_save"] = "!no network"
		}
		cmd := m.picker.OnDone([]ui.PickItem{{Label: "In Progress", Value: "s2"}})
		m.picker = nil
		screen(m)
		if r.Ticket.State != "In Progress" {
			t.Fatalf("not at once: %s", r.Ticket.State)
		}
		again(m)
		if screen(m); r.Ticket.State != "In Progress" {
			t.Errorf("reloaded: %s", r.Ticket.State)
		}
		if !fails {
			s.replies["linear_issue"] = strings.Replace(ownIssue, "Todo", "In Progress", 1)
		}
		n := s.times("linear_issue INV-90")
		drain(m, cmd)
		screen(m)
		if want := map[bool]string{false: "In Progress", true: "Todo"}[fails]; r.Ticket.State != want {
			t.Errorf("fails %v: %s, want %s", fails, r.Ticket.State, want)
		}
		if !fails && s.times("linear_issue INV-90") == n {
			t.Error("not fetched again")
		}
		if len(m.edits)+len(m.editing)+len(m.unedited)+len(m.syncing) != 0 {
			t.Errorf("fails %v: left %v %v %v %v", fails, m.edits, m.editing, m.unedited, m.syncing)
		}
	}
}

// Its tracker over before it's fetched again: not back to what it was meanwhile
func TestPeekOwnBetween(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 44)
	s.replies["linear_issue"] = ownIssue
	drain(m, m.openPeek("https://linear.app/acme/issue/INV-90/round-vat"))
	screen(m)
	r := m.peekShown().own
	m.editNow(syncKey(r), func(r *board.Row) { r.Ticket.State = "Done" })
	m.tickets["INV-90"].stale()
	m.editListed(syncKey(r))
	if screen(m); r.Ticket.State != "Done" {
		t.Errorf("back to %s", r.Ticket.State)
	}
}

// A pull request not listed: mine, its state to change; someone's, a review
func TestPeekActPull(t *testing.T) {
	head := func(mine, state string) string {
		return `{"title":"Teach the parser fractions","author":{"login":"dana"},"additions":3,"deletions":1,"state":"` + state + `","mine":` + mine + `}`
	}
	open := func(reply string) (*model, *stubs) {
		m, s := demoModel(t)
		resize(m, 160, 44)
		s.replies["github_pr_head"] = reply
		drain(m, m.openPeek("https://github.com/acme/web/pull/77"))
		screen(m)
		return m, s
	}
	m, _ := open(head("false", "OPEN"))
	if press(m, "s"); m.picker != nil || !strings.Contains(m.note, "someone else's") {
		t.Errorf("someone's: %q", m.note)
	}
	press(m, "v", "1")
	if m.ask == nil {
		t.Fatal("v, approve: no summary asked")
	}
	if v := screen(m); !strings.Contains(v, "approve on acme/web#77") {
		t.Errorf("the summary not in sight:\n%s", v)
	}
	press(m, "ctrl+c")
	if m.ask != nil || m.peekShown() == nil {
		t.Error("ctrl+c: not the summary alone closed")
	}

	m, s := open(head("true", "CLOSED"))
	if pressStatus(m, "reopen"); s.lastOf("github_close") != "github_close acme/web 77 reopen" || m.peekShown().own.Closed {
		t.Errorf("mine, closed: ran %q", s.lastOf("github_close"))
	}
	m, _ = open(head("true", "MERGED"))
	if press(m, "s"); m.picker != nil || !strings.Contains(m.note, "merged") {
		t.Errorf("mine, merged: %q", m.note)
	}
	for _, k := range []string{"e", "b", "f", "x"} {
		m.note = ""
		if press(m, k); m.picker != nil || m.confirm != nil || !strings.Contains(m.note, "not listed") {
			t.Errorf("%s, not listed: %q", k, m.note)
		}
	}
}

// A confirmation from a peek: in sight, and keyed; the peek there again after
func TestPeekConfirm(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 44)
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	pressStatus(m, "close")
	if v := screen(m); m.confirm == nil || !strings.Contains(v, "Close it") {
		t.Fatalf("not asked:\n%s", v)
	}
	if press(m, "n"); m.confirm != nil || m.peekShown() == nil || s.lastOf("github_close") != "" {
		t.Error("n: not the question alone closed")
	}
	pressStatus(m, "close")
	if press(m, "y"); s.lastOf("github_close") != "github_close acme/api 4127" || m.peekShown() == nil {
		t.Errorf("y: ran %q", s.lastOf("github_close"))
	}
}

// Under it, a request's card on deck's row: the peek's picker keyed all the same
func TestPeekOverAnswer(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 44)
	drain(m, m.openPeek("https://linear.app/acme/issue/INV-31/x"))
	m.answer = &answering{}
	under := m.answer
	press(m, "p", "5")
	if m.picker != nil || m.answer != under || s.lastOf("linear_save") == "" {
		t.Errorf("picker %v, card %v, saved %q", m.picker != nil, m.answer == under, s.lastOf("linear_save"))
	}
}

// A Sentry issue not listed, assigned from its peek; refused: its again
func TestPeekActIssue(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 44)
	s.replies["sentry_issue"] = `{"id":"909","shortId":"API-9Z","level":"error","type":"ZeroDivisionError","value":"divided by 0","count":4,"userCount":2}`
	s.replies["sentry_assignees"] = "user:1\tDana\tyes\nuser:2\tErin\t-"
	drain(m, m.openPeek("https://acme.sentry.io/issues/909/"))
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	at := slices.IndexFunc(m.picker.Items, func(it ui.PickItem) bool { return it.Label == "Erin" })
	sh := m.sh
	m.sh = func(fn string, args ...string) (string, error) {
		if fn == "sentry_update" {
			return "", errors.New("refused")
		}
		return sh(fn, args...)
	}
	own, onDone := m.peekShown().own, m.picker.OnDone
	items := m.picker.Items
	m.picker = nil
	cmd := onDone(items[at : at+1])
	if own.Issue.Assignee != "Erin" {
		t.Errorf("not at once: %q", own.Issue.Assignee)
	}
	if drain(m, cmd); own.Issue.Assignee != "" {
		t.Errorf("refused: %q still", own.Issue.Assignee)
	}
}
