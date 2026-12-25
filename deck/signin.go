package main

import (
	"context"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/mcp"
)

// L: signs in to Linear's portal again, via deck mcp-portal login (the
// browser, 5 minutes at most), then refreshes everything.

// signedInMsg: the browser's answer; err nil when signed in.
type signedInMsg struct{ err error }

func portalLogin() error { return mcp.Login(context.Background(), io.Discard) }

func (m *model) signIn() tea.Cmd {
	if m.signingIn { // one at a time: the callback's port is taken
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
	if m.refreshing {
		m.refreshAgain = true
		return nil
	}
	return m.refreshAll()
}

// signedOutWhy: the trackers' complaint, with L named instead of its
// command.
func signedOutWhy(why string) string {
	return strings.TrimSuffix(strings.TrimSuffix(why, ": run deck mcp-portal login"), ": run mcp-portal login")
}
