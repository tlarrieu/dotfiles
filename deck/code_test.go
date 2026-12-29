package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/agentd/wire"
)

// As is until neovim answers; in its fence's language, else the thread's
// file's
func TestCodeColored(t *testing.T) {
	back := codeBack
	colorsOn(t, termenv.TrueColor)
	codeBack = lipgloss.NewStyle() // no theme: the bar before fenced code
	startCode()
	t.Cleanup(func() { codes.on = false; codeBack = back; clear(mdCache) })
	clear(mdCache)
	body := "Look:\n\n```ruby\ndef x\nend\n```\n\n```\nputs 1\n```\n\n```suggestion\ny = 2\n```"
	lines := markdownIn(body, codeAt{file: "app/a.rb"}, 40, plain())
	if v := plainText(lines); !strings.Contains(v, "│ def x") || !strings.Contains(v, "+ y = 2") {
		t.Fatalf("not as is meanwhile:\n%s", v)
	}
	want := []codeKey{{"ruby", "def x\nend"}, {"app/a.rb", "puts 1"}, {"app/a.rb", "y = 2"}}
	for _, k := range want {
		if !codes.wanted[k] {
			t.Errorf("not asked: %+v (asked %v)", k, codes.wanted)
		}
	}
	if fetchCode() == nil || len(codes.wanted) != 0 || fetchCode() != nil {
		t.Fatal("not fetched once")
	}
	gotCode(codeMsg{keys: want, lines: [][]string{{"DEF", "END"}, {"PUTS"}, {"Y"}}})
	v := plainText(markdownIn(body, codeAt{file: "app/a.rb"}, 40, plain()))
	wantIn(t, v, "│ DEF", "│ END", "│ PUTS", "+ Y")
	// Asked again in another palette, not before
	markdownIn("```go\nx := 1\n```", codeAt{}, 40, plain())
	if fetchCode(); len(codes.wanted) != 0 {
		t.Error("wanted still")
	}
	markdownIn("```go\nx := 1\n```", codeAt{}, 40, plain())
	if len(codes.wanted) != 0 {
		t.Error("asked again")
	}
	forgetCode()
	markdownIn("```go\nx := 1\n```", codeAt{}, 41, plain())
	if !codes.wanted[codeKey{"go", "x := 1"}] {
		t.Error("not asked again in a new palette")
	}
	// No colors (NO_COLOR, not a terminal): as is, neovim's escapes not in it
	lipgloss.SetColorProfile(termenv.Ascii)
	clear(codes.wanted)
	if got := codeColored("ruby", "def x\nend"); got != nil || len(codes.wanted) != 0 {
		t.Errorf("colored without colors: %q", got)
	}
}

func TestColorCode(t *testing.T) {
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("no neovim")
	}
	keys := []codeKey{{"ruby", "def x\n  :y # z\nend"}, {"a.go", "x := 1"}, {"nosuchlanguage", "as is"}}
	out, err := colorCode(keys)
	got := out.Blocks
	if err != nil || len(got) != len(keys) {
		t.Fatalf("%v, %d blocks", err, len(got))
	}
	if !strings.HasPrefix(out.Added, "#") || !strings.HasPrefix(out.Removed, "#") {
		t.Errorf("diff backgrounds: %q, %q", out.Added, out.Removed)
	}
	for i, k := range keys {
		var plain []string
		for _, l := range got[i] {
			plain = append(plain, ansi.Strip(l))
		}
		if !slices.Equal(plain, strings.Split(k.text, "\n")) {
			t.Errorf("%s: text changed: %q", k.lang, plain)
		}
	}
	if !strings.Contains(got[0][0], "\x1b[38;2;") || !strings.Contains(got[1][0], "\x1b[38;2;") || got[2][0] != "as is" {
		t.Errorf("colors: %q", got)
	}
}

// A margin in it rather than a bar; a suggestion's marks kept
func TestCodeBack(t *testing.T) {
	old, oldInline := codeBack, codeInline
	codeBack = lipgloss.NewStyle().Background(lipgloss.Color("#123456"))
	codeInline = lipgloss.NewStyle().Background(lipgloss.Color("#654321"))
	colorsOn(t, termenv.TrueColor)
	t.Cleanup(func() { codeBack, codeInline = old, oldInline; clear(mdCache) })
	clear(mdCache)
	const on, inline = "48;2;18;52;86", "48;2;101;67;32"
	lines := markdown("Say `x` here\n\n```\ndef y\n```\n\n```suggestion\nz\n```", 20, plain())
	if sug := ansi.Strip(lines[len(lines)-1]); sug != " + z"+strings.Repeat(" ", 16) {
		t.Errorf("suggestion: %q", sug)
	}
	lines = lines[:len(lines)-3]
	if strings.Count(lines[0], inline) != 1 || strings.Contains(lines[0], on) {
		t.Errorf("inline: %q", lines[0])
	}
	fenced := lines[len(lines)-1]
	if !strings.Contains(fenced, on) || w(fenced) != 20 || ansi.Strip(fenced) != " def y"+strings.Repeat(" ", 14) {
		t.Errorf("fenced: %q (%d wide)", fenced, w(fenced))
	}
}

