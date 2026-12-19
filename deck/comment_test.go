package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// c on a ticket's Discussion tab: comment mode; c on a comment: a reply
// in its thread (its first comment's id), the ticket fetched again; C: a
// new comment, no thread
func TestCommentTicket(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	showTab(m, tabDiscussion)
	talkOnKey(t, m, "c1")
	press(m, "c")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a reply to Carol") {
		t.Fatalf("no prompt for the reply: %+v", m.ask)
	}
	if view := ansi.Strip(m.viewAsk(160, 40)); !strings.Contains(view, "Two customers") {
		t.Fatalf("what it answers not shown:\n%s", view)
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
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") {
		t.Fatalf("C: %+v", m.ask)
	}
	typed(m, "Shipped")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "linear_comment INV-31 Shipped ") {
		t.Errorf("C, called: %q", s.called)
	}
}

// c on a pull request's review summary in comment mode: a comment quoting
// it, its author mentioned; nothing to put the cursor on: c a new comment
func TestCommentPR(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	m.View()
	at := -1
	for i, st := range m.paneStops {
		if strings.HasPrefix(st.reply.quote, "Rounding belongs") {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("bob's review: nothing to answer")
	}
	m.talkTo(at)
	m.View()
	press(m, "c")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.viewAsk(160, 40)), "Rounding belongs") {
		t.Fatalf("bob's review not answered: %+v", m.ask)
	}
	typed(m, "Done")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "github_comment acme/api 4127 > Rounding belongs to the currency: one change before it goes.\n\n@bob Done ") {
		t.Errorf("called: %q", s.called)
	}
	d.Threads, d.Comments, d.Reviews = nil, nil, nil
	m.talk = nil
	m.gen++
	m.View()
	press(m, "c")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") || m.talk != nil {
		t.Errorf("nothing to answer: ask %+v", m.ask)
	}
}

// What c answers: an open thread, when last said in, its card without my
// draft reply (nor it counted as more on GitHub); a bot's comment quoted,
// its author not mentioned
func TestThreadAnswer(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	th := thread{ID: "t2", Path: "b.rb", Author: "eve", Body: "nit", At: at.Add(-time.Hour), Replies: 2,
		Comments: []comment{{At: at.Add(time.Minute)}, {Author: "me", Body: "my draft reply", At: at.Add(time.Hour), Draft: true}}}
	got := threadAnswer(th)
	if got.thread != "t2" || !got.at.Equal(at.Add(time.Minute)) {
		t.Errorf("%+v", got)
	}
	if card := ansi.Strip(strings.Join(got.card(80, time.Now()), "\n")); strings.Contains(card, "my draft reply") || strings.Contains(card, "more on GitHub") {
		t.Errorf("my draft reply shown, or counted as more:\n%s", card)
	}
	bot, ok := toldAnswer("risk-bot", "", "Risk: low", true, at)
	if !ok || bot.label != "risk-bot: Risk: low" || bot.by != "" {
		t.Errorf("a bot's: %+v", bot)
	}
	if q := quoted(bot, "Thanks"); q != "> Risk: low\n\nThanks" {
		t.Errorf("a bot quoted: %q", q)
	}
	if dave, _ := toldAnswer("dave", "", "ok?", false, at); dave.quote != "ok?" || dave.by != "dave" {
		t.Errorf("a person's: %+v", dave)
	}
}

// A picker's item too long for it (a path, no space to wrap at): cut, on
// its own line still, its note after it
func TestPickerCuts(t *testing.T) {
	m, _ := demoModel(t)
	long := "app/javascript/" + strings.Repeat("modules/", 20) + "useThing.spec.tsx:72, bob: why?"
	m.picker = newPicker(nil, "x: reply to", []pickItem{{label: long, value: "0", note: "1h ago"}, {label: "short", value: "1"}}, false, nil)
	view := ansi.Strip(m.viewPicker(120))
	if !strings.Contains(view, "\n "+gHexagonOn+" app/javascript/") || !strings.Contains(view, "…  1h ago") || !strings.Contains(view, gHexagon+" short") {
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

// C, the discussion not fetched yet: a new comment all the same
func TestCommentNotFetched(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	delete(m.tickets, "INV-31")
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a new comment") {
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
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	typed(m, "On it")
	press(m, "enter")
	if !slices.Contains(s.reran, "linear-projects --ticket INV-31 linear-issues") || len(m.syncing) != 0 {
		t.Errorf("reran %q, held %v", s.reran, m.syncing)
	}
	pickKey(t, m, "pr:acme/api#4127")
	s.reran = nil
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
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
