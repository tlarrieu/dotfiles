package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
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
// reply posted in its thread
func TestTalkBoxReply(t *testing.T) {
	m, s := boxedModel(t, "k1") // (bob's, opening the thread)
	press(m, "c")
	if m.ask == nil || m.ask.talk == nil || m.ask.talk.edit {
		t.Fatalf("not a reply's box: %+v", m.ask)
	}
	typed(m, "Agreed")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	said, label, typedAt, next := lineOf(lines, "Suggested change"), lineOf(lines, "a reply to bob's thread"), lineOf(lines, "❯ Agreed"), lineOf(lines, "alice ·")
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
	if got := s.lastOf("github_comment"); !strings.Contains(got, "Agreed") || !strings.Contains(got, "t1") {
		t.Errorf("sent %q", got)
	}
	if m.ask != nil {
		t.Error("still open")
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
	if strings.Count(view, "Fair: moving it") != 1 || !strings.Contains(view, "❯ Fair: moving it") || strings.Contains(view, "alice · 4h ago") {
		t.Fatalf("not in its place:\n%s", view)
	}
	press(m, "esc")
	if len(m.talkDrafts) != 0 {
		t.Errorf("unchanged, kept: %q", m.talkDrafts)
	}
}

// Esc with something typed: kept, by comment; back in its box next time
// (told so), not in another's; sent: kept no more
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
	press(m, "c") // (alice's, mine: an edit, its own text)
	if m.ask == nil || strings.Contains(m.ask.input.Value(), "Half a thought") {
		t.Fatalf("another's box: %+v", m.ask)
	}
	press(m, "esc")
	talkOnKey(t, m, "k1")
	press(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Half a thought" || !strings.Contains(ansi.Strip(m.View()), "as left") {
		t.Fatalf("not back, or not told: %+v", m.ask)
	}
	typed(m, ", finished")
	press(m, "enter")
	if !strings.Contains(s.lastOf("github_comment"), "Half a thought, finished") || len(m.talkDrafts) != 0 {
		t.Errorf("sent %q, kept %q", s.lastOf("github_comment"), m.talkDrafts)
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
	if lineOf(lines, "my comment of") < 0 || strings.Count(strings.Join(lines, "\n"), "more") < 6 {
		t.Fatalf("not all of it in sight:\n%s", strings.Join(lines, "\n"))
	}
}

// Its comment gone (fetched again without it): the dialog instead
func TestTalkBoxFallsBack(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	press(m, "c")
	m.ask.talk.key = "gone"
	m.View()
	if m.ask == nil || m.ask.talk != nil || !strings.Contains(ansi.Strip(m.View()), "#4127: a reply") {
		t.Fatal("not the dialog")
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
	input, listed, next := lineOf(lines, "❯ @b"), lineOf(lines, "@bea"), lineOf(lines, "alice ·")
	if input < 0 || listed <= input+1 || next <= listed {
		t.Fatalf("not listed under its input (%d, %d, %d):\n%s", input, listed, next, strings.Join(lines, "\n"))
	}
	if rule := lines[input+1]; !strings.Contains(rule, "├──") {
		t.Errorf("not ruled off: %q", rule)
	}
}
