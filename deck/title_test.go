package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The window titled by what deck shows: the details (always: beside the
// list, full), neovim reviewing; back to the details', after
func TestWindowTitle(t *testing.T) {
	m, _, _, done := reviewing(t)
	check := func(what, want string) {
		t.Helper()
		if m.title != want {
			t.Errorf("%s: titled %q, want %q", what, m.title, want)
		}
	}
	press(m, "j")
	check("the details beside it", detailsTitle)
	press(m, "tab")
	check("the details full", detailsTitle)
	press(m, "tab")

	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir = t.TempDir()
	press(m, "d", "d")
	check("reviewing", reviewTitle)
	drain(m, func() tea.Msg { return (*done)(nil) })
	check("reviewed", detailsTitle)
}
