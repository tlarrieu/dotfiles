package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// stopText: what a stop's lines say, plain, on one line
func stopText(lines []string, s stop) string {
	var out []string
	for _, l := range lines[s.from:s.to] {
		out = append(out, strings.TrimSpace(ansi.Strip(l)))
	}
	return strings.Join(out, " ")
}

// Each comment of the Discussion tab a stop, on its own lines, in the
// order shown: a thread's comments one group, a review's summary, a
// comment each their own
func TestDiscussionStops(t *testing.T) {
	m, _ := demoModel(t)
	d := m.details["pr:acme/api#4127"]
	lines, stops := discussionStops(d, 100, m.now, time.Time{}, "")
	if len(stops) == 0 {
		t.Fatal("no stops")
	}
	for i, s := range stops {
		if s.from < 0 || s.to > len(lines) || s.from >= s.to || i > 0 && s.from < stops[i-1].to {
			t.Fatalf("stop %d out of place: %+v (after %+v)", i, s, stops[max(i-1, 0)])
		}
	}
	find := func(text string) stop {
		t.Helper()
		for _, s := range stops {
			if strings.Contains(stopText(lines, s), text) {
				return s
			}
		}
		t.Fatalf("no stop on %q", text)
		return stop{}
	}
	first, reply := find("Shouldn't this live"), find("Fair: moving it")
	if first.group != reply.group || first.key == reply.key || strings.Contains(stopText(lines, first), "Fair: moving it") {
		t.Errorf("a thread's comments: one group, a stop each: %+v %+v", first, reply)
	}
	if first.reply.thread == "" || reply.reply.thread != first.reply.thread {
		t.Errorf("a reply in a thread: in that thread: %+v %+v", first.reply, reply.reply)
	}
	summary := find("Rounding belongs to the currency")
	if summary.group == first.group || summary.reply.quote == "" || strings.Contains(stopText(lines, summary), "Shouldn't this live") {
		t.Errorf("a review's summary: its own stop, quoted: %+v", summary)
	}
	if deploy := find("Deploying this"); deploy.group == summary.group || deploy.reply.quote == "" {
		t.Errorf("a comment: its own group, quoted: %+v", deploy)
	}
	if resolved := find("backfill.rb:12"); resolved.to-resolved.from != 1 || !resolved.full {
		t.Errorf("a resolved thread: its line: %+v", resolved)
	}
	// Shaded inside its card: its borders left out
	if first.full || first.left != 5 || first.right != 3 || !summary.full || summary.left != 1 {
		t.Errorf("shade columns: thread %d,%d, summary %d,%d", first.left, first.right, summary.left, summary.right)
	}
}

// A review saying nothing but its threads: a stop on its head still, to
// hide it by, nothing to answer
func TestDiscussionStopsReviewHead(t *testing.T) {
	now := time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
	d := &detail{
		Reviews: []review{{ID: "r1", Author: "ana-ortiz", State: "COMMENTED", At: now.Add(-time.Hour), URL: "https://example.test/r1"}},
		Threads: []thread{{ID: "t1", Path: "app/sync.rb", Line: 18, Author: "ana-ortiz", Body: "Filter by provider", At: now.Add(-time.Hour), Resolved: true, Outdated: true, Review: "r1", Comment: "c1"}},
	}
	lines, stops := discussionStops(d, 100, now, time.Time{}, "")
	if len(stops) != 2 {
		t.Fatalf("its head and its thread: %+v", stops)
	}
	head := stops[0]
	if head.hide != "r1" || head.to-head.from != 1 || !strings.Contains(stopText(lines, head), "ana-ortiz") || head.reply.quote != "" || head.reply.thread != "" {
		t.Errorf("its head: a stop to hide it by, nothing to answer: %+v", head)
	}
	if stops[1].group == head.group {
		t.Errorf("its thread: a group of its own: %+v", stops[1])
	}
}

