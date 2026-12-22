package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// longDiff: files files, a hunk each of lines lines (its first one: "fN
// starts")
func longDiff(files, lines int) string {
	var b strings.Builder
	for f := 1; f <= files; f++ {
		fmt.Fprintf(&b, "diff --git a/f%d.rb b/f%d.rb\n--- a/f%d.rb\n+++ b/f%d.rb\n@@ -1,%d +1,%d @@\n", f, f, f, f, lines, lines)
		fmt.Fprintf(&b, "+f%d starts\n", f)
		for i := 1; i < lines; i++ {
			fmt.Fprintf(&b, " line %d\n", i)
		}
	}
	return b.String()
}

// atTop: whether the line with text in view is atop the pane's window,
// under its file's head: the pane's head's bottom, then its file's (its
// border, its name, its rule), then it
func atTop(view, text string) bool {
	lines := strings.Split(ansi.Strip(view), "\n")
	file := strings.TrimSuffix(text, " starts") + ".rb"
	for i, l := range lines {
		if strings.Contains(l, text) && i >= 4 {
			return strings.Contains(lines[i-4], "╰───┴") && strings.Contains(lines[i-3], "╭") &&
				strings.Contains(lines[i-2], file) && strings.Contains(lines[i-1], "├")
		}
	}
	return false
}

// Full screen, on the Code tab, a file at a time: ctrl+n, ctrl+p the
// next file, the previous one, its first hunk atop the window under its
// head, marked; þ ß none further in it: as it was. Beside the list: from
// row to row needing me still
func TestHunkJumps(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	s.replies["github_pr_diff"] = longDiff(5, 30)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	at := m.cursor
	press(m, "þ")
	if m.cursor == at {
		t.Fatal("beside the list: not on to the next row needing me")
	}
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	for _, f := range []string{"f2", "f3"} { // (f1: atop already)
		press(m, "ctrl+n")
		if v := m.View(); !atTop(v, f+" starts") || strings.Contains(ansi.Strip(v), "f1 starts") {
			t.Errorf("%s: not atop, alone:\n%s", f, ansi.Strip(v))
		}
	}
	press(m, "ctrl+p")
	if !atTop(m.View(), "f2 starts") {
		t.Errorf("back: not atop")
	}
	// The arrow on it, alone; scrolled off, gone
	if v := ansi.Strip(m.View()); strings.Count(v, gHunk) != 1 || !strings.Contains(v, gHunk+"  1 │ + f2 starts") {
		t.Errorf("no arrow on it:\n%s", v)
	}
	press(m, "j")
	if v := ansi.Strip(m.View()); strings.Contains(v, gHunk) {
		t.Errorf("an arrow still, scrolled:\n%s", v)
	}
	press(m, "k")
	press(m, "ctrl+p")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "f1 starts") || m.scroll != 0 {
		t.Errorf("back to the first: scrolled %d", m.scroll)
	}
	press(m, "ß")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "f1 starts") {
		t.Errorf("before the first: moved:\n%s", v)
	}
	for range 4 {
		press(m, "ctrl+n")
		_ = m.View()
	}
	was := m.scroll
	press(m, "þ")
	if v := ansi.Strip(m.View()); m.scroll != was || !strings.Contains(v, "f5 starts") {
		t.Errorf("past the last: moved (%d, was %d):\n%s", m.scroll, was, v)
	}
	// G, gg: in the file shown, its last one marked, the window at its
	// end; its first, at its top
	press(m, "G")
	if v := ansi.Strip(m.View()); m.hunkAt() != m.paneHunks[len(m.paneHunks)-1] || !strings.Contains(v, "line 29") || !strings.Contains(v, "The last file") {
		t.Errorf("G: not on the last, at the end (%d):\n%s", m.hunkAt(), v)
	}
	was = m.scroll
	press(m, "ß")
	if _ = m.View(); m.scroll != was {
		t.Errorf("G, then back, none before its one: moved (%d, was %d)", m.scroll, was)
	}
	press(m, "g", "g")
	if v := ansi.Strip(m.View()); !strings.Contains(v, gHunk+"  1 │ + f5 starts") || m.scroll != 0 {
		t.Errorf("gg: not on the first of its file, scrolled %d:\n%s", m.scroll, v)
	}
	press(m, "ß")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "f5 starts") || m.scroll != 0 {
		t.Errorf("gg, then back: not as it was:\n%s", v)
	}
}

