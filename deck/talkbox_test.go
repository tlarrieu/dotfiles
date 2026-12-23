package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// boxedModel: the demo's pull request, its Discussion tab full screen,
// comment mode on the comment keyed key
func boxedModel(t *testing.T, key string) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	m.width, m.height = 120, 50
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	press(m, "tab")
	talkOnKey(t, m, key)
	return m, s
}

// lineOf: the first line of the pane, as drawn, telling text (-1: none)
func lineOf(lines []string, text string) int {
	for i, l := range lines {
		if strings.Contains(l, text) {
			return i
		}
	}
	return -1
}

// c on someone's comment: its box in the tab, right under it, in its
// thread's card (its bar, its edges either side), no dialog; Enter: the
// reply drafted in its thread (my pending review's), shown at once
func TestTalkBoxReply(t *testing.T) {
	m, s := boxedModel(t, "k1") // (bob's, opening the thread)
	press(m, "c")
	if m.ask == nil || m.ask.talk == nil || m.ask.talk.edit {
		t.Fatalf("not a reply's box: %+v", m.ask)
	}
	typed(m, "Agreed")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	said, label, typedAt, next := lineOf(lines, "Suggested change"), lineOf(lines, gComment+"  Agreed")-1, lineOf(lines, gComment+"  Agreed"), lineOf(lines, "alice ·")
	if said < 0 || label <= said || typedAt != label+1 || next <= typedAt {
		t.Fatalf("not under bob's, before alice's (%d, %d, %d, %d):\n%s", said, label, typedAt, next, strings.Join(lines, "\n"))
	}
	if l := lines[typedAt]; !strings.Contains(l, "│ ▎ │") || !strings.HasSuffix(strings.TrimRight(l, " "), "│ │") {
		t.Errorf("not in the thread's card: %q", l)
	}
	if strings.Contains(strings.Join(lines, "\n"), "#4127: a reply") {
		t.Error("a dialog's heading shown")
	}
	press(m, "enter")
	if got := s.lastOf("github_draft_reply"); got != "github_draft_reply acme/api 4127 t1 Agreed" || s.lastOf("github_comment") != "" {
		t.Errorf("sent %q", got)
	}
	if m.ask != nil {
		t.Error("still open")
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Agreed") || !strings.Contains(view, "draft") {
		t.Errorf("not shown, a draft:\n%s", view)
	}
}

// c on mine: its box in its place, its text in it, the comment not shown
// besides; unchanged, esc: nothing kept
func TestTalkBoxEdit(t *testing.T) {
	m, _ := boxedModel(t, "k2") // (alice's: mine, in the demo)
	press(m, "c")
	if m.ask == nil || m.ask.talk == nil || !m.ask.talk.edit {
		t.Fatalf("not an edit's box: %+v", m.ask)
	}
	view := ansi.Strip(m.View())
	if strings.Count(view, "Fair: moving it") != 1 || !strings.Contains(view, gComment+"  Fair: moving it") || !strings.Contains(view, "alice · 4h ago") || strings.Contains(view, "my comment of") { // (its head kept, its label not told)
		t.Fatalf("not in its place:\n%s", view)
	}
	press(m, "esc")
	if len(m.talkDrafts) != 0 {
		t.Errorf("unchanged, kept: %v", m.talkDrafts)
	}
}

// Esc with something typed: kept, by comment, a stop of its own (j onto
// it); back in its box next time (c on it, told so), not in another's;
// sent: kept no more
func TestTalkBoxDraft(t *testing.T) {
	m, s := boxedModel(t, "k1")
	press(m, "c")
	typed(m, "Half a thought")
	press(m, "esc")
	if m.ask != nil || !m.talkOn() {
		t.Fatal("esc: still open, or comment mode off")
	}
	m.View()
	press(m, "j")
	m.View()
	if st := m.paneStops[m.talkAt()]; st.unsent == "" {
		t.Fatalf("j: not onto the draft, on %q", st.key)
	}
	press(m, "j")
	m.View()
	press(m, "c") // (alice's, mine: an edit, its own text)
	if m.ask == nil || strings.Contains(m.ask.input.Value(), "Half a thought") {
		t.Fatalf("another's box: %+v", m.ask)
	}
	press(m, "esc")
	m.View()
	press(m, "k") // (back on the draft: c back in it)
	m.View()
	press(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Half a thought" {
		t.Fatalf("not back, or not told: %+v", m.ask)
	}
	m.View()
	if at := m.talkAt(); m.paneStops[at].key != m.ask.talk.key { // (on what it answers: not the stop after its own, gone)
		t.Errorf("back in it: the cursor on %q, not %q", m.paneStops[at].key, m.ask.talk.key)
	}
	typed(m, ", finished")
	press(m, "enter")
	if !strings.Contains(s.lastOf("github_draft_reply"), "Half a thought, finished") || len(m.talkDrafts) != 0 {
		t.Errorf("sent %q, kept %v", s.lastOf("github_draft_reply"), m.talkDrafts)
	}
}

