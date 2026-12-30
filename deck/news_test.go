package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

func TestNewsIn(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	d := &detail{
		Threads: []thread{
			{ID: "waits", Author: "bob", At: at(-9)},
			{ID: "answered", Author: "bob", Comments: []comment{{Mine: true}}},
			{ID: "again", Mine: true, Comments: []comment{{Author: "bob"}}},
			{ID: "mine", Mine: true}, {ID: "resolved", Resolved: true}, {ID: "acked", Acked: true}, {ID: "draft", Draft: true}},
		Comments: []comment{
			{ID: "before", Body: "x", At: at(-8)}, {ID: "me", Body: "x", Mine: true, At: at(-7)},
			{ID: "after", Body: "x", At: at(-6)}, {ID: "acked", Body: "x", Acked: true, At: at(-1)}, {ID: "blank", Body: "<!-- bot -->\n", At: at(-1)}},
		Reviews: []review{
			{ID: "said", State: "COMMENTED", Body: "x", At: at(-5)}, {ID: "approved", State: "APPROVED", At: at(-1)},
			{ID: "old", State: "APPROVED", At: at(-5)}, {ID: "empty", State: "COMMENTED", At: at(-1)}, {ID: "own", State: "APPROVED", Mine: true, At: at(-1)}},
		History: []pushed{{Kind: "commit", Oid: "old", Author: "bob", At: at(-5)}, {Kind: "commit", Oid: "new", Author: "bob", At: at(-1)},
			{Kind: "commit", Oid: "own", Author: "me", At: at(-1)}},
	}
	ids := func(n news) string {
		var out []string
		for _, t := range n.waiting.Threads {
			out = append(out, t.ID)
		}
		for _, c := range n.waiting.Comments {
			out = append(out, c.ID)
		}
		for _, r := range n.waiting.Reviews {
			out = append(out, r.ID)
		}
		out = append(out, "|")
		for _, r := range n.fresh.Reviews {
			out = append(out, r.ID)
		}
		for _, h := range n.fresh.History {
			out = append(out, h.Oid)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		name   string
		since  time.Time
		pushes bool
		want   string
		count  int
	}{
		{"mine", at(-2), false, "waits again after said | approved", 5},
		{"a review", at(-2), true, "waits again after said | approved new", 6},
		{"never read", time.Time{}, true, "waits again after said |", 4},
	} {
		n := newsIn(d, c.since, c.pushes, "me")
		if got := ids(n); got != c.want || n.count() != c.count {
			t.Errorf("%s: %q (%d), want %q (%d)", c.name, got, n.count(), c.want, c.count)
		}
	}
	for _, b := range []string{"", " \n", "x", "<!-- a -->", "<!-- a --> <!-- b -->\n", "<!-- a -->x", "<!-- open", "---\n_footer_", "x\n---\n_footer_"} {
		if says(b) != (cleanBody(b) != "") {
			t.Errorf("%q: says %v", b, says(b))
		}
	}
}

// newsModel: a review, bob's thread open on it, looked at an hour ago; on a row
// beside it
func newsModel(t *testing.T) (*model, *board.Row) {
	m, _ := demoModel(t)
	resize(m, 160, 50)
	pickKey(t, m, "pr:acme/api#4120")
	r := m.selected()
	press(m, "k")
	m.details[detailKey(r)] = &detail{
		Threads: []thread{{ID: "t1", Comment: "k1", Path: "rate.rb", Line: 3, Author: "bob", Body: "Why round here?", At: m.now.Add(-3 * time.Hour)}},
		Reviews: []review{{ID: "r1", Author: "carol", State: "APPROVED", At: m.now.Add(-time.Minute)}},
		History: []pushed{{Kind: "commit", Oid: "abc1234", Headline: "Round once", Author: "bob", At: m.now.Add(-2 * time.Minute)}},
		fetched: fetched{static: true}}
	r.Said = m.now.Add(-time.Minute).Unix()
	m.seen[r.Key] = seenMark{m.now.Add(-time.Hour), "1"}
	return m, r
}

func tick(m *model, d time.Duration) { m.Update(clockMsg(m.now.Add(d))) }

func TestNewsTab(t *testing.T) {
	m, r := newsModel(t)
	pickKey(t, m, r.Key)
	press(m, "k", "j")
	if m.shownTab() != tabNews {
		t.Fatalf("landed on %d", m.shownTab())
	}
	v := screen(m)
	wantIn(t, v, "Still open", "Why round here?", "New since 1h ago · space: seen", "carol", "pushed a commit", "Round once")
	for _, c := range []struct {
		key string
		tab int
	}{{"«", tabActivity}, {"2", tabNews}, {"1", tabMain}, {"2", tabNews}, {"2", tabActivity}, {"1", tabMain}, {"2", tabActivity}, {"2", tabNews}} {
		press(m, c.key)
		if m.shownTab() != c.tab || slices.Contains(m.tabOrder(r), tabActivity) && slices.Contains(m.tabOrder(r), tabNews) {
			t.Fatalf("%s: on %d, want %d of %v", c.key, m.shownTab(), c.tab, m.tabOrder(r))
		}
	}
	press(m, "2")
	wantIn(t, screen(m), gUnseen+" Activity")
	press(m, "k", "j")
	if m.shownTab() != tabNews {
		t.Errorf("back on it: %d", m.shownTab())
	}
	_ = screen(m)
	press(m, "c")
	if !m.talkOn() || m.paneStops[m.talkAt()].key != "k1" {
		t.Fatalf("c: not on its thread, %+v", m.paneStops)
	}
	press(m, "j")
	if at := m.talkAt(); m.paneStops[at].key != "r1" || m.paneStops[at].group == m.paneStops[0].group {
		t.Errorf("j: on %+v", m.paneStops[at])
	}
	press(m, "esc", "C")
	if m.ask == nil || m.ask.talk == nil || !m.ask.talk.new {
		t.Error("C: no new comment")
	}
}

// Looked at: new still. space: seen, then what waits acknowledged
func TestNewsSeen(t *testing.T) {
	m, r := newsModel(t)
	s := m.sh
	called := 0
	m.sh = func(name string, args ...string) (string, error) {
		if name == "github_acknowledge" {
			called++
		}
		return s(name, args...)
	}
	pickKey(t, m, r.Key)
	tick(m, time.Minute)
	press(m, "k", "j")
	if !m.unseen(r) || m.newsOf(r).count() != 3 {
		t.Fatalf("looked at, seen: %d", m.newsOf(r).count())
	}
	press(m, " ")
	n := m.newsOf(r)
	if m.unseen(r) || n.new || n.count() != 1 || len(n.waiting.Threads) != 1 || called != 0 {
		t.Fatalf("space: unseen %v, %d left, %d acknowledged", m.unseen(r), n.count(), called)
	}
	if v := screen(m); strings.Contains(v, "space: seen") || !strings.Contains(v, "Why round here?") {
		t.Errorf("its News tab, seen:\n%s", v)
	}
	d := m.details[detailKey(r)] // a push meanwhile, the cursor on it: new again
	d.History = append(d.History, pushed{Kind: "commit", Oid: "def5678", Headline: "Again", Author: "bob", At: m.now.Add(time.Second)})
	if n := m.newsOf(r); !m.unseen(r) || len(n.fresh.History) != 1 {
		t.Errorf("a push since: %+v", n.fresh)
	}
	tick(m, time.Minute)
	press(m, " ", " ")
	if called != 1 {
		t.Errorf("space twice: %d acknowledged", called)
	}
}

// A reply or a comment posted, a review submitted: seen; not when it fails, nor
// for what comes as it's sent
func TestNewsAnswered(t *testing.T) {
	for name, c := range map[string]struct {
		helper string
		send   func(m *model, r *board.Row) tea.Cmd
	}{
		"a reply":   {"github_draft_reply", func(m *model, r *board.Row) tea.Cmd { return m.draftReply(r, nil, "t1", "Because") }},
		"a comment": {"github_comment", func(m *model, r *board.Row) tea.Cmd { return m.sendComment(r, nil, "Because") }},
		"a review":  {"github_submit_review", func(m *model, r *board.Row) tea.Cmd { return m.postReview(r, r, "APPROVE", "", "") }},
	} {
		m, r := newsModel(t)
		sh := m.sh
		fails := true
		m.sh = func(helper string, args ...string) (string, error) {
			if helper == c.helper && fails {
				return "", errors.New("no")
			}
			return sh(helper, args...)
		}
		was := m.seen[r.Key]
		drain(m, c.send(m, r))
		if m.seen[r.Key] != was {
			t.Errorf("%s, failed: seen", name)
		}
		fails = false
		sent := m.now
		cmd := c.send(m, r)
		m.now = m.now.Add(time.Minute)
		drain(m, cmd)
		if got := m.seen[r.Key]; !got.at.Equal(sent) || got.sig != rowActivity(r) {
			t.Errorf("%s: %+v, not seen as sent (%v)", name, got, sent)
		}
	}
}

// None: the Activity tab. Some coming as I read it: not put in its place; all
// read: back to it
func TestNewsNone(t *testing.T) {
	m, r := newsModel(t)
	some := m.details[detailKey(r)]
	m.details[detailKey(r)] = &detail{fetched: fetched{static: true}}
	press(m, "j")
	if press(m, "2"); m.shownTab() != tabActivity {
		t.Fatalf("on %d", m.shownTab())
	}
	m.details[detailKey(r)] = some
	if tick(m, time.Second); m.shownTab() != tabActivity {
		t.Errorf("put under me: on %d", m.shownTab())
	}
	press(m, "2")
	some.Threads = nil
	if press(m, " "); m.shownTab() != tabActivity {
		t.Errorf("all read: on %d", m.shownTab())
	}
}

// quiet: a demo pull request with nothing waiting on me: its Activity tab, no
// news in its place
func quiet(m *model, key string) {
	d := m.details[key]
	for i := range d.Reviews {
		d.Reviews[i].Acked = true
	}
	for i := range d.Comments {
		d.Comments[i].Acked = true
	}
}
