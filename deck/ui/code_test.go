package ui

import (
	"deck/theme"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// As is until neovim answers; in its fence's language, else the thread's
// file's
func TestCodeColored(t *testing.T) {
	back := theme.CodeBack
	colorsOn(t, termenv.TrueColor)
	theme.CodeBack = lipgloss.NewStyle() // no theme: the bar before fenced code
	StartCode()
	t.Cleanup(func() { Codes.On = false; theme.CodeBack = back; clear(MdCache) })
	clear(MdCache)
	body := "Look:\n\n```ruby\ndef x\nend\n```\n\n```\nputs 1\n```\n\n```suggestion\ny = 2\n```"
	lines := MarkdownIn(body, CodeAt{File: "app/a.rb"}, 40, theme.Plain())
	if v := plainText(lines); !strings.Contains(v, "│ def x") || !strings.Contains(v, "+ y = 2") {
		t.Fatalf("not as is meanwhile:\n%s", v)
	}
	want := []CodeKey{{"ruby", "def x\nend"}, {"app/a.rb", "puts 1"}, {"app/a.rb", "y = 2"}}
	for _, k := range want {
		if !Codes.Wanted[k] {
			t.Errorf("not asked: %+v (asked %v)", k, Codes.Wanted)
		}
	}
	if FetchCode() == nil || len(Codes.Wanted) != 0 || FetchCode() != nil {
		t.Fatal("not fetched once")
	}
	GotCode(CodeMsg{Keys: want, Lines: [][]string{{"DEF", "END"}, {"PUTS"}, {"Y"}}})
	v := plainText(MarkdownIn(body, CodeAt{File: "app/a.rb"}, 40, theme.Plain()))
	wantIn(t, v, "│ DEF", "│ END", "│ PUTS", "+ Y")
	// Asked again in another palette, not before
	MarkdownIn("```go\nx := 1\n```", CodeAt{}, 40, theme.Plain())
	if FetchCode(); len(Codes.Wanted) != 0 {
		t.Error("wanted still")
	}
	MarkdownIn("```go\nx := 1\n```", CodeAt{}, 40, theme.Plain())
	if len(Codes.Wanted) != 0 {
		t.Error("asked again")
	}
	ForgetCode()
	MarkdownIn("```go\nx := 1\n```", CodeAt{}, 41, theme.Plain())
	if !Codes.Wanted[CodeKey{"go", "x := 1"}] {
		t.Error("not asked again in a new palette")
	}
	// No colors (NO_COLOR, not a terminal): as is, neovim's escapes not in it
	lipgloss.SetColorProfile(termenv.Ascii)
	clear(Codes.Wanted)
	if got := CodeColored("ruby", "def x\nend"); got != nil || len(Codes.Wanted) != 0 {
		t.Errorf("colored without colors: %q", got)
	}
}

func TestColorCode(t *testing.T) {
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("no neovim")
	}
	keys := []CodeKey{{"ruby", "def x\n  :y # z\nend"}, {"a.go", "x := 1"}, {"nosuchlanguage", "as is"}}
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
		if !slices.Equal(plain, strings.Split(k.Text, "\n")) {
			t.Errorf("%s: text changed: %q", k.Lang, plain)
		}
	}
	if !strings.Contains(got[0][0], "\x1b[38;2;") || !strings.Contains(got[1][0], "\x1b[38;2;") || got[2][0] != "as is" {
		t.Errorf("colors: %q", got)
	}
}

// A margin in it rather than a bar; a suggestion's marks kept
func TestCodeBack(t *testing.T) {
	old, oldInline := theme.CodeBack, theme.CodeInline
	theme.CodeBack = lipgloss.NewStyle().Background(lipgloss.Color("#123456"))
	theme.CodeInline = lipgloss.NewStyle().Background(lipgloss.Color("#654321"))
	colorsOn(t, termenv.TrueColor)
	t.Cleanup(func() { theme.CodeBack, theme.CodeInline = old, oldInline; clear(MdCache) })
	clear(MdCache)
	const on, inline = "48;2;18;52;86", "48;2;101;67;32"
	lines := Markdown("Say `x` here\n\n```\ndef y\n```\n\n```suggestion\nz\n```", 20, theme.Plain())
	if sug := ansi.Strip(lines[len(lines)-1]); sug != " + z"+strings.Repeat(" ", 16) {
		t.Errorf("suggestion: %q", sug)
	}
	lines = lines[:len(lines)-3]
	if strings.Count(lines[0], inline) != 1 || strings.Contains(lines[0], on) {
		t.Errorf("inline: %q", lines[0])
	}
	fenced := lines[len(lines)-1]
	if !strings.Contains(fenced, on) || Width(fenced) != 20 || ansi.Strip(fenced) != " def y"+strings.Repeat(" ", 14) {
		t.Errorf("fenced: %q (%d wide)", fenced, Width(fenced))
	}
}

// Neovim failing on a block (its batch's colors lost): the diffs'
// backgrounds kept still, told apart
func TestGotCodeBacksOnFailure(t *testing.T) {
	on, added, removed, lines, used := Codes.On, Codes.Added, Codes.Removed, Codes.lines, Codes.used
	defer func() {
		Codes.On, Codes.Added, Codes.Removed, Codes.lines, Codes.used = on, added, removed, lines, used
	}()
	Codes.On, Codes.lines, Codes.used = true, map[CodeKey][]string{}, map[CodeKey]int{}
	Codes.Added, Codes.Removed = lipgloss.NewStyle(), lipgloss.NewStyle()
	GotCode(CodeMsg{Keys: []CodeKey{{"x.rb", "a"}}, Lines: nil, added: "#c8d1c5", removed: "#e2bccb"})
	if Codes.Added.GetBackground() != lipgloss.Color("#c8d1c5") || Codes.Removed.GetBackground() != lipgloss.Color("#e2bccb") {
		t.Errorf("backgrounds lost with the blocks: %v %v", Codes.Added.GetBackground(), Codes.Removed.GetBackground())
	}
	if len(Codes.lines) != 0 {
		t.Error("a failed block kept")
	}
}

// One neovim at a time, the blocks wanted meanwhile asked together after it
func TestCodeOneAtATime(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	StartCode()
	t.Cleanup(func() { Codes.On = false; clear(MdCache) })
	CodeColored("go", "a")
	if FetchCode() == nil {
		t.Fatal("not asked")
	}
	CodeColored("go", "b")
	CodeColored("go", "c")
	if FetchCode() != nil {
		t.Error("another at once")
	}
	if GotCode(CodeMsg{Keys: []CodeKey{{"go", "a"}}}); FetchCode() == nil || len(Codes.Wanted) != 0 { // failed, even
		t.Error("the others not asked after it")
	}
}

// Past codesMax, those no longer drawn forgotten, to be asked again; those on
// screen never
func TestCodeForgotten(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	StartCode()
	t.Cleanup(func() { Codes.On = false; clear(MdCache) })
	var keys []CodeKey
	var lines [][]string
	for i := range codesMax + 1 {
		keys, lines = append(keys, CodeKey{"go", strconv.Itoa(i)}), append(lines, []string{"C"})
	}
	GotCode(CodeMsg{Keys: keys, Lines: lines})
	for range 3 {
		CodeColored("go", "0")
		GotCode(CodeMsg{})
	}
	if CodeColored("go", "0") == nil || len(Codes.lines) != 1 {
		t.Errorf("%d kept, the one on screen: %v", len(Codes.lines), Codes.lines[keys[0]])
	}
	if CodeColored("go", "1") != nil || !Codes.Wanted[keys[1]] {
		t.Error("one forgotten not asked again")
	}
}