// The box in sight: the tab scrolled to it, all of it, as it grows
func TestTalkBoxInSight(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	m.height = 20
	m.scroll = 0
	m.View()
	talkOnKey(t, m, "k2")
	press(m, "c")
	for range 6 {
		press(m, "alt+enter")
		typed(m, "more")
	}
	if strings.Count(m.ask.input.Value(), "\n") != 6 {
		t.Fatalf("not 7 lines: %q", m.ask.input.Value())
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if lineOf(lines, "alice · 4h ago") < 0 || strings.Count(strings.Join(lines, "\n"), "more") < 6 {
		t.Fatalf("not all of it in sight:\n%s", strings.Join(lines, "\n"))
	}
}

// Its comment gone (fetched again without it): the dialog instead
func TestTalkBoxFallsBack(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	press(m, "c")
	m.ask.talk.key = "gone"
	m.View()
	if m.ask == nil || m.ask.talk != nil || !strings.Contains(ansi.Strip(m.View()), "reply on acme/api#4127") {
		t.Fatal("not the dialog")
	}
	typed(m, "Long one")
	press(m, "esc")
	if len(m.talkDrafts) != 1 {
		t.Errorf("esc: its text lost: %v", m.talkDrafts)
	}
}

// The people to mention listed in the box, under its input, ruled off
func TestTalkBoxMentions(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	press(m, "c")
	people := []person{{handle: "bob", name: "Bob", insert: "@bob"}, {handle: "bea", name: "Béa", insert: "@bea"}}
	m.ask.people = func() []person { return people }
	typed(m, "@b")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	input, listed, next := lineOf(lines, gComment+"  @b"), lineOf(lines, "@bea"), lineOf(lines, "alice ·")
	if input < 0 || listed <= input+1 || next <= listed {
		t.Fatalf("not listed under its input (%d, %d, %d):\n%s", input, listed, next, strings.Join(lines, "\n"))
	}
	if rule := lines[input+1]; !strings.Contains(rule, "├──") {
		t.Errorf("not ruled off: %q", rule)
	}
}

// C: a new comment's box pinned at the Discussion tab's bottom, the tab
// at its end over it, the pane beside the list as it was; Enter: posted,
// no thread
func TestNewBox(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 120, 30
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	if m.ask == nil || m.ask.talk == nil || !m.ask.talk.new || m.detailFull {
		t.Fatalf("not its box, or full screen (beside the list, as it was): %+v", m.ask)
	}
	typed(m, "Shipping it")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	input, last := lineOf(lines, gComment+"  Shipping it"), lineOf(lines, "erin approved")
	label := input - 1 // (its top border, no label)
	if last < 0 || label <= last || input < len(lines)-4 || !strings.Contains(lines[label], "╭─") || strings.Contains(lines[label], "a new comment") {
		t.Fatalf("not at the bottom, under the tab's end (%d, %d, %d):\n%s", last, label, input, strings.Join(lines, "\n"))
	}
	press(m, "enter")
	if got := s.lastOf("github_comment"); got != "github_comment acme/api 4127 Shipping it" {
		t.Errorf("sent %q", got)
	}
	if m.ask != nil || m.detailFull {
		t.Error("still open, or full screen")
	}
}

// Esc: what's typed kept, back in it next time; beside the list again; c
// with nothing to put the cursor on: it too
func TestNewBoxDraft(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	typed(m, "Later")
	press(m, "esc")
	if m.ask != nil || m.detailFull {
		t.Fatal("esc: still open, or still full screen")
	}
	d := m.details["pr:acme/api#4127"]
	d.Threads, d.Comments, d.Reviews = nil, nil, nil
	m.gen++
	m.View()
	press(m, "c")
	if m.ask == nil || m.ask.talk == nil || !m.ask.talk.new || m.ask.input.Value() != "Later" {
		t.Fatalf("c, nothing to answer: not the new comment's box, as left: %+v", m.ask)
	}
}

// The tab under it scrolled with pgup, pgdown; at its end again: kept
// there as the box grows
func TestNewBoxScrolls(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 120, 24
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	m.View()
	if m.scroll != 0 { // (counted up from its end, see fromEnd)
		t.Fatalf("not at its end: %d", m.scroll)
	}
	press(m, "pgup")
	m.View()
	if m.scroll <= 0 {
		t.Fatalf("pgup: %d", m.scroll)
	}
	for range 5 {
		press(m, "pgdown")
	}
	press(m, "alt+enter")
	typed(m, "more")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if last, box := lineOf(lines, "erin approved"), lineOf(lines, "more"); m.scroll > 0 || last < 0 || box <= last {
		t.Errorf("not kept at its end as it grew: %d (%d, %d)", m.scroll, last, box)
	}
}

// The open box in its comment's frame, the rule over it too (in the
// accent); its glyph two cells wide, a space more after it
func TestTalkBoxFramed(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	m, _ := boxedModel(t, "k1")
	m.gen++
	press(m, "c")
	lines := strings.Split(m.View(), "\n")
	label := -1
	for i, l := range lines {
		if strings.Contains(ansi.Strip(l), gComment+"  a comment, in markdown") { // (its glyph its prompt, no label)
			label = i
		}
	}
	if label < 1 {
		t.Fatalf("no input, its glyph and two spaces:\n%s", ansi.Strip(strings.Join(lines, "\n")))
	}
	if rule := lines[label-1]; !strings.Contains(ansi.Strip(rule), "├─") || !strings.Contains(rule, sgrOf(frameLit)+"├") {
		t.Errorf("the rule over it not in the frame: %q", rule)
	}
}

// Left (esc): drawn where it was, dimmed, no title (its glyph before its
// text); a new comment's
// at the tab's bottom; a line's under its line
func TestTalkBoxDraftShown(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	press(m, "c")
	typed(m, "Agreed")
	press(m, "esc")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	said, draft, next := lineOf(lines, "currency.round(amount)"), lineOf(lines, gComment+"  Agreed"), lineOf(lines, "alice ·")
	if draft <= said || next <= draft || lineOf(lines, "· draft") >= 0 { // (no title)
		t.Fatalf("not under bob's, dimmed (%d, %d, %d):\n%s", said, draft, next, strings.Join(lines, "\n"))
	}
	press(m, "esc", "C")
	typed(m, "Later")
	press(m, "esc")
	lines = strings.Split(ansi.Strip(m.View()), "\n")
	if at := lineOf(lines, gComment+"  Later"); at < len(lines)-5 || strings.Contains(lines[at-1], "draft") {
		t.Errorf("a new comment's not at the bottom:\n%s", strings.Join(lines, "\n"))
	}
	l, _ := linesModel(t, 150)
	drawn(l, "c", "c")
	typed(l, "Hmm")
	press(l, "esc")
	lines = strings.Split(ansi.Strip(l.View()), "\n")
	// A line's: as a thread of mine once drafted, under it, its card dashed
	line, top, head, body := lineOf(lines, "│   one"), lineOf(lines, "▎ ╭┄"), lineOf(lines, gDraftComment+" draft"), lineOf(lines, "┆ "+gDraftComment+"  Hmm")
	if line < 0 || top != line+1 || head >= 0 || body != top+1 || !strings.Contains(lines[body+1], "╰┄") { // (no head: its pencil before its text)
		t.Errorf("a line's not under it, as a thread dashed (%d, %d, %d, %d):\n%s", line, top, head, body, strings.Join(lines, "\n"))
	}
}

// The terminal's cursor where one types in a box framed (line mode's on a
// thread): not on the frame's border, the mark it cuts copied there
func TestTalkBoxCursor(t *testing.T) {
	m, _ := linesModel(t, 100)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, thread{ID: "t5", Path: "a.rb", Line: 2, Side: "RIGHT", Author: "bob", Body: "Why deux?", At: m.now, Comment: "C5"})
	m.gen++
	drawn(m, "c")
	lineOnStop(t, m, "C5")
	drawn(m, "c")
	frame := m.View()
	at := cursorAt.Load()
	if at == nil {
		t.Fatal("no cursor")
	}
	l := []rune(ansi.Strip(strings.Split(frame, "\n")[at[0]]))
	if col := strings.Index(string(l), gComment+"  "); col < 0 || at[1] != len([]rune(string(l)[:col]))+3 {
		t.Errorf("cursor at %d, not after its glyph: %q", at[1], string(l))
	}
	if strings.Contains(frame, cursorMark) {
		t.Error("a mark left in the frame")
	}
}

