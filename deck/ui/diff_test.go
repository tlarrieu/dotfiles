package ui

import (
	"deck/theme"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// A diff on neovim's backgrounds (code's for unchanged lines), each line
// as wide, a margin in it; the marks before
func TestDiffBlock(t *testing.T) {
	back, added, removed := theme.CodeBack, Codes.Added, Codes.Removed
	colorsOn(t, termenv.TrueColor)
	theme.CodeBack = lipgloss.NewStyle().Background(lipgloss.Color("#010101"))
	Codes.Added = lipgloss.NewStyle().Background(lipgloss.Color("#020202"))
	Codes.Removed = lipgloss.NewStyle().Background(lipgloss.Color("#030303"))
	t.Cleanup(func() { theme.CodeBack, Codes.Added, Codes.Removed = back, added, removed })
	lines := DiffBlock([]DiffLine{{' ', 9, "  def x", false, 0, false}, {'-', 0, "    1", false, 0, false}, {'+', 10, "    2", true, 0, false}}, "", 20, theme.Plain())
	want := []struct{ text, back string }{
		{"    9   def x", "48;2;1;1;1"}, {"      -   1", "48;2;3;3;3"}, {"▌  10 +   2", "48;2;2;2;2"}}
	for i, l := range lines {
		if s := ansi.Strip(l); strings.TrimRight(s, " ") != want[i].text || Width(l) != 20 || !strings.Contains(l, want[i].back) {
			t.Errorf("line %d: %q (%d wide): %q", i, s, Width(l), l)
		}
	}
}