// The Code tab: a stop on each comment of the threads on its lines (those
// elsewhere: not shown)
func TestDiffStops(t *testing.T) {
	m, _ := demoModel(t)
	d := m.details["pr:acme/api#4127"]
	diff := parseDiff(sampleDiff)
	shown := func(th thread) bool { // (on its lines: else the Discussion tab's alone)
		for _, f := range diff.files {
			for _, h := range f.hunks {
				if f.path == th.Path && threadAt(th, h.lines) >= 0 {
					return true
				}
			}
		}
		return false
	}
	threads := append(slices.Clone(d.Threads), thread{ID: "T9", Comment: "K9", Path: diff.files[0].path, Line: 12, Side: "RIGHT", Author: "nora",
		Body: "Here, why?", At: m.now, Comments: []comment{{ID: "K10", Author: "omar", Body: "Because", At: m.now}}})
	lines, stops := diffTabStops(diff, threads, 100, m.now, time.Time{}, codeView{})
	keys := map[string]stop{}
	for _, s := range stops {
		if s.from < 0 || s.to > len(lines) || s.from >= s.to {
			t.Fatalf("stop out of place: %+v", s)
		}
		keys[s.key] = s
	}
	for _, th := range threads {
		if shown(th) && keys[cmpOr(th.Comment, th.ID)].to == 0 {
			t.Errorf("no stop on %s's thread", th.Path)
		}
	}
	first, reply := keys["K9"], keys["K10"]
	if first.group != reply.group || !strings.Contains(stopText(lines, first), "Here, why?") || !strings.Contains(stopText(lines, reply), "Because") ||
		strings.Contains(stopText(lines, first), "Because") {
		t.Errorf("a thread's comments: %q, %q", stopText(lines, first), stopText(lines, reply))
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// A ticket's comments: a stop each, a thread's replies its group, its
// link the ticket's, anchored
func TestTicketStops(t *testing.T) {
	d := &ticketDetail{fetched: fetched{static: true, at: time.Now()}}
	d.Comments = []ticketComment{
		{ID: "aaaa1111-22", Body: "Where does it stand?", CreatedAt: time.Now().Add(-2 * time.Hour)},
		{ID: "bbbb3333-44", ParentID: "aaaa1111-22", Body: "Almost there", CreatedAt: time.Now().Add(-time.Hour), Mine: true},
		{ID: "cccc5555-66", Body: "Another topic", CreatedAt: time.Now()},
	}
	d.Comments[0].Author.Name, d.Comments[1].Author.Name, d.Comments[2].Author.Name = "Nora", "Me", "Omar"
	lines, stops := ticketTalkStops(d, "https://linear.example/issue/T-1/x", 100, time.Now(), "", time.Time{})
	if len(stops) != 3 {
		t.Fatalf("%d stops", len(stops))
	}
	if stops[0].group != stops[1].group || stops[2].group == stops[0].group {
		t.Errorf("groups: %d %d %d", stops[0].group, stops[1].group, stops[2].group)
	}
	if !strings.Contains(stopText(lines, stops[1]), "Almost there") || strings.Contains(stopText(lines, stops[1]), "Where does it stand") {
		t.Errorf("reply's lines: %q", stopText(lines, stops[1]))
	}
	if stops[1].url != "https://linear.example/issue/T-1/x#comment-bbbb3333" || stops[1].edit == nil || stops[0].edit != nil {
		t.Errorf("link %q, mine %v, others' %v", stops[1].url, stops[1].edit != nil, stops[0].edit != nil)
	}
	if stops[1].reply.thread != "aaaa1111-22" {
		t.Errorf("a reply's answer: its thread, got %q", stops[1].reply.thread)
	}
}

// enter: the cursor on the first comment in sight; j, k, J, K, G move it;
// esc leaves; another tab leaves too
func TestTalkMode(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	if st := m.paneStops[m.talkAt()]; !m.talkOn() || st.to <= m.paneFrom || st.from >= m.paneTo || m.talkAt() == 0 {
		t.Fatalf("enter: on %v, at %d: not the first in sight (the tab at its end, its first out of it)", m.talkOn(), m.talkAt())
	}
	press(m, "g", "g")
	m.View()
	stops := m.paneStops
	m.View()
	press(m, "j")
	m.View()
	next := talkStep(stops, 0, 1) // (the next open one, see talkable)
	if m.talkAt() != next || next < 1 {
		t.Fatalf("j: at %d, not %d", m.talkAt(), next)
	}
	press(m, "J")
	m.View()
	at := m.talkAt()
	if at <= next || stops[at].group == stops[next].group || stops[at-1].group == stops[at].group {
		t.Fatalf("J: at %d (groups %v)", at, stops[at].group)
	}
	press(m, "K")
	m.View()
	if back := m.talkAt(); stops[back].group != stops[next].group || back > next || back > 0 && stops[back-1].group == stops[back].group {
		t.Fatalf("K: at %d", back)
	}
	press(m, "G")
	m.View()
	if last := talkLast(stops); m.talkAt() != last {
		t.Fatalf("G: at %d, not the last open one (%d of %d)", m.talkAt(), last, len(stops))
	}
	press(m, "g", "g")
	m.View()
	if m.talkAt() != 0 {
		t.Fatalf("gg: at %d", m.talkAt())
	}
	press(m, "esc")
	if m.talk != nil {
		t.Fatal("esc: still on")
	}
	talkIn(m)
	m.View()
	press(m, "ctrl+tab")
	m.View()
	if m.talkOn() {
		t.Fatal("another tab: still on")
	}
}

// j, k, J, K: onto open comments, drafts alone, resolved threads, hidden
// comments passed
func TestTalkSkipsFolded(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	folded := 0
	for _, s := range m.paneStops {
		folded += boolInt(!talkable(s))
	}
	if folded == 0 {
		t.Fatal("the demo has no resolved thread, no hidden comment")
	}
	seen := map[int]bool{}
	for _, keys := range [][]string{{"j"}, {"k"}, {"J"}, {"K"}} {
		for range len(m.paneStops) + 1 {
			press(m, keys...)
			m.View()
			at := m.talkAt()
			seen[at] = true
			if s := m.paneStops[at]; !talkable(s) {
				t.Fatalf("%v: onto %q, folded", keys, s.key)
			}
		}
	}
	if len(seen)+folded != len(m.paneStops) {
		t.Errorf("not onto every open one: %d of %d (%d folded)", len(seen), len(m.paneStops), folded)
	}
}

// j, k in the mode: the cursor moves, the row stays (beside the list too)
func TestTalkKeepsRow(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	row := m.cursor
	talkIn(m)
	press(m, "g", "g", "j", "j", "k")
	m.View()
	if m.cursor != row || !m.talkOn() || m.talkAt() != talkStep(m.paneStops, 0, 1) {
		t.Fatalf("row %d (was %d), on %v, at %d", m.cursor, row, m.talkOn(), m.talkAt())
	}
}

// The selected comment kept in sight: the pane scrolled to it, as the
// cursor moves only
func TestTalkFollows(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	press(m, "G")
	m.View()
	s := m.paneStops[m.talkAt()]
	if s.from < m.paneFrom || s.to > m.paneTo {
		t.Fatalf("last comment %d-%d not in sight (%d-%d)", s.from, s.to, m.paneFrom, m.paneTo)
	}
	scroll := m.scroll
	m.View()
	if m.scroll != scroll {
		t.Errorf("scrolled again unmoved: %d, then %d", scroll, m.scroll)
	}
}

// c on a thread's comment: a reply in that thread; on a comment: quoting
// it. C: a new comment. y: its own link. x: nothing stopped
func TestTalkActions(t *testing.T) {
	m, s := demoModel(t)
	var copied string
	m.clip = func(text string) error { copied = text; return nil }
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	m.View()
	var thread, said int = -1, -1
	for i, st := range m.paneStops {
		if st.reply.thread != "" && thread < 0 {
			thread = i
		}
		if st.reply.quote != "" && said < 0 {
			said = i
		}
	}
	if thread < 0 || said < 0 {
		t.Fatal("no thread, no comment to answer")
	}
	m.talkTo(thread)
	m.View()
	press(m, "c")
	if m.ask == nil || ansi.Strip(m.ask.lead) != "reply on " {
		t.Fatalf("c on a thread: %v", m.ask)
	}
	m.ask = nil
	m.talkTo(said)
	m.View()
	press(m, "c")
	if m.ask == nil || m.ask.talk == nil {
		t.Fatalf("c on a comment: %v", m.ask)
	}
	m.ask = nil
	press(m, "C") // (on a comment: a new one all the same)
	if m.ask == nil || ansi.Strip(m.ask.lead) != "comment on " || !m.talkOn() {
		t.Fatalf("C in the mode: %v", m.ask)
	}
	m.ask = nil
	press(m, "y")
	drain(m, nil)
	if url := m.paneStops[said].url; url != "" {
		cmd, _ := m.talkKey("y")
		drain(m, cmd)
		if copied != url {
			t.Errorf("y: copied %q, its link %q", copied, url)
		}
	}
	acted := len(s.called)
	press(m, "x")
	if len(s.called) != acted || !m.talkOn() {
		t.Errorf("x: %v", s.called[acted:])
	}
}

// Comment mode on the Discussion tab alone: c on the Code tab (beside
// the list, not line mode) nothing, enter anywhere nothing
func TestTalkOnlyOnComments(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	m.View()
	press(m, "c", "C")
	if m.talk != nil || m.ask != nil || m.lines != nil {
		t.Fatalf("c, C on the Code tab: comment mode %v, a prompt %v", m.talk != nil, m.ask != nil)
	}
	showTab(m, tabDiscussion)
	m.View()
	press(m, "enter")
	if m.talk != nil || m.ask != nil {
		t.Fatal("enter on the Discussion tab: comment mode, or a prompt")
	}
}

// The selected comment framed: its borders (its sides, the rules over and
// under it) in the accent, its text as it was, the rest
// untouched
func TestTalkFramed(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor) // (the accent told apart)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	m, _ := demoModel(t)
	lines, stops := discussionStops(m.details["pr:acme/api#4127"], 100, m.now, time.Time{}, "")
	in := func(s string) bool { return strings.Contains(s, frameLit.Render(ansi.Strip(s))) && ansi.Strip(s) != "" }
	for _, s := range []stop{stops[0], stops[1]} { // (a summary: its card's; a thread's comment: its own card's)
		out := slices.Clone(lines)
		framed(out, s)
		for i := range out {
			if ansi.Strip(out[i]) != ansi.Strip(lines[i]) {
				t.Fatalf("line %d's text changed: %q", i, ansi.Strip(out[i]))
			}
			if near := i >= s.from-1 && i <= s.to; near != (out[i] != lines[i]) {
				t.Errorf("stop %d-%d: line %d framed %v", s.from, s.to, i, out[i] != lines[i])
			}
		}
		for i := s.from - 1; i <= s.to; i++ { // (its rules, over, under, across it: accent across)
			if cols := ansi.Cut(out[i], s.left-1, w(out[i])-s.right+1); strings.Trim(ansi.Strip(cols), "╭╮╰╯├┤─") == "" && !in(cols) {
				t.Errorf("a rule of its frame not in the accent: %q", cols)
			}
		}
		if side := ansi.Cut(out[s.from], s.left-1, s.left); ansi.Strip(side) != "│" || !in(side) {
			t.Errorf("its left border not in the accent: %q", side)
		}
	}
}

// Moved to, a comment centered in the window (its frame's rules too);
// taller than it, its top in sight under what's above told
func TestTalkCentered(t *testing.T) {
	s := stop{from: 50, to: 53}
	if got := talkScroll(s, 100, 21, 1, false); got != 41 { // (its frame 49-54, the window 41-62)
		t.Errorf("centered: scroll %d", got)
	}
	if got := talkScroll(s, 100, 21, 1, true); got != 100-62 {
		t.Errorf("centered from the end: scroll %d", got)
	}
	tall := stop{from: 50, to: 90}
	if got := talkScroll(tall, 100, 21, 1, false); got != 48 {
		t.Errorf("taller than the window: scroll %d", got)
	}
}

// talkIn: c, comment mode on (c pressed again later: not cc, see
// ccWithin)
func talkIn(m *model) {
	press(m, "c")
	if m.talk != nil {
		m.talk.since = time.Time{}
	}
}

// talkOnKey: comment mode on r's tab, its cursor on the stop keyed key
func talkOnKey(t *testing.T, m *model, key string) {
	t.Helper()
	if !m.talkOn() {
		m.View()
		talkIn(m)
	}
	m.View()
	for i, s := range m.paneStops {
		if s.key == key {
			m.talkTo(i)
			m.View()
			return
		}
	}
	t.Fatalf("no stop %s", key)
}

// shown: whether the pane, as drawn, tells text
func shown(m *model, text string) bool {
	return strings.Contains(ansi.Strip(m.View()), text)
}

// x on a review thread's comment: resolved at once (mine: picked), the
// cursor kept on it (unfolded under it, its first comment's); x again: unresolved. GitHub
// refusing: taken back, told
func TestTalkResolve(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	d := m.details["pr:acme/api#4127"]
	talkOnKey(t, m, "k2") // (alice's reply: mine, posted: its thread resolved, picked)
	press(m, "x", "r")
	if !d.Threads[0].Resolved || s.last(s.called) != "github_resolve t1 true" {
		t.Fatalf("x: resolved %v, %q", d.Threads[0].Resolved, s.last(s.called))
	}
	m.View()
	if st := m.paneStops[m.talkAt()]; st.key != "k1" || !shown(m, "Fair: moving it") {
		t.Fatalf("resolved under the cursor: on %q, its replies shown %v", st.key, shown(m, "Fair: moving it"))
	}
	press(m, "x")
	if d.Threads[0].Resolved || s.last(s.called) != "github_resolve t1 false" {
		t.Fatalf("x again: resolved %v, %q", d.Threads[0].Resolved, s.last(s.called))
	}
	s.replies["github_resolve"] = "!Resource not accessible by integration"
	m.View()
	press(m, "x")
	if d.Threads[0].Resolved || len(s.failed) == 0 || !strings.Contains(s.last(s.failed), "Resource not accessible") {
		t.Fatalf("refused: resolved %v, note %q", d.Threads[0].Resolved, s.last(s.failed))
	}
}

// A resolved thread folded, but under the cursor: its comments shown,
// each a stop; left, folded again
func TestTalkUnfolds(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	if shown(m, "Batch this") {
		t.Fatal("a resolved thread's comment shown, folded")
	}
	talkOnKey(t, m, "k3")
	if !shown(m, "Batch this") {
		t.Fatal("under the cursor, still folded")
	}
	press(m, "k")
	m.View()
	if shown(m, "Batch this") {
		t.Fatal("left, still unfolded")
	}
}

// x on a comment: its reason picked (a digit: at once), hidden at once,
// folded but under the cursor; x again: shown again
func TestTalkHide(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	talkOnKey(t, m, "c1")
	press(m, "x")
	if m.picker == nil || len(m.picker.items) != len(hideReasons) {
		t.Fatalf("x on a comment: no reasons picked")
	}
	press(m, "1")
	d := m.details["pr:acme/api#4127"]
	if m.picker != nil || s.last(s.called) != "github_hide c1 OUTDATED" || len(d.Hidden) != 1 || len(d.Comments) != 0 || d.Hidden[0].Hidden != "outdated" {
		t.Fatalf("hidden: %q, hidden %v, comments %v", s.last(s.called), d.Hidden, d.Comments)
	}
	m.View()
	if st := m.paneStops[m.talkAt()]; st.key != "c1" || !st.hidden || !shown(m, "hidden (outdated)") || !shown(m, "Deploying this") {
		t.Fatalf("under the cursor: %+v", st)
	}
	press(m, "k")
	m.View()
	if shown(m, "Deploying this") {
		t.Fatal("hidden, its text shown off the cursor")
	}
	talkOnKey(t, m, "c1")
	press(m, "x")
	if s.last(s.called) != "github_hide c1 " || len(d.Hidden) != 0 || len(d.Comments) != 1 {
		t.Fatalf("shown again: %q, hidden %v", s.last(s.called), d.Hidden)
	}
	// Refused: hidden again, as it was
	s.replies["github_hide"] = "!Could not resolve to a node"
	m.View()
	press(m, "x", "2")
	if len(d.Hidden) != 0 || len(d.Comments) != 1 || len(s.failed) == 0 {
		t.Fatalf("refused: hidden %v, note %q", d.Hidden, s.last(s.failed))
	}
}

// x on a ticket's comment: Linear's MCP can't, said; nothing sent
func TestTalkXTicket(t *testing.T) {
	m, s := demoModel(t)
	for _, r := range m.visible {
		if r.Ticket == nil {
			continue
		}
		d := &ticketDetail{fetched: fetched{static: true, at: m.now}}
		d.Comments = []ticketComment{{ID: "aaaa1111-22", Body: "Where does it stand?", CreatedAt: m.now}}
		m.tickets[r.Ticket.ID] = d
		pickKey(t, m, r.Key)
		break
	}
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	m.View()
	called := len(s.called)
	press(m, "x")
	if len(s.called) != called || !strings.Contains(m.note, "Linear's MCP") {
		t.Fatalf("x on a ticket: %q, %v", m.note, s.called[called:])
	}
}

// Reactions under their comment, in GitHub's order, mine told apart
func TestReactionLine(t *testing.T) {
	rs := []reaction{{Content: "EYES", Count: 1}, {Content: "THUMBS_UP", Count: 2, Mine: true}, {Content: "HEART"}}
	if got := ansi.Strip(reactionLine(rs, 80)); got != "👍 2  👀 1" {
		t.Errorf("%q", got)
	}
	if reactionLine(nil, 80) != "" || headReactions("a", nil) != "a" || ansi.Strip(headReactions("a", rs)) != "a · 👍 2  👀 1" {
		t.Error("none: no line")
	}
	added := reacted(rs, "HEART", true)
	taken := reacted(rs, "THUMBS_UP", false)
	if ansi.Strip(reactionLine(added, 80)) != "👍 2  ❤️ 1  👀 1" || ansi.Strip(reactionLine(taken, 80)) != "👍 1  👀 1" {
		t.Errorf("added %q, taken back %q", ansi.Strip(reactionLine(added, 80)), ansi.Strip(reactionLine(taken, 80)))
	}
	if gone := reacted([]reaction{{Content: "EYES", Count: 1, Mine: true}}, "EYES", false); len(gone) != 0 {
		t.Errorf("the last taken back: %v", gone)
	}
	if len(rs) != 3 || rs[1].Count != 2 {
		t.Error("reacted changed what it was given")
	}
}

// + on a comment: GitHub's 8, mine told; a digit: mine added at once (a
// line under the comment); + again on mine: taken back. Linear: said
func TestTalkReact(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	talkOnKey(t, m, "c1")
	if !regexp.MustCompile(`dave commented · .*ago · 👍 2  👀 1`).MatchString(ansi.Strip(m.View())) {
		t.Fatal("its reactions not on its head, after when it was said")
	}
	press(m, "+")
	if m.picker == nil || len(m.picker.items) != 8 || m.picker.items[0].note == "" || m.picker.items[7].note != "" {
		t.Fatalf("+: %v", m.picker)
	}
	press(m, "6")
	if s.last(s.called) != "github_react c1 HEART true" || !shown(m, "👍 2  ❤️ 1  👀 1") {
		t.Fatalf("heart: %q", s.last(s.called))
	}
	m.View()
	press(m, "+", "1")
	if s.last(s.called) != "github_react c1 THUMBS_UP false" || !shown(m, "👍 1  ❤️ 1  👀 1") {
		t.Fatalf("thumbs up taken back: %q", s.last(s.called))
	}
	s.replies["github_react"] = "!Something went wrong"
	m.View()
	press(m, "+", "8")
	if len(s.failed) == 0 || !shown(m, "👍 1  ❤️ 1  👀 1") {
		t.Fatalf("refused: %q", s.last(s.failed))
	}
}

// What comment mode calls (stubbed in its tests): deck's own helpers,
// each of them (see native)
func TestTalkHelpersNative(t *testing.T) {
	for _, fn := range []string{"github_comment", "github_edit_comment", "github_resolve", "github_hide", "github_react", "github_edit_draft",
		"github_draft_reply", "github_delete_comment",
		"linear_comment", "linear_edit_comment", "github_edit_pr", "linear_save"} {
		if native[fn] == nil {
			t.Errorf("%s: not one of deck's helpers", fn)
		}
	}
}

// c on a draft of mine (my pending review's thread, a draft reply): it
// edited, as any comment of mine
func TestTalkEditDraft(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	d.Threads = append(d.Threads, thread{ID: "t9", Path: "a.rb", Line: 3, Author: "me", Body: "My draft", Mine: true, Draft: true,
		Comment: "PRRC_9", Review: "mine", At: m.now})
	m.gen++
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	m.View()
	at := -1
	for i, st := range m.paneStops {
		if st.edit != nil && st.edit.edit == "PRRC_9" {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("my draft: not mine to edit")
	}
	m.talkTo(at)
	m.View()
	press(m, "c")
	if m.ask == nil || m.ask.input.Value() != "My draft" {
		t.Fatalf("c on my draft: %v, %q", m.ask, m.note)
	}
	typed(m, ", edited")
	press(m, "enter")
	if !strings.Contains(strings.Join(s.called, "\n"), "github_edit_comment PRRC_9 My draft, edited") {
		t.Errorf("called: %q", s.called)
	}
}

// x on a draft of mine: deleted once confirmed (n: kept), at once on its
// tab; its thread's first: the thread with it; GitHub failing: back
func TestTalkDropDraft(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	d := m.details["pr:acme/api#4127"]
	d.Threads = append(d.Threads, thread{ID: "t9", Path: "a.rb", Line: 3, Author: "me", Body: "Drop me", Mine: true, Draft: true,
		Comment: "PRRC_9", Review: "mine", At: m.now})
	m.gen++
	showTab(m, tabDiscussion)
	m.View()
	talkIn(m)
	m.View()
	on := func() {
		for i, st := range m.paneStops {
			if st.drop == "PRRC_9" {
				m.talkTo(i)
				m.View()
				return
			}
		}
		t.Fatal("my draft: nothing to drop")
	}
	on()
	press(m, "x")
	if m.confirm == nil || !strings.Contains(ansi.Strip(m.View()), "Drop me") {
		t.Fatalf("x on my draft: no confirmation showing it: %q", m.note)
	}
	n := len(s.called)
	press(m, "n")
	if m.confirm != nil || len(s.called) != n || len(dropDraft(d.Threads, "")) != len(d.Threads) {
		t.Fatalf("n: deleted %q", s.called[n:])
	}
	s.replies["github_edit_draft"] = "!No longer a draft (my review submitted since): left as it is"
	on()
	press(m, "x", "y")
	if !strings.Contains(s.last(s.failed), "not done") || !slices.ContainsFunc(m.details["pr:acme/api#4127"].Threads, func(t thread) bool { return t.Comment == "PRRC_9" }) {
		t.Fatalf("GitHub failing: not back, or not told: %q", s.last(s.failed))
	}
	delete(s.replies, "github_edit_draft")
	on()
	press(m, "x", "y")
	if s.lastOf("github_edit_draft") != "github_edit_draft PRRC_9 " || strings.Contains(ansi.Strip(m.View()), "Drop me") {
		t.Errorf("y: not deleted %q", s.called[n:])
	}
	// A draft reply in another's thread: it alone, the thread left
	th := thread{ID: "t8", Comment: "PRRC_1", Author: "bob", Body: "Hm", Replies: 1, Comments: []comment{{ID: "PRRC_2", Author: "me", Mine: true, Draft: true}}}
	if got := dropDraft([]thread{th}, "PRRC_2"); len(got) != 1 || len(got[0].Comments) != 0 || got[0].Replies != 0 || len(th.Comments) != 1 {
		t.Errorf("a draft reply dropped: %+v (was %+v)", got, th)
	}
}

// x on a comment of mine, posted: asked, its card shown: delete it (y),
// or what x does on another's (r resolve, h hide; esc: neither); deleted:
// gone at once, back if GitHub refuses. A review's summary of mine, no
// delete (hidden, as another's)
func TestTalkDeleteMine(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	d := m.details["pr:acme/api#4127"]
	d.Comments = append(d.Comments, comment{ID: "IC_7", Author: "alice", Body: "Rates refreshed.", At: m.now, Mine: true})
	d.Reviews = append(d.Reviews, review{ID: "PRR_5", Author: "alice", State: "COMMENTED", Body: "Looks fine to me.", At: m.now, Mine: true})
	m.gen++
	talkOnKey(t, m, "k2") // (alice's reply: mine)
	press(m, "x")
	if view := ansi.Strip(m.View()); m.confirm == nil || !strings.Contains(view, "Fair: moving it") || !strings.Contains(view, "(y)es / (r)esolve its thread / (n)o") {
		t.Fatalf("x on mine: not asked, its card and the other answer shown:\n%s", view)
	}
	n := len(s.called)
	press(m, "esc")
	if m.confirm != nil || len(s.called) != n || d.Threads[0].Resolved || len(d.Threads[0].Comments) != 1 {
		t.Fatalf("esc: done all the same %q", s.called[n:])
	}
	s.replies["github_delete_comment"] = "!Resource not accessible by integration"
	talkOnKey(t, m, "k2")
	press(m, "x", "y")
	if len(s.failed) == 0 || len(m.details["pr:acme/api#4127"].Threads[0].Comments) != 1 {
		t.Fatalf("refused: not back, or not told: %q", s.last(s.failed))
	}
	delete(s.replies, "github_delete_comment")
	talkOnKey(t, m, "k2")
	press(m, "x", "y")
	if s.lastOf("github_delete_comment") != "github_delete_comment k2" || shown(m, "Fair: moving it") || d.Threads[0].Resolved {
		t.Fatalf("y: not deleted, or still shown: %q", s.lastOf("github_delete_comment"))
	}
	talkOnKey(t, m, "IC_7")
	press(m, "x")
	if m.confirm == nil || !strings.Contains(ansi.Strip(m.View()), "(h)ide it") {
		t.Fatalf("a conversation's: %+v", m.confirm)
	}
	press(m, "h")
	if m.confirm != nil || m.picker == nil { // (why it's hidden: picked)
		t.Fatalf("h: not hiding it")
	}
	press(m, "esc")
	talkOnKey(t, m, "IC_7")
	press(m, "x", "y")
	if s.lastOf("github_delete_comment") != "github_delete_comment IC_7" || shown(m, "Rates refreshed.") {
		t.Fatalf("a conversation's: not deleted: %q", s.lastOf("github_delete_comment"))
	}
	talkOnKey(t, m, "PRR_5")
	press(m, "x")
	if m.confirm != nil || m.picker == nil {
		t.Errorf("my review's summary: a deletion asked, or no hiding picked")
	}
}

// A draft reply GitHub refuses: taken back, its text kept in its box
func TestTalkDraftReplyRefused(t *testing.T) {
	m, s := boxedModel(t, "k1")
	s.replies["github_draft_reply"] = "!Pull request review thread is outdated"
	press(m, "c")
	typed(m, "Agreed")
	press(m, "enter")
	if len(s.failed) == 0 || len(m.details["pr:acme/api#4127"].Threads[0].Comments) != 1 {
		t.Fatalf("not taken back, or not told: %q", s.last(s.failed))
	}
	talkOnKey(t, m, "k1")
	press(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Agreed" {
		t.Fatalf("its text not kept: %+v", m.ask)
	}
}