// A hunk down its file: atop, under its file's head pinned
func TestHunkJumpPinned(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	var b strings.Builder
	b.WriteString("diff --git a/f1.rb b/f1.rb\n--- a/f1.rb\n+++ b/f1.rb\n")
	for _, at := range []int{1, 100} {
		fmt.Fprintf(&b, "@@ -%d,30 +%d,30 @@\n+f1 at %d\n", at, at, at)
		for i := 1; i < 30; i++ {
			fmt.Fprintf(&b, " line %d\n", at+i)
		}
	}
	s.replies["github_pr_diff"] = b.String()
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	press(m, "þ")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	for i, l := range lines {
		if strings.Contains(l, "f1 at 100") {
			if !strings.Contains(lines[i-3], "↑") || !strings.Contains(lines[i-2], "f1.rb") || !strings.Contains(lines[i-1], "├") ||
				!strings.Contains(l, gHunk) {
				t.Errorf("not atop under its head pinned:\n%s", strings.Join(lines, "\n"))
			}
			return
		}
	}
	t.Errorf("not shown:\n%s", strings.Join(lines, "\n"))
}

// The hunk arrow shown always: none jumped to, on the window's first hunk
// in sight; scrolled, on the first one in sight then
func TestHunkArrowAlways(t *testing.T) {
	m, _ := focusModel(t, longDiff(3, 12))
	press(m, "tab") // (beside the list: every file)
	if !strings.Contains(m.View(), gHunk) {
		t.Fatalf("no arrow, none jumped to:\n%s", ansi.Strip(m.View()))
	}
	for range 5 {
		m.detailDown()
		_ = m.View()
	}
	if m.scroll == 0 {
		t.Fatal("not scrolled")
	}
	if !strings.Contains(m.View(), gHunk) {
		t.Errorf("no arrow, scrolled:\n%s", ansi.Strip(m.View()))
	}
}

// A diff's tab: kept as built while it's moved in, its files picked, other
// messages come (a large one takes long to draw, j held piled up); built
// again once what it shows changed: a comment, a file viewed, the colors
func TestDiffKept(t *testing.T) {
	m, _ := focusModel(t, longDiff(3, 30))
	key := detailKey(m.selected())
	built := func() *string { _ = m.View(); return &m.tabCache.lines[0] }
	was := built()
	kept := func(what string) {
		t.Helper()
		if now := built(); now != was {
			t.Errorf("%s: built again", what)
			was = now
		}
	}
	again := func(what string) {
		t.Helper()
		now := built()
		if now == was {
			t.Errorf("%s: as it was", what)
		}
		was = now
	}
	for _, k := range []string{"j", "k", "ctrl+d", "þ", "ß", "ctrl+n", "ctrl+p", "c", "j", "j", "esc", "ctrl+t", "down", "esc"} {
		press(m, k)
		kept(k)
	}
	m.Update(notesMsg{})
	kept("a message")

	m.details[key].Threads = append(m.details[key].Threads, thread{ID: "new", Path: "f1.rb", Line: 2, Author: "bob", Body: "Why?"})
	again("a comment")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Why?") {
		t.Errorf("the comment not shown:\n%s", v)
	}
	th := m.details[key].Threads
	th[len(th)-1].Body = "Why so?" // (in place)
	again("a comment edited")
	press(m, "w")
	again("a file viewed")
	m.Update(codeMsg{})
	again("the colors")
	m.Update(tea.WindowSizeMsg{Width: m.width - 10, Height: m.height})
	again("the width")
}