// A line's draft left (esc): j, k onto it in line mode, c back in it, x
// discarding it once confirmed (n: kept)
func TestLineModeUnsent(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c")
	drawn(m, "c")
	typed(m, "Half a thought")
	press(m, "esc")
	m.View()
	if len(m.talkDrafts) != 1 {
		t.Fatalf("not kept: %v", m.talkDrafts)
	}
	on := func() stop {
		for range 40 {
			if s, ok := m.lineStop(); ok && s.unsent != "" {
				return s
			}
			drawn(m, "j")
		}
		t.Fatalf("never onto the draft: on %+v", m.lines)
		return stop{}
	}
	for m.lines.at > 0 || m.lines.stop != "" {
		drawn(m, "k")
	}
	on()
	if !strings.Contains(ansi.Strip(m.View()), "Half a thought") {
		t.Fatal("not shown")
	}
	drawn(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Half a thought" {
		t.Fatalf("c: not back in it: %+v", m.ask)
	}
	press(m, "esc")
	m.View()
	on()
	drawn(m, "x")
	if m.confirm == nil || !strings.Contains(ansi.Strip(m.View()), "Half a thought") {
		t.Fatalf("x: not asked first, showing it: %q", m.note)
	}
	n := len(m.talkDrafts)
	press(m, "n")
	if m.confirm != nil || len(m.talkDrafts) != n {
		t.Fatalf("n: discarded all the same: %v", m.talkDrafts)
	}
	on()
	drawn(m, "x", "y")
	if len(m.talkDrafts) != 0 || strings.Contains(ansi.Strip(m.View()), "Half a thought") || m.lines == nil {
		t.Fatalf("x: not discarded: %v", m.talkDrafts)
	}
}

