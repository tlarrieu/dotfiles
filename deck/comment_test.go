package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// c on a ticket: its threads to reply in, the latest first (Enter: it),
// written, posted in it (its first comment's id), the ticket fetched
// again; c, ctrl+p: a new comment, no thread
func TestCommentTicket(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	older := ticketComment{ID: "c0", Body: "First things first", CreatedAt: m.now.Add(-2 * time.Hour)}
	older.Author.Name = "Erin"
	d.Comments = append([]ticketComment{older}, d.Comments...)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	press(m, "tab", "c")
	if m.picker != nil || m.ask == nil || len(m.ask.replies) != 2 || !strings.Contains(ansi.Strip(m.ask.heading), "a reply to Carol") {
		t.Fatalf("no prompt for the reply to the latest: %+v", m.ask)
	}
	// The latest in full above the input, its thread's replies too;
	// ctrl+n: the older one instead, ctrl+p: back
	view := ansi.Strip(m.viewAsk(160, 40))
	if !strings.Contains(view, "Two customers") || !strings.Contains(view, "1/2") || strings.Contains(view, "First things first") {
		t.Fatalf("the latest not shown:\n%s", view)
	}
	press(m, "ctrl+n")
	if view := ansi.Strip(m.viewAsk(160, 40)); !strings.Contains(view, "First things first") || !strings.Contains(view, "a reply to Erin") {
		t.Fatalf("ctrl+n, the older not shown:\n%s", view)
	}
	press(m, "ctrl+n", "ctrl+p") // (none older: as it was)
	typed(m, "Fixed")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_comment INV-31 Fixed c1") {
		t.Errorf("called: %q", s.called)
	}
	if s.last(s.called) != "linear_issue INV-31" || !strings.Contains(m.note, "INV-31: replied") {
		t.Errorf("not fetched again (%q), note %q", s.called, m.note)
	}
	press(m, "c", "ctrl+p") // (a new comment: newer than the latest)
	if m.picker != nil || m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") {
		t.Fatalf("c, ctrl+p: picker %v, ask %+v", m.picker != nil, m.ask)
	}
	typed(m, "Shipped")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_comment INV-31 Shipped ") {
		t.Errorf("c, ctrl+p, called: %q", s.called)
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
	if m.ask == nil {
		t.Fatal("no prompt")
	}
	var labels []string
	for _, a := range m.ask.replies {
		labels = append(labels, a.label)
	}
	if len(labels) != 3 || !strings.HasPrefix(labels[0], "dave: Deploying") ||
		!strings.HasPrefix(labels[1], "app/models/money.rb:31, bob: Shouldn't this live in the currency, not Money?") ||
		!strings.HasPrefix(labels[2], "bob: Rounding belongs") {
		t.Fatalf("answers, the latest first: %q", labels)
	}
	press(m, "ctrl+n", "ctrl+n") // bob's review, quoted
	if view := ansi.Strip(m.viewAsk(160, 40)); !strings.Contains(view, "Rounding belongs") || !strings.Contains(view, "3/3") {
		t.Fatalf("bob's review not shown:\n%s", view)
	}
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
// in), the comments (a bot's: its author not to mention); my drafts not
// (a thread my pending review started, a draft reply in another's)
func TestPRAnswers(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	d := &detail{
		Threads: []thread{
			{ID: "t1", Path: "a.rb", Line: 3, Author: "bob", Body: "why?", At: at},
			{ID: "t2", Path: "b.rb", Author: "eve", Body: "nit", At: at.Add(-time.Hour), Replies: 2,
				Comments: []comment{{At: at.Add(time.Minute)}, {Author: "me", Body: "my draft reply", At: at.Add(time.Hour), Draft: true}}},
			{ID: "t3", Path: "c.rb", Body: "done", At: at, Resolved: true},
			{Path: "d.rb", Body: "no id", At: at},
			{ID: "t4", Path: "e.rb", Author: "me", Body: "my draft", At: at, Draft: true},
		},
		Comments: []comment{{Author: "risk-bot", Bot: true, Body: "Risk: low", At: at}, {Author: "dave", Body: "ok?", At: at}},
	}
	got := prAnswers(d)
	if len(got) != 4 || got[0].label != "a.rb:3, bob: why?" || got[1].thread != "t2" || !got[1].at.Equal(at.Add(time.Minute)) ||
		got[2].label != "risk-bot: Risk: low" || got[2].by != "" || got[3].quote != "ok?" || got[3].by != "dave" {
		t.Errorf("%+v", got)
	}
	if card := ansi.Strip(strings.Join(got[1].card(80, time.Now()), "\n")); strings.Contains(card, "my draft reply") || strings.Contains(card, "more on GitHub") {
		t.Errorf("my draft reply shown, or counted as more:\n%s", card)
	}
	if q := quoted(got[2], "Thanks"); q != "> Risk: low\n\nThanks" {
		t.Errorf("a bot quoted: %q", q)
	}
}

// A picker's item too long for it (a path, no space to wrap at): cut, on
// its own line still, its note after it
func TestPickerCuts(t *testing.T) {
	m, _ := demoModel(t)
	long := "app/javascript/" + strings.Repeat("modules/", 20) + "useThing.spec.tsx:72, bob: why?"
	m.picker = newPicker(nil, "x: reply to", []pickItem{{label: long, value: "0", note: "1h ago"}, {label: "short", value: "1"}}, false, nil)
	view := ansi.Strip(m.viewPicker(120))
	if !strings.Contains(view, "\n   "+gHexagonOn+" app/javascript/") || !strings.Contains(view, "…  1h ago") || !strings.Contains(view, gHexagon+" short") {
		t.Errorf("not cut on its line:\n%s", view)
	}
}

