package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Fenced code: as is at first, asked for (its fence's language, else the
// file the thread is on's), colored once neovim answers; a suggestion's
// too, behind its marks
func TestCodeColored(t *testing.T) {
	was, back := lipgloss.ColorProfile(), codeBack
	lipgloss.SetColorProfile(termenv.TrueColor)
	codeBack = lipgloss.NewStyle() // (no theme: the bar before fenced code)
	startCode()
	t.Cleanup(func() { codes.on = false; codeBack = back; lipgloss.SetColorProfile(was); clear(mdCache) })
	clear(mdCache)
	body := "Look:\n\n```ruby\ndef x\nend\n```\n\n```\nputs 1\n```\n\n```suggestion\ny = 2\n```"
	lines := markdownIn(body, codeAt{file: "app/a.rb"}, 40, plain())
	if v := ansi.Strip(strings.Join(lines, "\n")); !strings.Contains(v, "│ def x") || !strings.Contains(v, "+ y = 2") {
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
	v := ansi.Strip(strings.Join(markdownIn(body, codeAt{file: "app/a.rb"}, 40, plain()), "\n"))
	for _, l := range []string{"│ DEF", "│ END", "│ PUTS", "+ Y"} {
		if !strings.Contains(v, l) {
			t.Errorf("no %q:\n%s", l, v)
		}
	}
	// Asked again in another palette, not before
	markdownIn("```go\nx := 1\n```", codeAt{}, 40, plain())
	if fetchCode(); len(codes.wanted) != 0 { // (asked, not run)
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

// neovim's colors, its own: each line colored, its text kept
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

// Code on a background of its own (the theme's): inline, its text alone (a darker one);
// fenced, across the block (no bar before it: a margin in it), as is or
// colored; a suggestion's marks kept
func TestCodeBack(t *testing.T) {
	old, oldInline, was := codeBack, codeInline, lipgloss.ColorProfile()
	codeBack = lipgloss.NewStyle().Background(lipgloss.Color("#123456"))
	codeInline = lipgloss.NewStyle().Background(lipgloss.Color("#654321"))
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { codeBack, codeInline = old, oldInline; lipgloss.SetColorProfile(was); clear(mdCache) })
	clear(mdCache)
	const on, inline = "48;2;18;52;86", "48;2;101;67;32"
	lines := markdown("Say `x` here\n\n```\ndef y\n```\n\n```suggestion\nz\n```", 20, plain())
	if sug := ansi.Strip(lines[len(lines)-1]); sug != " + z"+strings.Repeat(" ", 16) {
		t.Errorf("suggestion: %q", sug)
	}
	lines = lines[:len(lines)-3] // (a blank line, its heading, its line)
	if strings.Count(lines[0], inline) != 1 || strings.Contains(lines[0], on) {
		t.Errorf("inline: %q", lines[0])
	}
	fenced := lines[len(lines)-1]
	if !strings.Contains(fenced, on) || w(fenced) != 20 || ansi.Strip(fenced) != " def y"+strings.Repeat(" ", 14) {
		t.Errorf("fenced: %q (%d wide)", fenced, w(fenced))
	}
}

// Neovim failing on a block (its batch's colors lost): the diffs'
// backgrounds kept still, told apart (see fetchCode)
func TestGotCodeBacksOnFailure(t *testing.T) {
	on, added, removed, lines := codes.on, codes.added, codes.removed, codes.lines
	defer func() { codes.on, codes.added, codes.removed, codes.lines = on, added, removed, lines }()
	codes.on, codes.lines = true, map[codeKey][]string{}
	codes.added, codes.removed = lipgloss.NewStyle(), lipgloss.NewStyle()
	gotCode(codeMsg{keys: []codeKey{{"x.rb", "a"}}, lines: nil, added: "#c8d1c5", removed: "#e2bccb"})
	if codes.added.GetBackground() != lipgloss.Color("#c8d1c5") || codes.removed.GetBackground() != lipgloss.Color("#e2bccb") {
		t.Errorf("backgrounds lost with the blocks: %v %v", codes.added.GetBackground(), codes.removed.GetBackground())
	}
	if len(codes.lines) != 0 {
		t.Error("a failed block kept")
	}
}
