package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// A thread's code: numbered as its side's file, those commented marked
// (its last ones on its side, the other side's among them too), 5 lines
// before them; its header, "\ No newline" left out
func TestHunkLines(t *testing.T) {
	hunk := []string{"@@ -1,9 +1,9 @@", " a", " b", " c", " d", " e", " f", "-g", "+G", `\ No newline at end of file`, "-h", "+H"}
	got := func(th thread) string {
		var s []string
		for _, l := range hunkLines(th) {
			m := " "
			if l.mark {
				m = "▌"
			}
			s = append(s, m+itoa(l.num)+string(l.sign)+l.text)
		}
		return strings.Join(s, " ")
	}
	// (numbers: the first kept line's, as github_pr_details tells them)
	th := thread{Line: 8, Hunk: hunk[1:], HunkOld: 1, HunkNew: 1}
	if g := got(th); g != " 5 e  6 f  0-g  7+G  0-h ▌8+H" {
		t.Errorf("one line: %s", g)
	}
	th.Start = 7
	if g := got(th); g != " 3 c  4 d  5 e  6 f  0-g ▌7+G ▌0-h ▌8+H" {
		t.Errorf("two lines: %s", g)
	}
	th = thread{Line: 8, Side: "LEFT", Hunk: hunk[:len(hunk)-1], HunkOld: 1, HunkNew: 1}
	if g := got(th); g != " 4 d  5 e  6 f  7-g  0+G ▌8-h" {
		t.Errorf("the old file's: %s", g)
	}
	th = thread{Line: 2, Hunk: []string{"+x", "+y"}} // (numbers not known: none)
	if g := got(th); g != " 0+x ▌0+y" {
		t.Errorf("no numbers: %s", g)
	}
}

// A diff on neovim's backgrounds (code's for unchanged lines), each line
// as wide, a margin in it; the marks before
func TestDiffBlock(t *testing.T) {
	was, back, added, removed := lipgloss.ColorProfile(), codeBack, codes.added, codes.removed
	lipgloss.SetColorProfile(termenv.TrueColor)
	codeBack = lipgloss.NewStyle().Background(lipgloss.Color("#010101"))
	codes.added = lipgloss.NewStyle().Background(lipgloss.Color("#020202"))
	codes.removed = lipgloss.NewStyle().Background(lipgloss.Color("#030303"))
	t.Cleanup(func() {
		lipgloss.SetColorProfile(was)
		codeBack, codes.added, codes.removed = back, added, removed
	})
	lines := diffBlock([]diffLine{{' ', 9, "  def x", false, 0}, {'-', 0, "    1", false, 0}, {'+', 10, "    2", true, 0}}, "", 20, plain())
	want := []struct{ text, back string }{
		{"    9   def x", "48;2;1;1;1"}, {"      -   1", "48;2;3;3;3"}, {"▌  10 +   2", "48;2;2;2;2"}}
	for i, l := range lines {
		if s := ansi.Strip(l); strings.TrimRight(s, " ") != want[i].text || w(l) != 20 || !strings.Contains(l, want[i].back) {
			t.Errorf("line %d: %q (%d wide): %q", i, s, w(l), l)
		}
	}
}
