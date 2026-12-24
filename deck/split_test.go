package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// A hunk's rows, side by side: a line kept on both (its old number on
// the left), those removed by those added, first with first, the side
// with fewer blank under its own
func TestSplitRows(t *testing.T) {
	lines := []diffLine{{' ', 10, "a", false, 0}, {'-', 11, "b", false, 0}, {'-', 12, "c", false, 0}, {'+', 11, "B", false, 0},
		{' ', 12, "d", false, 0}, {'+', 13, "e", false, 0}, {'-', 14, "f", false, 0}}
	got := fmt.Sprint(splitRows(lines, 10))
	if want := "[{0 0 10} {1 3 0} {2 -1 0} {4 4 13} {-1 5 0} {6 -1 0}]"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// inStop: the lines of s, each cut to its columns (see stop), plain
func inStop(lines []string, s stop) string {
	var out []string
	for _, l := range lines[s.from:s.to] {
		out = append(out, strings.TrimSpace(ansi.Strip(ansi.Cut(l, s.left, w(l)-s.right))))
	}
	return strings.Join(out, " ")
}

// Wide enough, the Code tab's hunks split: the old code left, the new
// right, row for row; a thread under its line, on its side, its stops
// there (their columns its card's alone); narrower, unified
func TestSplitHunk(t *testing.T) {
	now := time.Now()
	threads := []thread{
		{ID: "T1", Comment: "K1", Path: "app/models/invoice.rb", Line: 12, Side: "RIGHT", Author: "bob", Body: "Clamp it?", At: now},
		{ID: "T2", Comment: "K2", Path: "app/models/invoice.rb", Line: 11, Side: "LEFT", Author: "dave", Body: "Why not keep sum?", At: now},
	}
	lines, stops := diffTabStops(parseDiff(sampleDiff), threads, splitMinWidth+4, now, time.Time{}, codeView{})
	plainLines := strings.Split(ansi.Strip(strings.Join(lines, "\n")), "\n")
	find := func(s string) int {
		for i, l := range plainLines {
			if strings.Contains(l, s) {
				return i
			}
		}
		t.Fatalf("no %q:\n%s", s, strings.Join(plainLines, "\n"))
		return -1
	}
	half := w(lines[0]) / 2
	kept, changed := plainLines[find("def total")], plainLines[find("lines.sum")]
	if strings.Count(kept, "def total") != 2 || !strings.Contains(changed, "amount = lines.sum") ||
		strings.Index(changed, "lines.sum(&:amount)") > half || strings.Index(changed, "amount = lines") < half {
		t.Errorf("not side by side:\n%s", strings.Join(plainLines, "\n"))
	}
	if !strings.Contains(kept, "10 │") || strings.Count(plainLines[find(" end")], "│") < 4 {
		t.Errorf("no numbers on both sides:\n%s", strings.Join(plainLines, "\n"))
	}
	dave, bob := find("Why not keep sum?"), find("Clamp it?")
	if dave > bob || strings.Index(plainLines[dave], "Why") > half || strings.Index(plainLines[bob], "Clamp") < half {
		t.Errorf("threads not on their sides, under their lines:\n%s", strings.Join(plainLines, "\n"))
	}
	byKey := map[string]stop{}
	for _, s := range stops {
		byKey[s.key] = s
	}
	if got := inStop(lines, byKey["K2"]); !strings.Contains(got, "Why not keep sum?") || strings.Contains(got, "│ ") && strings.Contains(got, "Clamp") {
		t.Errorf("dave's stop: %q", got)
	}
	if got := inStop(lines, byKey["K1"]); !strings.Contains(got, "Clamp it?") || strings.Contains(got, "def") {
		t.Errorf("bob's stop: %q", got)
	}
	// Narrower: unified
	unified := ansi.Strip(strings.Join(diffTab(parseDiff(sampleDiff), threads, splitMinWidth+3, now, time.Time{}), "\n"))
	for _, l := range strings.Split(unified, "\n") {
		if strings.Count(l, "def total") > 1 {
			t.Errorf("split, too narrow:\n%s", unified)
		}
	}
}

// A split hunk colored as the unified one: one block, the hunk whole
// (colored for either, not asked again), each side's lines from it
func TestSplitColored(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	startCode()
	t.Cleanup(func() { codes.on = false; lipgloss.SetColorProfile(was) })
	d := parseDiff(sampleDiff)
	_ = diffTab(d, nil, 100, time.Time{}, time.Time{}) // (unified)
	key := codeKey{"app/models/invoice.rb", strings.Join(lineTexts(d.files[0].hunks[0].lines), "\n")}
	if !codes.wanted[key] {
		t.Fatalf("not asked as a block: %v", codes.wanted)
	}
	fetchCode()
	gotCode(codeMsg{keys: []codeKey{key}, lines: [][]string{{"TOTAL", "OLD", "NEW", "MAX", "END"}}})
	split := ansi.Strip(strings.Join(diffTab(d, nil, splitMinWidth+4, time.Time{}, time.Time{}), "\n"))
	if len(codes.wanted) != 0 || strings.Count(split, "TOTAL") != 2 || !strings.Contains(split, "OLD") || !strings.Contains(split, "NEW") {
		t.Errorf("not colored as the unified hunk (asked %v):\n%s", codes.wanted, split)
	}
	for _, l := range strings.Split(split, "\n") {
		if strings.Contains(l, "OLD") && (!strings.Contains(l, "NEW") || strings.Index(l, "OLD") > strings.Index(l, "NEW")) {
			t.Errorf("not side by side: %q", l)
		}
	}
}

// A thread on the new code, over a kept line: marked on its right alone
func TestSplitMarksKept(t *testing.T) {
	now := time.Now()
	threads := []thread{{ID: "T1", Comment: "K1", Path: "app/models/invoice.rb", Line: 12, Start: 10, Side: "RIGHT", Author: "bob", Body: "Hm", At: now}}
	lines, _ := diffTabStops(parseDiff(sampleDiff), threads, splitMinWidth+4, now, time.Time{}, codeView{})
	half := w(lines[0]) / 2
	for _, l := range strings.Split(ansi.Strip(strings.Join(lines, "\n")), "\n") {
		if !strings.Contains(l, "def total") {
			continue
		}
		left, right := []rune(l)[:half], []rune(l)[half:]
		if strings.Contains(string(left), "▎") || !strings.Contains(string(right), "▎") {
			t.Errorf("marked: %q", l)
		}
		return
	}
	t.Fatal("no kept line")
}
