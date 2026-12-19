package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Two hunks, a line removed in the first, one added in the second
const linesDiff = "diff --git a/a.rb b/a.rb\n--- a/a.rb\n+++ b/a.rb\n" +
	"@@ -1,3 +1,3 @@\n one\n-two\n+deux\n three\n" +
	"@@ -10,2 +10,3 @@\n ten\n+onze\n twelve\n"

// linesModel: the demo's pull request, its Code tab full screen on
// linesDiff, its commit known, so wide (split, past 160 inside its cards)
func linesModel(t *testing.T, width int) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	s.replies["github_pr_head_oid"] = "abc123"
	m.width, m.height = width, 40
	s.replies["github_pr_diff"] = linesDiff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	return m, s
}

// c: line mode on the marked hunk's first line; j k across hunks, a
// removed line the old code's; v a range, across sides, sent as
// github_draft_comment on the diff's commit, shown at once
func TestLineMode(t *testing.T) {
	m, s := linesModel(t, 150)
	drawn(m, "c")
	if !m.lineOn() || m.lines.at != 1 || !m.paneCodes[0].file {
		t.Fatalf("not on the first line: %+v", m.lines)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if got := lines[len(lines)-1]; !strings.HasPrefix(got, " "+gModeLines+" ") || m.barModeOf() != modeLines {
		t.Errorf("its mode not told: %q", got)
	}
	drawn(m, "j")
	if _, _, first, _ := m.lineRange(); first != (lineRef{"LEFT", 2}) {
		t.Errorf("a removed line: %+v", first)
	}
	drawn(m, "v", "j", "j")
	from, to, first, last := m.lineRange()
	if from != 2 || to != 4 || first != (lineRef{"LEFT", 2}) || last != (lineRef{"RIGHT", 3}) {
		t.Fatalf("range %d-%d: %+v %+v", from, to, first, last)
	}
	drawn(m, "þ")
	if c := m.paneCodes[m.lines.at]; c.hunk != 1 || c.right != (lineRef{"RIGHT", 10}) {
		t.Errorf("þ: %+v", c)
	}
	drawn(m, "esc", "ß", "j", "v", "j", "j", "c") // (esc: the range dropped, still on)
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a.rb, lines 2 (old) to 3") {
		t.Fatalf("no prompt, or not on its lines: %+v", m.ask)
	}
	typed(m, "Why?")
	press(m, "enter")
	if got := s.lastOf("github_draft_comment"); got != "github_draft_comment acme/api 4127 abc123 a.rb LEFT:RIGHT 2 3 Why?" {
		t.Errorf("sent %q", got)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Why?") {
		t.Errorf("not shown:\n%s", v)
	}
	if m.lines.anchor >= 0 {
		t.Error("its range kept")
	}
	drawn(m, "esc")
	if m.lineOn() {
		t.Error("esc: still on")
	}
}

// Split: a row's two sides, h l between them; a kept line, the new code's
func TestLineModeSplit(t *testing.T) {
	m, _ := linesModel(t, 220)
	drawn(m, "c", "j")
	c := m.paneCodes[m.lines.at]
	if !c.split || c.left != (lineRef{"LEFT", 2}) || c.right != (lineRef{"RIGHT", 2}) {
		t.Fatalf("not split, or not the changed row: %+v", c)
	}
	if _, _, l, _ := m.lineRange(); l != (lineRef{"RIGHT", 2}) {
		t.Errorf("on the new code first: %+v", l)
	}
	drawn(m, "h")
	if _, _, l, _ := m.lineRange(); l != (lineRef{"LEFT", 2}) {
		t.Errorf("h: %+v", l)
	}
	drawn(m, "k")
	if _, _, l, _ := m.lineRange(); l != (lineRef{"RIGHT", 1}) {
		t.Errorf("a kept line: %+v", l)
	}
}

// Not taken: told why, taken back, written again as it was
func TestLineModeRefused(t *testing.T) {
	m, s := linesModel(t, 150)
	s.replies["github_draft_comment"] = "!Pushed to since: reopen it to comment"
	drawn(m, "c", "c")
	typed(m, "Hm")
	press(m, "enter")
	if v := ansi.Strip(m.View()); strings.Contains(v, "│ Hm") || !strings.Contains(m.note, "Pushed to since") {
		t.Errorf("kept, or not told: %q", m.note)
	}
	drawn(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Hm" {
		t.Errorf("not written again: %+v", m.ask)
	}
}

// Off a pull request's Code tab, full screen: c as ever
func TestLineModeOff(t *testing.T) {
	m, _ := linesModel(t, 150)
	press(m, "tab") // (beside the list)
	_ = m.View()
	drawn(m, "c")
	if m.lines != nil {
		t.Error("line mode beside the list")
	}
}

func TestBackCols(t *testing.T) {
	set := "\x1b[48;5;1m"
	got := backCols("ab\x1b[31mcd\x1b[0mef", 1, 5, set)
	if ansi.Strip(got) != "abcdef" || !strings.Contains(got, "\x1b[31m"+set) || !strings.Contains(got, set+"b") {
		t.Errorf("%q", got)
	}
}

