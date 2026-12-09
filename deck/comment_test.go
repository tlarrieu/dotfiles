package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// c on a ticket: its threads to reply in, the latest first (Enter: it),
// written, posted in it (its first comment's id), the ticket fetched
// again; C: a new comment, no thread
func TestCommentTicket(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	older := ticketComment{ID: "c0", Body: "First things first", CreatedAt: m.now.Add(-2 * time.Hour)}
	older.Author.Name = "Erin"
	d.Comments = append([]ticketComment{older}, d.Comments...)
	press(m, "tab", "c")
	if m.picker == nil || len(m.picker.items) != 2 || !strings.Contains(m.picker.items[0].label, "Carol: Two customers") ||
		!strings.Contains(m.picker.items[1].label, "Erin") {
		t.Fatalf("picker: %+v", m.picker)
	}
	press(m, "enter") // the latest
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a reply to Carol") {
		t.Fatalf("no prompt for the reply: %+v", m.ask)
	}
	typed(m, "Fixed")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_comment INV-31 Fixed c1") {
		t.Errorf("called: %q", s.called)
	}
	if s.last(s.called) != "linear_issue INV-31" || !strings.Contains(m.note, "INV-31: replied") {
		t.Errorf("not fetched again (%q), note %q", s.called, m.note)
	}
	press(m, "C")
	if m.picker != nil || m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") {
		t.Fatalf("C: picker %v, ask %+v", m.picker != nil, m.ask)
	}
	typed(m, "Shipped")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_comment INV-31 Shipped ") {
		t.Errorf("C, called: %q", s.called)
	}
}

// c on a pull request: its open threads (a reply in each), its
// conversation's comments and reviews' summaries (quoted, their author
// mentioned), the latest first; nothing to answer: a new comment
func TestCommentPR(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	d.Threads[0].ID = "t1"
	press(m, "tab", "c")
	if m.picker == nil {
		t.Fatal("no picker")
	}
	var labels []string
	for _, it := range m.picker.items {
		labels = append(labels, it.label)
	}
	if len(labels) != 3 || !strings.HasPrefix(labels[0], "dave: Deploying") ||
		!strings.HasPrefix(labels[1], "app/models/money.rb:31, bob: Shouldn't this live in the currency, not Money?") ||
		!strings.HasPrefix(labels[2], "bob: Rounding belongs") {
		t.Fatalf("answers, the latest first: %q", labels)
	}
	for i, l := range labels { // bob's review, quoted
		if strings.HasPrefix(l, "bob: Rounding belongs") {
			for range i {
				press(m, "down")
			}
		}
	}
	press(m, "enter")
	typed(m, "Done")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "github_comment acme/api 4127 > Rounding belongs to the currency: one change before it goes.\n\n@bob Done ") {
		t.Errorf("called: %q", s.called)
	}
	d.Threads, d.Comments, d.Reviews = nil, nil, nil
	press(m, "c")
	if m.picker != nil || m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") {
		t.Errorf("nothing to answer: picker %v, ask %+v", m.picker != nil, m.ask)
	}
}

// A pull request's answers: its open threads with an id (when last said
// in), the comments (a bot's: its author not to mention)
func TestPRAnswers(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	d := &detail{
		Threads: []thread{
			{ID: "t1", Path: "a.rb", Line: 3, Author: "bob", Body: "why?", At: at},
			{ID: "t2", Path: "b.rb", Author: "eve", Body: "nit", At: at.Add(-time.Hour), Comments: []comment{{At: at.Add(time.Minute)}}},
			{ID: "t3", Path: "c.rb", Body: "done", At: at, Resolved: true},
			{Path: "d.rb", Body: "no id", At: at},
		},
		Comments: []comment{{Author: "risk-bot", Bot: true, Body: "Risk: low", At: at}, {Author: "dave", Body: "ok?", At: at}},
	}
	got := prAnswers(d)
	if len(got) != 4 || got[0].label != "a.rb:3, bob: why?" || got[1].thread != "t2" || !got[1].at.Equal(at.Add(time.Minute)) ||
		got[2].label != "risk-bot: Risk: low" || got[2].by != "" || got[3].quote != "ok?" || got[3].by != "dave" {
		t.Errorf("%+v", got)
	}
	if q := quoted(got[2], "Thanks"); q != "> Risk: low\n\nThanks" {
		t.Errorf("a bot quoted: %q", q)
	}
}
