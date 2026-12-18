package main

import tea "github.com/charmbracelet/bubbletea"

// deck's window's title tells what it shows: the details (always, beside
// the list, or full), neovim reviewing (see review.go)
const (
	detailsTitle = "deck · details"
	reviewTitle  = "deck · review" // (then neovim's own)
)

// windowTitle: the title for what deck shows now
func (m *model) windowTitle() string {
	if m.reviewing {
		return reviewTitle
	}
	return detailsTitle
}

// Update: as update, then the window titled anew when what it shows
// changed (once at first)
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := m.update(msg)
	m.watchPending() // (the pending work shown, as it is now)
	if t := m.windowTitle(); t != m.title {
		m.title = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return model, cmd
}