// x: my draft on the cursor's line deleted, once confirmed; none there,
// one not on GitHub yet: told
func TestLineModeDrop(t *testing.T) {
	m, s := linesModel(t, 150)
	r := m.selected()
	d := m.details[detailKey(r)]
	if d == nil {
		t.Fatal("no details")
	}
	d.Threads = append(d.Threads, thread{Path: "a.rb", Line: 3, Start: 2, Side: "RIGHT", Body: "Rename it", Draft: true, Mine: true, Comment: "C9"})
	m.tabCache.key = tabKey{} // (built again: its threads changed)
	drawn(m, "c", "x")
	if m.confirm != nil || !strings.Contains(m.note, "No draft of mine") {
		t.Errorf("line 1: %q", m.note)
	}
	drawn(m, "j", "j", "x")
	if m.confirm == nil {
		t.Fatal("line 2 (new): not asked")
	}
	press(m, "y")
	if got := s.lastOf("github_edit_draft"); got != "github_edit_draft C9 " {
		t.Errorf("sent %q", got)
	}
}

// c on my draft's line: it written anew, its text to start from; a range
// from there: a new comment
func TestLineModeEdit(t *testing.T) {
	m, s := linesModel(t, 150)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, thread{Path: "a.rb", Line: 3, Start: 2, Side: "RIGHT", Body: "Rename it", Draft: true, Mine: true, Comment: "C9"})
	m.tabCache.key = tabKey{}
	drawn(m, "c", "j", "j", "c")
	if m.ask == nil || m.ask.input.Value() != "Rename it" || !strings.Contains(ansi.Strip(m.ask.heading), "my draft on a.rb, lines 2 to 3") {
		t.Fatalf("not editing it: %+v", m.ask)
	}
	typed(m, ", please")
	press(m, "enter")
	if got := s.lastOf("github_edit_draft"); got != "github_edit_draft C9 Rename it, please" {
		t.Errorf("sent %q", got)
	}
	if !strings.Contains(ansi.Strip(m.View()), "please") {
		t.Error("not shown at once")
	}
	drawn(m, "v", "j", "c")
	if m.ask == nil || m.ask.input.Value() != "" || !strings.Contains(ansi.Strip(m.ask.heading), "a comment on a.rb") {
		t.Errorf("a range: not a new comment: %+v", m.ask)
	}
}

// ctrl+d, ctrl+u in line mode: the cursor half a page down, up (a line
// of code there, across hunks), the code scrolled as much
func TestLineHalfPage(t *testing.T) {
	m, _ := linesModel(t, 150)
	m.height = 12
	_ = m.View()
	drawn(m, "c")
	half := max(m.listHeight()/2, 1)
	start, from := m.lines.at, m.paneCodes[m.lines.at].at
	drawn(m, "ctrl+d")
	at := m.lines.at
	if got := m.paneCodes[at].at; got > from+half || at <= start || at == len(m.paneCodes)-1 {
		t.Fatalf("ctrl+d: line %d, from %d (half %d)", got, from, half)
	}
	drawn(m, "ctrl+u")
	if m.lines.at > start {
		t.Errorf("ctrl+u: not back up to the first line: %d", m.lines.at)
	}
	if !m.lineOn() {
		t.Error("line mode off")
	}
}

// k over the first line: the file's head, the whole file's: c a comment
// on it (no line), drawn under its head; v no range from it, a range
// never onto it; c on my draft there written anew, x dropping it
func TestLineModeFile(t *testing.T) {
	m, s := linesModel(t, 150)
	drawn(m, "c", "k")
	if !m.paneCodes[m.lines.at].file {
		t.Fatalf("not on the head: %+v", m.paneCodes[m.lines.at])
	}
	drawn(m, "v")
	if m.lines.anchor >= 0 || !strings.Contains(m.note, "no range") {
		t.Errorf("a range from the head: %q", m.note)
	}
	drawn(m, "c")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a.rb, the whole file") {
		t.Fatalf("no prompt, or not on the file: %+v", m.ask)
	}
	typed(m, "Split it up")
	press(m, "enter")
	if got := s.lastOf("github_draft_comment"); got != "github_draft_comment acme/api 4127 abc123 a.rb    Split it up" {
		t.Errorf("sent %q", got)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	head, said := -1, -1
	for i, l := range lines {
		if head < 0 && strings.Contains(l, "a.rb") {
			head = i
		}
		if strings.Contains(l, "Split it up") {
			said = i
		}
	}
	if head < 0 || said < 0 || said > head+6 {
		t.Errorf("not under its head (%d, %d):\n%s", head, said, strings.Join(lines, "\n"))
	}
	drawn(m, "j", "v", "k")
	if m.paneCodes[m.lines.at].file {
		t.Error("a range onto the head")
	}
	drawn(m, "esc", "k")
	d := m.details[detailKey(m.selected())]
	for i := range d.Threads {
		if d.Threads[i].Body == "Split it up" {
			d.Threads[i].Comment = "C7" // (as GitHub has it, fetched again)
		}
	}
	m.tabCache.key = tabKey{}
	drawn(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Split it up" || !strings.Contains(ansi.Strip(m.ask.heading), "my draft on a.rb, the whole file") {
		t.Fatalf("not editing it: %+v", m.ask)
	}
	press(m, "esc")
	drawn(m, "x")
	if m.confirm == nil {
		t.Fatal("x: not asked")
	}
	press(m, "y")
	if got := s.lastOf("github_edit_draft"); got != "github_edit_draft C7 " {
		t.Errorf("sent %q", got)
	}
}

// On its file's head: its name in the accent, bold, the row not shaded
func TestLineModeFileMark(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	m, _ := linesModel(t, 150)
	m.tabCache.key = tabKey{}
	drawn(m, "c", "k")
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(ansi.Strip(l), "a.rb") {
			if !strings.Contains(l, sgrOf(accent.Bold(true))+"a.rb") || strings.Contains(l, sgrOf(cursorRow)) {
				t.Errorf("not marked so: %q", l)
			}
			return
		}
	}
	t.Error("no head")
}
