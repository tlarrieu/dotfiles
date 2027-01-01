package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/notes"
	"deck/pullrequest"
)

func TestFlagEnabled(t *testing.T) {
	m, _ := demoModel(t)
	m.notesDir = filepath.Join(t.TempDir(), "notes")
	const key, pull = "linear:INV-31", "https://github.com/acme/api/pull/12"
	pickKey(t, m, key)
	note := notes.Deployed(notes.AddFlags("", []notes.Flag{{Name: "a__new", Description: "The new one"}, {Name: "b__bare"}}, "12", pull), pull, time.Time{})
	m.setNote(key, "", note)
	r := m.selected()
	r.ToEnable = []string{"a__new", "b__bare"}

	if pane := ansi.Strip(m.viewDetail(90)); !strings.Contains(pane, "a__new") || !strings.Contains(pane, "The new one") || !strings.Contains(pane, "#12 · deployed") {
		t.Errorf("note not shown:\n%s", pane)
	} else if regexp.MustCompile(`a__new.*The new one|The new one.*#12`).MatchString(pane) || strings.Contains(pane, "\\") {
		t.Errorf("not a line each:\n%s", pane)
	}
	press(m, " ")
	if m.picker == nil {
		t.Fatal("two to enable: not asked which")
	}
	press(m, "down", "enter")
	if left := notes.Pending(loadNotes(m.notesDir)[key]); len(left) != 1 || left[0].Name != "a__new" {
		t.Fatalf("second one ticked off: %+v\n%s", left, m.notes[key])
	}
	r = m.selected()
	r.ToEnable = []string{"a__new"}
	press(m, " ")
	if m.picker != nil || len(notes.Pending(loadNotes(m.notesDir)[key])) != 0 {
		t.Errorf("the one left: not ticked off at once:\n%s", m.notes[key])
	}
	if !strings.Contains(m.notes[key], "- [x] `a__new`") {
		t.Errorf("not kept, ticked:\n%s", m.notes[key])
	}
}

// Comments to acknowledge too: asked which; merged, its details tell them
func TestFlagOrComments(t *testing.T) {
	const page = "https://github.com/acme/api/pull/12"
	flagged := func(m *model, key string) {
		m.setNote(key, "", notes.Deployed(notes.AddFlags("", []notes.Flag{{Name: "a__new"}}, "12", page), page, time.Time{}))
		m.selected().ToEnable = []string{"a__new"}
	}
	ticked := func(m *model, key string) bool { return strings.Contains(m.notes[key], "[x] `a__new`") }

	const pr = "pr:acme/api#4127"
	for name, c := range map[string]struct {
		d   detail
		ask bool
	}{
		"a comment":          {detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{Author: "ada", Body: "Why?"}}}}, true},
		"a thread":           {detail{Details: pullrequest.Details{Threads: []pullrequest.Thread{{Author: "ada", Body: "Why?"}}}}, true},
		"answered":           {detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{Author: "ada"}, {Mine: true}}}}, false},
		"handled":            {detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{Author: "ada", Acked: true}}, Threads: []pullrequest.Thread{{Acked: true}, {Resolved: true}}}}, false},
		"details not in yet": {detail{}, false},
	} {
		m, s := demoModel(t)
		pickKey(t, m, pr)
		r := m.selected()
		r.Threads, r.Comments = 0, 0
		m.details[pr] = &c.d
		flagged(m, pr)
		n := len(s.called)
		press(m, " ")
		if asked := m.picker != nil; asked != c.ask || ticked(m, pr) == c.ask {
			t.Errorf("%s: asked %v, ticked %v", name, asked, ticked(m, pr))
			continue
		}
		if !c.ask {
			continue
		}
		s.replies["github_acknowledge"] = "acknowledged 1"
		press(m, "enter")
		if len(s.called) == n || !strings.HasPrefix(s.lastOf("github_acknowledge"), "github_acknowledge acme/api 4127") || ticked(m, pr) {
			t.Errorf("%s: comments picked: called %q, ticked %v", name, s.called[n:], ticked(m, pr))
		}
	}

	const ticket = "linear:INV-31"
	m, s := demoModel(t)
	pickKey(t, m, ticket)
	m.selected().Ticket.Talk = "c9"
	flagged(m, ticket)
	press(m, " ")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "mark handled on INV-31") || !strings.Contains(v, "flag a__new") {
		t.Errorf("not asked which:\n%s", v)
	}
	press(m, "down", "enter")
	if !ticked(m, ticket) || s.times("linear_acknowledge") != 0 {
		t.Errorf("flag picked: %q, called %q", m.notes[ticket], s.called)
	}
}
