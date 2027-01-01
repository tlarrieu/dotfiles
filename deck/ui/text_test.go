package ui

import (
	"deck/theme"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// cut and CutLeft stay within the width, an ellipsis for what's left out,
// each style closed so what follows isn't in it; a long line at once.
func TestCut(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	s := theme.Cyan.Render("someone-with-a-long-name") + theme.Dim.Render(" · 2h ago")
	for name, got := range map[string]string{"cut": Cut(s, 20), "cutLeft": CutLeft(s, 20)} {
		if Width(got) != 20 || !strings.Contains(got, "…") || !strings.HasSuffix(got, "\x1b[0m") {
			t.Errorf("%s: %q, width %d", name, got, Width(got))
		}
	}
	if got := ansi.Strip(CutLeft("app/models/money.rb", 10)); got != "…/money.rb" {
		t.Errorf("cutLeft: %q", got)
	}
	if Cut("short", 10) != "short" || Cut("x", 0) != "" {
		t.Error("cut: short, or no room")
	}
	start := time.Now()
	Cut(strings.Repeat("x", 80000), 70)
	CutLeft(strings.Repeat("x", 80000), 70)
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Errorf("80 KB cut in %s", took)
	}
}

func TestShade(t *testing.T) {
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.TrueColor)
	bg := r.NewStyle().Background(lipgloss.Color("#d3d3ce"))
	got := Shade("a\x1b[0mb", 4, bg)
	if set := "\x1b[48;2;211;211;206m"; got != set+"a\x1b[0m"+set+"b  \x1b[0m" {
		t.Errorf("shade: %q", got)
	}
	if got := Shade("ab", 4, lipgloss.NewStyle()); got != "ab" {
		t.Errorf("shade, no background: %q", got)
	}
}