// C, a comment written, enter: shown at once in the tab, told sending
// (dimmed, its card dashed) until GitHub takes it; refused: gone, its text
// back in the box
func TestNewBoxSending(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 120, 40
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	m.View()
	press(m, "C")
	typed(m, "Shipping it")
	press(m, "enter")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	head, body := lineOf(lines, gSending+" sending…"), lineOf(lines, "Shipping it")
	if head < 1 || body != head+2 || !strings.HasPrefix(strings.TrimSpace(lines[head-1]), "╭┄") || !strings.HasPrefix(strings.TrimSpace(lines[body]), "┆") {
		t.Fatalf("not told sending, dashed (%d, %d):\n%s", head, body, strings.Join(lines, "\n"))
	}
	m.details["pr:acme/api#4127"].Comments = slices.DeleteFunc(m.details["pr:acme/api#4127"].Comments, func(c comment) bool { return c.Sending })
	s.replies["github_comment"] = "!Something went wrong"
	m.gen++
	m.View()
	press(m, "C")
	typed(m, "Again")
	press(m, "enter")
	if len(s.failed) == 0 || shown(m, "sending…") {
		t.Fatalf("refused: still shown, or not told: %q", s.last(s.failed))
	}
	press(m, "C")
	if m.ask == nil || m.ask.input.Value() != "Again" {
		t.Errorf("its text not kept: %+v", m.ask)
	}
}
