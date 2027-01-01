package main

import (
	"deck/board"
	"deck/diff"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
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
// linesDiff, someone else's, its commit known, so wide (split, past 160 inside its cards)
func linesModel(t *testing.T, width int) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	s.replies["github_pr_head_oid"] = "abc123"
	m.width, m.height = width, 40
	s.replies["github_pr_diff"] = linesDiff
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Group = board.Review
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	return m, s
}

// j k across hunks, a removed line the old code's; v a range, across sides;
// sent on the diff's commit
func TestLineMode(t *testing.T) {
	m, s := linesModel(t, 150)
	drawn(m, "c")
	if !m.lineOn() || m.lines.at != 1 || !m.paneCodes[0].File {
		t.Fatalf("not on the first line: %+v", m.lines)
	}
	lines := strings.Split(screen(m), "\n")
	if got := lines[len(lines)-1]; !strings.HasPrefix(got, "  "+glyphs.ModeLines+" "+glyphs.GitHub+"  ") || m.barModeOf() != theme.ModeLines {
		t.Errorf("its mode not told: %q", got)
	}
	drawn(m, "j")
	if _, _, first, _ := m.lineRange(); first != (diff.Ref{Side: "LEFT", Num: 2}) {
		t.Errorf("a removed line: %+v", first)
	}
	drawn(m, "v", "j", "j")
	from, to, first, last := m.lineRange()
	if from != 2 || to != 4 || first != (diff.Ref{Side: "LEFT", Num: 2}) || last != (diff.Ref{Side: "RIGHT", Num: 3}) {
		t.Fatalf("range %d-%d: %+v %+v", from, to, first, last)
	}
	drawn(m, "þ")
	if c := m.paneCodes[m.lines.at]; c.Hunk != 1 || c.Right != (diff.Ref{Side: "RIGHT", Num: 10}) {
		t.Errorf("þ: %+v", c)
	}
	drawn(m, "esc", "ß", "j", "v", "j", "j", "c")
	if m.ask == nil || !strings.Contains(ansi.Strip(m.ask.heading), "a.rb, lines 2 (old) to 3") {
		t.Fatalf("no prompt, or not on its lines: %+v", m.ask)
	}
	typed(m, "Why?")
	press(m, "enter")
	if got := s.lastOf("github_draft_comment"); got != "github_draft_comment acme/api 4127 abc123 a.rb LEFT:RIGHT 2 3 Why?" {
		t.Errorf("sent %q", got)
	}
	if v := screen(m); !strings.Contains(v, "Why?") {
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
	if !c.Split || c.Left != (diff.Ref{Side: "LEFT", Num: 2}) || c.Right != (diff.Ref{Side: "RIGHT", Num: 2}) {
		t.Fatalf("not split, or not the changed row: %+v", c)
	}
	if _, _, l, _ := m.lineRange(); l != (diff.Ref{Side: "RIGHT", Num: 2}) {
		t.Errorf("on the new code first: %+v", l)
	}
	drawn(m, "h")
	if _, _, l, _ := m.lineRange(); l != (diff.Ref{Side: "LEFT", Num: 2}) {
		t.Errorf("h: %+v", l)
	}
	drawn(m, "k")
	if _, _, l, _ := m.lineRange(); l != (diff.Ref{Side: "RIGHT", Num: 1}) {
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
	if v := screen(m); strings.Contains(v, "│ Hm") || !strings.Contains(s.last(s.failed), "Pushed to since") {
		t.Errorf("kept, or not told: %q", s.last(s.failed))
	}
	drawn(m, "c")
	if m.ask == nil || m.ask.Input.Value() != "Hm" {
		t.Errorf("not written again: %+v", m.ask)
	}
}

// Off a pull request's Code tab, full screen: c as ever
func TestLineModeOff(t *testing.T) {
	m, _ := linesModel(t, 150)
	press(m, "tab")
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

// lineOnStop: line mode's cursor stepped (j, from the file's top) onto
// the comment keyed key
func lineOnStop(t *testing.T, m *model, key string) {
	t.Helper()
	for m.lines.at > 0 || m.lines.stop != "" {
		drawn(m, "k")
	}
	for range 40 {
		if m.lines.stop == key {
			return
		}
		drawn(m, "j")
	}
	t.Fatalf("never on %s: on %+v", key, m.lines)
}

// Each comment under a line in turn; x deals with one as comment mode does
func TestLineModeDrop(t *testing.T) {
	m, s := linesModel(t, 150)
	r := m.selected()
	d := m.details[detailKey(r)]
	if d == nil {
		t.Fatal("no details")
	}
	d.Threads = append(d.Threads, pullrequest.Thread{Path: "a.rb", Line: 3, Start: 2, Side: "RIGHT", Body: "Rename it", Draft: true, Mine: true, Comment: "C9"})
	m.tabCache.key = tabKey{}
	drawn(m, "c", "x")
	if m.confirm != nil || !strings.Contains(m.note, "x on a comment") {
		t.Errorf("x on a line: %q", m.note)
	}
	drawn(m, "v", "j", "j", "j", "j")
	if m.lines.stop != "" {
		t.Fatalf("a range onto a comment: %q", m.lines.stop)
	}
	drawn(m, "esc")
	lineOnStop(t, m, "C9")
	if at := m.paneCodes[m.lines.at]; at.Right != (diff.Ref{Side: "RIGHT", Num: 3}) {
		t.Errorf("not under its line: %+v", at)
	}
	drawn(m, "v")
	if m.lines.anchor >= 0 {
		t.Error("a range from a comment")
	}
	drawn(m, "x")
	if m.confirm == nil {
		t.Fatal("x on my draft: not asked")
	}
	press(m, "y")
	if got := s.lastOf("github_edit_draft"); got != "github_edit_draft C9 " {
		t.Errorf("sent %q", got)
	}
	drawn(m, "k")
	if m.lines.stop != "" || m.paneCodes[m.lines.at].Right != (diff.Ref{Side: "RIGHT", Num: 3}) {
		t.Errorf("k: not back on its line: %+v", m.lines)
	}
}

// c on my draft: it edited, its box in its place; c on its line: a new
// comment, its box under the line
func TestLineModeEdit(t *testing.T) {
	m, s := linesModel(t, 150)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, pullrequest.Thread{Path: "a.rb", Line: 3, Start: 2, Side: "RIGHT", Body: "Rename it", Draft: true, Mine: true, Comment: "C9", At: m.now})
	m.tabCache.key = tabKey{}
	drawn(m, "c")
	lineOnStop(t, m, "C9")
	drawn(m, "c")
	if m.ask == nil || m.ask.talk == nil || !m.ask.talk.edit || m.ask.Input.Value() != "Rename it" {
		t.Fatalf("not editing it: %+v", m.ask)
	}
	if view := screen(m); strings.Count(view, "Rename it") != 1 || !strings.Contains(view, glyphs.Comment+"  Rename it") {
		t.Fatalf("not in its place:\n%s", view)
	}
	typed(m, ", please")
	press(m, "enter")
	if got := s.lastOf("github_edit_comment"); got != "github_edit_comment C9 Rename it, please" {
		t.Errorf("sent %q", got)
	}
	drawn(m, "k", "c")
	if m.ask == nil || m.ask.Input.Value() != "" || m.ask.talk == nil || m.ask.talk.code < 0 || ansi.Strip(m.ask.lead+m.ask.heading) != "comment on a.rb, line 3" {
		t.Fatalf("on its line: not a new comment: %+v", m.ask)
	}
	lines := strings.Split(screen(m), "\n")
	// As a thread of mine once drafted, dashed; open, no head, the pencil in
	// its input's prompt.
	line, top, head, input := lineOf(lines, "three"), lineOf(lines, "▎ ╭┄"), lineOf(lines, glyphs.GitHub+" draft"), lineOf(lines, "┆ "+glyphs.GitHub+"  ")
	if line < 0 || top != line+1 || head >= 0 || input != top+1 || !strings.Contains(lines[input+1], "╰┄") {
		t.Errorf("its box not under its line, a thread's card (%d, %d, %d, %d):\n%s", line, top, head, input, strings.Join(lines, "\n"))
	}
}

// The file's head: a comment on the whole file, no range from it nor onto it
func TestLineModeFile(t *testing.T) {
	m, s := linesModel(t, 150)
	drawn(m, "c", "k")
	if !m.paneCodes[m.lines.at].File {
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
	lines := strings.Split(screen(m), "\n")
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
	if m.paneCodes[m.lines.at].File {
		t.Error("a range onto the head")
	}
	drawn(m, "esc", "k", "k", "k")
	d := m.details[detailKey(m.selected())]
	for i := range d.Threads {
		if d.Threads[i].Body == "Split it up" {
			d.Threads[i].Comment = "C7"
		}
	}
	m.gen++
	m.View()
	if !m.paneCodes[m.lines.at].File || m.lines.stop != "" {
		t.Fatalf("not on the head: %+v", m.lines)
	}
	lineOnStop(t, m, "C7")
	drawn(m, "c")
	if m.ask == nil || m.ask.Input.Value() != "Split it up" || m.ask.talk == nil || !m.ask.talk.edit {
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
	colorsOn(t, termenv.TrueColor)
	m, _ := linesModel(t, 150)
	m.tabCache.key = tabKey{}
	drawn(m, "c", "k")
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(ansi.Strip(l), "a.rb") {
			if !strings.Contains(l, ui.SGR(theme.Accent.Bold(true))+"a.rb") || strings.Contains(l, ui.SGR(theme.CursorRow)) {
				t.Errorf("not marked so: %q", l)
			}
			return
		}
	}
	t.Error("no head")
}

// On someone's thread: c a reply in it (a draft), its box in the tab under their
// comment; x its thread resolved
func TestLineModeThread(t *testing.T) {
	m, s := linesModel(t, 150)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, pullrequest.Thread{ID: "t5", Path: "a.rb", Line: 2, Side: "RIGHT", Author: "bob", Body: "Why deux?", At: m.now, Comment: "C5"})
	m.gen++
	drawn(m, "c")
	lineOnStop(t, m, "C5")
	drawn(m, "c")
	if m.ask == nil || m.ask.talk == nil || m.ask.talk.edit {
		t.Fatalf("not a reply: %+v", m.ask)
	}
	typed(m, "Because")
	lines := strings.Split(screen(m), "\n")
	if said, box := lineOf(lines, "Why deux?"), lineOf(lines, glyphs.Comment+"  Because"); said < 0 || box <= said || box > said+3 {
		t.Fatalf("its box not under the comment (%d, %d):\n%s", said, box, strings.Join(lines, "\n"))
	}
	press(m, "enter")
	if got := s.lastOf("github_draft_reply"); !strings.Contains(got, "Because") || !strings.Contains(got, "t5") {
		t.Errorf("sent %q", got)
	}
	m.View()
	lineOnStop(t, m, "C5")
	drawn(m, "x")
	if got := s.lastOf("github_resolve"); got != "github_resolve t5 true" {
		t.Errorf("x: %q", got)
	}
}

// A comment on a line, left (esc): back in its box next time, told so
func TestLineModeDraftKept(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c", "c")
	typed(m, "Half a thought")
	press(m, "esc")
	if m.ask != nil || !m.lineOn() {
		t.Fatal("esc: still open, or line mode off")
	}
	drawn(m, "j", "c")
	if m.ask == nil || m.ask.Input.Value() != "" {
		t.Fatalf("another line's: %+v", m.ask)
	}
	press(m, "esc")
	drawn(m, "k", "c")
	if m.ask == nil || m.ask.Input.Value() != "Half a thought" {
		t.Fatalf("not back: %+v", m.ask)
	}
}

// A comment written, enter: shown at once, its card dashed until GitHub
// takes it (an id of its own), as its box was; then as any thread
func TestLineModeSending(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c", "c")
	typed(m, "Not this")
	press(m, "enter")
	lines := strings.Split(screen(m), "\n")
	if body := lineOf(lines, "Not this"); body < 0 || !strings.Contains(lines[body], "┆ Not this") || lineOf(lines, "▎ ╭┄") < 0 {
		t.Fatalf("not dashed, sent:\n%s", strings.Join(lines, "\n"))
	}
	if head := lineOf(lines, glyphs.Sending+" sending…"); head < 0 || strings.Contains(lines[head], "me ·") || strings.Contains(lines[head], "ago") {
		t.Errorf("not told sending, or who, when told:\n%s", strings.Join(lines, "\n"))
	}
	d := m.details[detailKey(m.selected())]
	for i := range d.Threads {
		if d.Threads[i].Body == "Not this" {
			d.Threads[i].ID, d.Threads[i].Comment = "t9", "C9"
		}
	}
	m.gen++
	lines = strings.Split(screen(m), "\n")
	if body := lineOf(lines, "Not this"); body < 0 || !strings.Contains(lines[body], "│ Not this") || lineOf(lines, "▎ ╭┄") >= 0 {
		t.Errorf("taken, still dashed:\n%s", strings.Join(lines, "\n"))
	}
}

// Its new text at once, dashed until GitHub takes it; refused: the comment
// as it was, what I typed left in its box
func TestLineModeEditSending(t *testing.T) {
	m, s := linesModel(t, 150)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, pullrequest.Thread{ID: "t9", Path: "a.rb", Line: 3, Side: "RIGHT", Body: "Rename it", Draft: true, Mine: true, Comment: "C9", At: m.now})
	m.gen++
	drawn(m, "c")
	lineOnStop(t, m, "C9")
	drawn(m, "c")
	typed(m, ", please")
	press(m, "enter")
	lines := strings.Split(screen(m), "\n")
	if head, body := lineOf(lines, glyphs.Sending+" sending…"), lineOf(lines, "┆ Rename it, please"); head < 0 || body != head+2 {
		t.Fatalf("not told sending, its new text dashed (%d, %d):\n%s", head, body, strings.Join(lines, "\n"))
	}
	d = m.details[detailKey(m.selected())]
	for i := range d.Threads {
		d.Threads[i].Sending = false
	}
	s.replies["github_edit_comment"] = "!Something went wrong"
	m.gen++
	m.View()
	lineOnStop(t, m, "C9")
	drawn(m, "c")
	typed(m, " now")
	press(m, "enter")
	if view := screen(m); len(s.failed) == 0 || strings.Contains(view, "sending…") || !strings.Contains(view, glyphs.Comment+"  Rename it, please now") {
		t.Errorf("refused: not left in its box (%q):\n%s", s.last(s.failed), view)
	}
	if d = m.details[detailKey(m.selected())]; d.Threads[len(d.Threads)-1].Body != "Rename it, please" {
		t.Errorf("refused: not back as it was: %q", d.Threads[len(d.Threads)-1].Body)
	}
	lineOnStop(t, m, "C9")
	drawn(m, "c")
	if m.ask == nil || m.ask.Input.Value() != "Rename it, please now" {
		t.Errorf("refused: its text lost: %+v", m.ask)
	}
}

// A cursor's cyan, a range's blue
func TestLineModeColors(t *testing.T) {
	m, _ := linesModel(t, 150)
	was := theme.ModeStyles
	t.Cleanup(func() { theme.ModeStyles = was; theme.UseMode(theme.ModeNormal) })
	tone := func(c string) theme.ModeTones {
		return theme.ModeTones{Band: lipgloss.NewStyle().Background(lipgloss.Color(c)), BandCap: lipgloss.NewStyle().Foreground(lipgloss.Color(c)),
			CursorRow: lipgloss.NewStyle().Background(lipgloss.Color(c)), FrameLit: lipgloss.NewStyle().Foreground(lipgloss.Color(c))}
	}
	theme.ModeStyles = map[theme.Mode]theme.ModeTones{theme.ModeNormal: tone("#111111"), theme.ModeLines: tone("#222222"), theme.ModeVisual: tone("#333333")}
	colorsOn(t, termenv.TrueColor)
	for _, c := range []struct {
		keys []string
		mode theme.Mode
		sgr  string
	}{{nil, theme.ModeNormal, "17;17;17"}, {[]string{"c"}, theme.ModeLines, "34;34;34"}, {[]string{"v"}, theme.ModeVisual, "51;51;51"}} {
		drawn(m, c.keys...)
		view := m.View()
		if m.barModeOf() != c.mode || !strings.Contains(view, "48;2;"+c.sgr) {
			t.Errorf("%v: mode %v, its color not drawn (%s)", c.keys, m.barModeOf(), c.sgr)
		}
	}
}

func TestLineModeEnds(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c", "G")
	if last := len(m.paneCodes) - 1; m.lines.at != last || m.lines.stop != "" {
		t.Fatalf("G: on %d, not %d", m.lines.at, last)
	}
	drawn(m, "g", "g")
	if m.lines.at != 0 || !m.paneCodes[0].File || !m.lineOn() {
		t.Fatalf("gg: on %d, line mode %v", m.lines.at, m.lineOn())
	}
}
