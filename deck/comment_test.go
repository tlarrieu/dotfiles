package main

import (
	"deck/glyphs"
	"deck/pullrequest"
	"deck/ui"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// c on a comment replies in its thread (its first comment's id); C starts a
// new one
func TestCommentTicket(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	resize(m, 160, 40)
	showTab(m, tabActivity)
	talkOnKey(t, m, "c1")
	press(m, "c")
	if m.ask == nil || ansi.Strip(m.ask.lead) != "reply on " || m.ask.talk == nil {
		t.Fatalf("no prompt for the reply: %+v", m.ask)
	}
	view := screen(m)
	said, box := strings.Index(view, "Two customers"), strings.Index(view, glyphs.Comment+"  a comment, in markdown")
	if said < 0 || box < said {
		t.Fatalf("its box not under what it answers:\n%s", view)
	}
	typed(m, "Fixed")
	press(m, "enter")
	if s.times("linear_comment INV-31 Fixed c1") == 0 {
		t.Errorf("called: %q", s.called)
	}
	if s.last(s.called) != "linear_issue INV-31" || m.note != "" || len(s.told) > 0 {
		t.Errorf("not fetched again (%q), note %q", s.called, m.note)
	}
	press(m, "d")
	if m.ask == nil || ansi.Strip(m.ask.lead) != "comment on " {
		t.Fatalf("C: %+v", m.ask)
	}
	typed(m, "Shipped")
	press(m, "enter")
	if s.times("linear_comment INV-31 Shipped ") == 0 {
		t.Errorf("C, called: %q", s.called)
	}
	m.tickets["INV-31"] = d
	d.at, d.err = m.now, ""
	s.replies["linear_comment"] = "!timed out"
	talkOnKey(t, m, "c1")
	press(m, "c")
	typed(m, "Long reply")
	press(m, "enter")
	if m.ask != nil || !strings.Contains(s.last(s.failed), "not posted: timed out") {
		t.Fatalf("failing: %q", s.last(s.failed))
	}
	m.tickets["INV-31"] = d
	d.at, d.err = m.now, ""
	talkOnKey(t, m, "c1")
	press(m, "c")
	if m.ask == nil || m.ask.Input.Value() != "Long reply" {
		t.Errorf("not taken: its text lost: %+v", m.ask)
	}
}

// c on a review's summary quotes it, mentioning its author
func TestCommentPR(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	showTab(m, tabActivity)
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
	if m.ask == nil || m.ask.talk == nil {
		t.Fatalf("bob's review not answered")
	}
	typed(m, "Done")
	press(m, "enter")
	if s.times("github_comment acme/api 4127 > Rounding belongs to the currency: one change before it goes.\n\n@bob Done") == 0 {
		t.Errorf("called: %q", s.called)
	}
	d.Threads, d.Comments, d.Reviews = nil, nil, nil
	m.talk = nil
	m.gen++
	m.View()
	press(m, "c")
	if m.ask == nil || ansi.Strip(m.ask.lead) != "comment on " || m.talk != nil {
		t.Errorf("nothing to answer: ask %+v", m.ask)
	}
}

// c answers an open thread, when last said in (my draft reply not counted);
// a bot's comment is quoted, its author not mentioned.
func TestThreadAnswer(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	th := pullrequest.Thread{ID: "t2", Path: "b.rb", Author: "eve", Body: "nit", At: at.Add(-time.Hour), Replies: 2,
		Comments: []pullrequest.Comment{{At: at.Add(time.Minute)}, {Author: "me", Body: "my draft reply", At: at.Add(time.Hour), Draft: true}}}
	got := threadAnswer(th)
	if got.thread != "t2" || !got.at.Equal(at.Add(time.Minute)) {
		t.Errorf("%+v", got)
	}
	bot, ok := toldAnswer("risk-bot", "Risk: low", true, at)
	if !ok || bot.by != "" {
		t.Errorf("a bot's: %+v", bot)
	}
	if q := quoted(bot, "Thanks"); q != "> Risk: low\n\nThanks" {
		t.Errorf("a bot quoted: %q", q)
	}
	if dave, _ := toldAnswer("dave", "ok?", false, at); dave.quote != "ok?" || dave.by != "dave" {
		t.Errorf("a person's: %+v", dave)
	}
}

// Quoted whole: its paragraphs, nested list and code as written
func TestQuotedWhole(t *testing.T) {
	body := "Looks good.\r\nOne doubt:\r\n\r\n- I click\r\n  - it fails\r\n- I click again\r\n\r\n```ruby\r\ndef pay\r\n  retry\r\nend\r\n```\r\n\r\nTwice sent?"
	want := "> Looks good.\n> One doubt:\n>\n> - I click\n>   - it fails\n> - I click again\n>\n> ```ruby\n> def pay\n>   retry\n> end\n> ```\n>\n> Twice sent?\n\n@dave No"
	if q := quoted(answer{quote: body, by: "dave"}, "No"); q != want {
		t.Errorf("got:\n%s\nwant:\n%s", q, want)
	}
}

// A picker's item too long for it (a path, no space to wrap at): cut, on
// its own line still, its note after it
func TestPickerCuts(t *testing.T) {
	m, _ := demoModel(t)
	long := "app/javascript/" + strings.Repeat("modules/", 20) + "useThing.spec.tsx:72, bob: why?"
	m.picker = newPicker(nil, "x: reply to", []ui.PickItem{{Label: long, Value: "0", Note: "1h ago"}, {Label: "short", Value: "1"}}, false, nil)
	view := ansi.Strip(m.viewPicker(120))
	if !strings.Contains(view, "\n "+glyphs.HexagonOn+" app/javascript/") || !strings.Contains(view, "…  1h ago") || !strings.Contains(view, glyphs.Hexagon+" short") {
		t.Errorf("not cut on its line:\n%s", view)
	}
}

// The dialog keeps room under the input for the people to mention; the list
// grows down, the input staying where it was.
func TestAskListsUnder(t *testing.T) {
	m, _ := demoModel(t)
	people := []ui.Person{{Handle: "bob", Name: "Bob", Insert: "@bob"}, {Handle: "bea", Name: "Béa", Insert: "@bea"}}
	m.ask = &ask{Prompt: ui.Prompt{Input: ui.NewInput(""), People: func() []ui.Person { return people }}, plain: true}
	m.ask.Input.Focus()
	inputRow := func() (int, []string) {
		lines := strings.Split(ansi.Strip(m.viewAsk(120, 30)), "\n")
		for i, l := range lines {
			if strings.Contains(l, "❯") {
				return i, lines
			}
		}
		return -1, lines
	}
	at, _ := inputRow()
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
	showTab(m, tabActivity)
	m.View()
	press(m, "d")
	if m.ask == nil || ansi.Strip(m.ask.lead) != "comment on " {
		t.Fatalf("not a new comment: %+v %q", m.ask, m.note)
	}
}

// A posted or edited comment reruns its row's trackers behind it (it held no
// longer), and fetches its details again.
func TestCommentReruns(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	d.static, d.at = false, m.now
	showTab(m, tabActivity)
	m.View()
	press(m, "d")
	typed(m, "On it")
	press(m, "enter")
	if !slices.Contains(s.reran, "linear-projects --ticket INV-31 linear-issues") || len(m.syncing) != 0 {
		t.Errorf("reran %q, held %v", s.reran, m.syncing)
	}
	pickKey(t, m, "pr:acme/api#4127")
	s.reran = nil
	showTab(m, tabActivity)
	m.View()
	press(m, "d")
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
	m.Update(touchedMsg{session: "s9", tickets: []string{"INV-12"}})
	if !mine.old || !named.old {
		t.Errorf("not stale: its own %v, named %v", mine.old, named.old)
	}
	if other.old {
		t.Error("another's stale")
	}
}
