package main

import (
	"deck/diff"
	"deck/pullrequest"
	"deck/ui"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func inStop(lines []string, s stop) string {
	var out []string
	for _, l := range lines[s.from:s.to] {
		out = append(out, strings.TrimSpace(ansi.Strip(ansi.Cut(l, s.left, ui.Width(l)-s.right))))
	}
	return strings.Join(out, " ")
}

// Wide enough, a hunk splits: old code left, new right; narrower, unified.
func TestSplitHunk(t *testing.T) {
	now := time.Now()
	threads := []pullrequest.Thread{
		{ID: "T1", Comment: "K1", Path: "app/models/invoice.rb", Line: 12, Side: "RIGHT", Author: "bob", Body: "Clamp it?", At: now},
		{ID: "T2", Comment: "K2", Path: "app/models/invoice.rb", Line: 11, Side: "LEFT", Author: "dave", Body: "Why not keep sum?", At: now},
	}
	lines, stops := diffTabStops(parseDiff(sampleDiff), threads, diff.SplitMinWidth+4, now, time.Time{}, diff.View{})
	plainLines := strings.Split(plainText(lines), "\n")
	find := func(s string) int {
		for i, l := range plainLines {
			if strings.Contains(l, s) {
				return i
			}
		}
		t.Fatalf("no %q:\n%s", s, strings.Join(plainLines, "\n"))
		return -1
	}
	half := ui.Width(lines[0]) / 2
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
	unified := plainText(diffTab(parseDiff(sampleDiff), threads, diff.SplitMinWidth+3, now, time.Time{}))
	for _, l := range strings.Split(unified, "\n") {
		if strings.Count(l, "def total") > 1 {
			t.Errorf("split, too narrow:\n%s", unified)
		}
	}
}

// A split hunk is colored once, for both sides.
func TestSplitColored(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	ui.StartCode()
	t.Cleanup(func() { ui.Codes.On = false })
	d := parseDiff(sampleDiff)
	_ = diffTab(d, nil, 100, time.Time{}, time.Time{})
	key := ui.CodeKey{Lang: "app/models/invoice.rb", Text: strings.Join(ui.LineTexts(d.Files[0].Hunks[0].Lines), "\n")}
	if !ui.Codes.Wanted[key] {
		t.Fatalf("not asked as a block: %v", ui.Codes.Wanted)
	}
	ui.FetchCode()
	ui.GotCode(ui.CodeMsg{Keys: []ui.CodeKey{key}, Lines: [][]string{{"TOTAL", "OLD", "NEW", "MAX", "END"}}})
	split := plainText(diffTab(d, nil, diff.SplitMinWidth+4, time.Time{}, time.Time{}))
	if len(ui.Codes.Wanted) != 0 || strings.Count(split, "TOTAL") != 2 || !strings.Contains(split, "OLD") || !strings.Contains(split, "NEW") {
		t.Errorf("not colored as the unified hunk (asked %v):\n%s", ui.Codes.Wanted, split)
	}
	for _, l := range strings.Split(split, "\n") {
		if strings.Contains(l, "OLD") && (!strings.Contains(l, "NEW") || strings.Index(l, "OLD") > strings.Index(l, "NEW")) {
			t.Errorf("not side by side: %q", l)
		}
	}
}

// A thread on new code over a kept line is marked on the right alone.
func TestSplitMarksKept(t *testing.T) {
	now := time.Now()
	threads := []pullrequest.Thread{{ID: "T1", Comment: "K1", Path: "app/models/invoice.rb", Line: 12, Start: 10, Side: "RIGHT", Author: "bob", Body: "Hm", At: now}}
	lines, _ := diffTabStops(parseDiff(sampleDiff), threads, diff.SplitMinWidth+4, now, time.Time{}, diff.View{})
	half := ui.Width(lines[0]) / 2
	for _, l := range strings.Split(plainText(lines), "\n") {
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
