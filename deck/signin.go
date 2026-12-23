package main

import (
	"context"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/mcp"
)

// L: Linear's portal signed in to again, from deck (as deck mcp-portal
// login: the browser opened, its answer awaited, 5 minutes at most), then
// everything refreshed, Linear's trackers following again

// signedInMsg: the browser's answer, err nil when signed in
type signedInMsg struct{ err error }

func portalLogin() error { return mcp.Login(context.Background(), io.Discard) }

func (m *model) signIn() tea.Cmd {
	if m.signingIn { // (its callback's port taken: one at a time)
		m.say("Signing in to Linear: in the browser")
		return nil
	}
	m.signingIn = true
	m.say("Signing in to Linear: in the browser…")
	login := m.login
	return func() tea.Msg { return signedInMsg{login()} }
}

func (m *model) signedIn(err error) tea.Cmd {
	m.signingIn = false
	if err != nil {
		m.failed("Linear: %s", strings.TrimPrefix(err.Error(), "mcp-portal: "))
		return nil
	}
	m.told("Signed in to Linear")
	if m.refreshing { // (its trackers' failure on their way: run again after)
		m.refreshAgain = true
		return nil
	}
	return m.refreshAll()
}

// signedOutWhy: Linear's trackers' complaint, the command it names dropped
// (L instead, see viewBottom)
func signedOutWhy(why string) string {
	return strings.TrimSuffix(strings.TrimSuffix(why, ": run deck mcp-portal login"), ": run mcp-portal login")
}
