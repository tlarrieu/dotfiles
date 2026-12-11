package main

import tea "github.com/charmbracelet/bubbletea"

// deck's window's title tells awesome what it shows, so it sizes the
// window to fit (see config/awesome/signals.lua): the list alone, small;
// the details too (beside it, or full), the usual floating height; neovim
// reviewing (see review.go), large
const (
	deckTitle    = "deck"
	detailsTitle = "deck · details"
	reviewTitle  = "deck · review" // (then neovim's own)
)

// windowTitle: the title for what deck shows now
func (m *model) windowTitle() string {
	if m.reviewing {
		return reviewTitle
	}
	if m.detailOpen {
		return detailsTitle
	}
	return deckTitle
}

// Update: as update, then the window titled anew when what it shows
// changed (once at first)
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := m.update(msg)
	if t := m.windowTitle(); t != m.title {
		m.title = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return model, cmd
}
