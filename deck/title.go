package main

import tea "github.com/charmbracelet/bubbletea"

// deck's window's title tells what it shows: the details (always, beside
// the list, or full), neovim given the terminal (see nvimUp)
const (
	detailsTitle = "deck · details"
	nvimTitle    = "deck · nvim" // (then neovim's own)
)

// windowTitle: the title for what deck shows now
func (m *model) windowTitle() string {
	if m.nvimUp {
		return nvimTitle
	}
	return detailsTitle
}

// Update: as update, then the window titled anew when what it shows
// changed (once at first)
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.besideNvim(msg) {
		return m, nil
	}
	up := m.nvimUp
	model, cmd := m.update(msg)
	if up && !m.nvimUp {
		cmd = tea.Batch(cmd, m.nvimGone())
	}
	m.watchPending() // (the pending work shown, as it is now)
	if live := m.followLive(); live != nil {
		cmd = tea.Batch(cmd, live)
	}
	if t := m.windowTitle(); t != m.title {
		m.title = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return model, cmd
}
