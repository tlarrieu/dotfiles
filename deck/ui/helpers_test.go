package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func plainText(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }

func wantIn(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}

func fitsWidth(t *testing.T, lines []string, width int) {
	t.Helper()
	for i, l := range lines {
		if Width(l) > width {
			t.Errorf("line %d is %d wide, over %d: %q", i, Width(l), width, ansi.Strip(l))
		}
	}
}

func colorsOn(t *testing.T, p termenv.Profile) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(p)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}
