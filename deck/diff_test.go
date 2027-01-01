package main

import (
	"deck/pullrequest"
	"strings"
	"testing"
)

// Numbered as its side's file, 5 lines before those commented; its header,
// "\ No newline" left out
func TestHunkLines(t *testing.T) {
	hunk := []string{"@@ -1,9 +1,9 @@", " a", " b", " c", " d", " e", " f", "-g", "+G", `\ No newline at end of file`, "-h", "+H"}
	got := func(th pullrequest.Thread) string {
		var s []string
		for _, l := range hunkLines(thread{Thread: th}) {
			m := " "
			if l.Mark {
				m = "▌"
			}
			s = append(s, m+itoa(l.Num)+string(l.Sign)+l.Text)
		}
		return strings.Join(s, " ")
	}
	// numbers: the first kept line's
	th := pullrequest.Thread{Line: 8, Hunk: hunk[1:], HunkOld: 1, HunkNew: 1}
	if g := got(th); g != " 5 e  6 f  0-g  7+G  0-h ▌8+H" {
		t.Errorf("one line: %s", g)
	}
	th.Start = 7
	if g := got(th); g != " 3 c  4 d  5 e  6 f  0-g ▌7+G ▌0-h ▌8+H" {
		t.Errorf("two lines: %s", g)
	}
	th = pullrequest.Thread{Line: 8, Side: "LEFT", Hunk: hunk[:len(hunk)-1], HunkOld: 1, HunkNew: 1}
	if g := got(th); g != " 4 d  5 e  6 f  7-g  0+G ▌8-h" {
		t.Errorf("the old file's: %s", g)
	}
	th = pullrequest.Thread{Line: 2, Hunk: []string{"+x", "+y"}} // numbers not known: none
	if g := got(th); g != " 0+x ▌0+y" {
		t.Errorf("no numbers: %s", g)
	}
}
