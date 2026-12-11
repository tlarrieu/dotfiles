package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The window titled by what deck shows: the list alone, the details (beside
// it, full), neovim reviewing; back to the list's, or the details', after
func TestWindowTitle(t *testing.T) {
	m, _, _, done := reviewing(t)
	check := func(what, want string) {
		t.Helper()
		if m.title != want {
			t.Errorf("%s: titled %q, want %q", what, m.title, want)
		}
	}
	check("the list", deckTitle)
	press(m, "tab")
	check("the details beside it", detailsTitle)
	press(m, "enter")
	check("the details full", detailsTitle)
	press(m, "esc", "tab")
	check("the details closed", deckTitle)

	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir = t.TempDir()
	press(m, "tab", "d", "d")
	check("reviewing", reviewTitle)
	drain(m, func() tea.Msg { return (*done)(nil) })
	check("reviewed", detailsTitle)
}