// A reply's answer too long for the room: as much as fits, the lines left
// told; a thread at its end, ctrl+u, ctrl+d scrolling it
func TestReplyScrolls(t *testing.T) {
	m, _ := demoModel(t)
	long := strings.TrimSpace(strings.Repeat("A line of it\n\n", 40))
	thread := answer{label: "a.rb:1, bob: long", thread: "t1", card: func(width int, now time.Time) []string {
		return saidLines(said{Author: "bob", Body: long + "\n\nThe end", At: now}, width, now, 1000)
	}}
	m.ask = &ask{input: promptInput(""), plain: true, replies: []answer{thread}, scroll: -1}
	view := ansi.Strip(m.viewAsk(120, 30))
	if n := strings.Count(view, "\n"); n > 30 || !strings.Contains(view, "The end") || !strings.Contains(view, "├┄") || !strings.Contains(view, "↑ ") {
		t.Fatalf("not at its end, in %d lines:\n%s", n, view)
	}
	press(m, "ctrl+u")
	if view := ansi.Strip(m.viewAsk(120, 30)); strings.Contains(view, "The end") || !strings.Contains(view, "├┄") || !strings.Contains(view, "↓ ") {
		t.Fatalf("ctrl+u, not scrolled up:\n%s", view)
	}
}

// A reply's answer: as much of it as fits over the input, the room the
// people to mention take kept under it; listed, there, growing down, the
// input where it was
func TestReplyFillsTheRoom(t *testing.T) {
	m, _ := demoModel(t)
	long := strings.TrimSpace(strings.Repeat("A line of it\n\n", 40))
	answerIt := answer{label: "bob: long", card: func(width int, now time.Time) []string {
		return saidLines(said{Author: "bob", Body: long, At: now}, width, now, 1000)
	}}
	people := []person{{handle: "bob", name: "Bob", insert: "@bob"}, {handle: "bea", name: "Béa", insert: "@bea"}}
	m.ask = &ask{input: promptInput(""), plain: true, replies: []answer{answerIt}, scroll: -1,
		people: func() []person { return people }}
	m.ask.input.Focus()
	inputRow := func() (int, []string) {
		lines := strings.Split(ansi.Strip(m.viewAsk(120, 30)), "\n")
		for i, l := range lines {
			if strings.Contains(l, "❯") {
				return i, lines
			}
		}
		return -1, lines
	}
	at, lines := inputRow()
	if shown := strings.Count(strings.Join(lines, "\n"), "A line of it"); len(lines) > 30 || shown < 5 {
		t.Fatalf("%d lines of it shown, in %d:\n%s", shown, len(lines), strings.Join(lines, "\n"))
	}
	typed(m, "@b")
	now, lines := inputRow()
	listed := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "@bea") })
	if now != at || listed < now || len(lines) > 30 {
		t.Errorf("the input at %d, was %d; listed at %d, under it:\n%s", now, at, listed, strings.Join(lines, "\n"))
	}
}

// c, the discussion not fetched yet: a new comment at once, so told
func TestCommentNotFetched(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	delete(m.tickets, "INV-31")
	press(m, "c")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") || !strings.Contains(m.note, "not fetched yet") {
		t.Fatalf("not a new comment: %+v %q", m.ask, m.note)
	}
}

// A comment posted, edited: its row's trackers rerun behind (it held no
// longer), its details fetched again
func TestCommentReruns(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	press(m, "tab", "c")
	typed(m, "On it")
	press(m, "enter")
	if !slices.Contains(s.reran, "linear-projects --ticket INV-31 linear-issues") || len(m.syncing) != 0 {
		t.Errorf("reran %q, held %v", s.reran, m.syncing)
	}
	pickKey(t, m, "pr:acme/api#4127")
	s.reran = nil
	press(m, "c", "ctrl+p")
	typed(m, "Done")
	press(m, "enter")
	if !slices.Contains(s.reran, "merge-queue") {
		t.Errorf("a pull request's, reran %q", s.reran)
	}
}

// An agent's change, as its hook tells it: the details of its rows, and
// of the tickets it named, fetched again at once; others' not
func TestTouched(t *testing.T) {
	m, _ := demoModel(t)
	var mine, named, other *ticketDetail
	for _, r := range m.rows {
		if r.Ticket == nil {
			continue
		}
		d := m.tickets[r.Ticket.ID]
		if d == nil {
			continue
		}
		d.static, d.at = false, m.now
		switch r.Ticket.ID {
		case "INV-31":
			r.Session, mine = "s9", d
		case "INV-12":
			named = d
		case "INV-29":
			other = d
		}
	}
	if mine == nil || named == nil || other == nil {
		t.Fatal("demo tickets missing")
	}
	m.Update(touchedMsg{session: "s9", kind: "linear", tickets: []string{"INV-12"}})
	if !mine.at.Before(m.now.Add(-time.Hour)) || !named.at.Before(m.now.Add(-time.Hour)) {
		t.Errorf("not stale: its own %v, named %v", mine.at, named.at)
	}
	if !other.at.Equal(m.now) {
		t.Errorf("another's stale: %v", other.at)
	}
}
