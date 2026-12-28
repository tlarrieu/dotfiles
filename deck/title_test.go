package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWindowTitle(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := demoModel(t)
	var done func(bool, error) tea.Msg
	m.job = func(_ *nvimJob, fn func(bool, error) tea.Msg) tea.Cmd {
		done = fn
		return nil
	}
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
	showTab(m, tabDiff)
	_, _ = m.Update(nil)
	check("its Code tab", detailsTitle)
	showTab(m, tabDiscussion)
	_, _ = m.Update(nil)
	check("its Discussion tab", detailsTitle)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{','}, Alt: true}) // alt+,
	drain(m, cmd)
	check("neovim up", nvimTitle)
	drain(m, func() tea.Msg { return done(false, nil) })
	check("neovim over", detailsTitle)
}