// Neovim failing on a block (its batch's colors lost): the diffs'
// backgrounds kept still, told apart
func TestGotCodeBacksOnFailure(t *testing.T) {
	on, added, removed, lines, used := codes.on, codes.added, codes.removed, codes.lines, codes.used
	defer func() {
		codes.on, codes.added, codes.removed, codes.lines, codes.used = on, added, removed, lines, used
	}()
	codes.on, codes.lines, codes.used = true, map[codeKey][]string{}, map[codeKey]int{}
	codes.added, codes.removed = lipgloss.NewStyle(), lipgloss.NewStyle()
	gotCode(codeMsg{keys: []codeKey{{"x.rb", "a"}}, lines: nil, added: "#c8d1c5", removed: "#e2bccb"})
	if codes.added.GetBackground() != lipgloss.Color("#c8d1c5") || codes.removed.GetBackground() != lipgloss.Color("#e2bccb") {
		t.Errorf("backgrounds lost with the blocks: %v %v", codes.added.GetBackground(), codes.removed.GetBackground())
	}
	if len(codes.lines) != 0 {
		t.Error("a failed block kept")
	}
}

// A reply being written: its code colored once its block is whole, not at each
// piece of it (a neovim each)
func TestCodeWritten(t *testing.T) {
	m, _, l := liveModel(t)
	colorsOn(t, termenv.TrueColor)
	startCode()
	t.Cleanup(func() { codes.on = false; clear(mdCache) })
	asked := 0
	write := func(text string) {
		t.Helper()
		for _, r := range text {
			events(m, l, wire.Event{Kind: wire.Delta, Text: string(r)})
			if fetchCode() != nil {
				asked++
				gotCode(codeMsg{keys: []codeKey{{"go", "x := 1\ny := 2"}}, lines: [][]string{{"EX", "WHY"}}})
			}
		}
	}
	events(m, l, wire.Event{Kind: wire.State, State: "running"})
	for _, open := range []string{"Look:\n\n```diff\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y\n", "```go\nx := 1\ny := 2\n"} {
		events(m, l, wire.Event{Kind: wire.Prompt, Text: "again"}, wire.Event{Kind: wire.Delta, Text: ""})
		if write(open); asked != 0 {
			t.Fatalf("asked %d times, still being written: %q", asked, open)
		}
	}
	if v := screen(m); !strings.Contains(v, "y := 2") {
		t.Errorf("not shown meanwhile:\n%s", v)
	}
	if write("```\n\nThere, that's it"); asked != 1 {
		t.Errorf("asked %d times, once whole", asked)
	}
	if v := screen(m); !strings.Contains(v, "WHY") {
		t.Errorf("not colored:\n%s", v)
	}
}

// One neovim at a time, the blocks wanted meanwhile asked together after it
func TestCodeOneAtATime(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	startCode()
	t.Cleanup(func() { codes.on = false; clear(mdCache) })
	codeColored("go", "a")
	if fetchCode() == nil {
		t.Fatal("not asked")
	}
	codeColored("go", "b")
	codeColored("go", "c")
	if fetchCode() != nil {
		t.Error("another at once")
	}
	if gotCode(codeMsg{keys: []codeKey{{"go", "a"}}}); fetchCode() == nil || len(codes.wanted) != 0 { // failed, even
		t.Error("the others not asked after it")
	}
}

// Past codesMax, those no longer drawn forgotten, to be asked again; those on
// screen never
func TestCodeForgotten(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	startCode()
	t.Cleanup(func() { codes.on = false; clear(mdCache) })
	var keys []codeKey
	var lines [][]string
	for i := range codesMax + 1 {
		keys, lines = append(keys, codeKey{"go", itoa(i)}), append(lines, []string{"C"})
	}
	gotCode(codeMsg{keys: keys, lines: lines})
	for range 3 {
		codeColored("go", "0")
		gotCode(codeMsg{})
	}
	if codeColored("go", "0") == nil || len(codes.lines) != 1 {
		t.Errorf("%d kept, the one on screen: %v", len(codes.lines), codes.lines[keys[0]])
	}
	if codeColored("go", "1") != nil || !codes.wanted[keys[1]] {
		t.Error("one forgotten not asked again")
	}
}
