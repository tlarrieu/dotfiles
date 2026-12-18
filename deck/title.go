package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// deck's window's title tells awesome what it shows, so it sizes the
// window to fit (see config/awesome/signals.lua): the details (always,
// beside the list, or full), the usual floating height; a diff's tab
// (Code, Pending: see difftab.go, split.go), large, as neovim reviewing
// (see review.go)
const (
	detailsTitle = "deck · details"
	codeTitle    = "deck · code"
	reviewTitle  = "deck · review" // (then neovim's own)
)

// windowTitle: the title for what deck shows now
func (m *model) windowTitle() string {
	if m.reviewing {
		return reviewTitle
	}
	if t := m.shownTab(); m.detailShown() && (t == tabDiff || t == tabPending) {
		return codeTitle
	}
	return detailsTitle
}

// titleSizes: how large awesome makes the window, by its title (see
// signals.lua's deck_sizes; none: large)
var titleSizes = map[string]string{"deck": "small", detailsTitle: "regular", codeTitle: "large"}

func titleSize(t string) string {
	if s, ok := titleSizes[t]; ok {
		return s
	}
	return "large"
}

// resizeHold: how long the frame drawn last is held, a title resizing
// the window, its new size not told yet (it didn't change: drawn anew
// past it)
const resizeHold = 300 * time.Millisecond

// resizeHeldMsg: resizeHold past: drawn anew, whatever the size
type resizeHeldMsg struct{}

// heldFrame: whether View holds the frame drawn last: the window titled
// to another size, awesome resizing it (else drawn at its old size, then
// at its new one: drawn twice, the text jumping). Not in tests (holdResize)
func (m *model) heldFrame() bool {
	return m.frame != "" && time.Now().Before(m.holdUntil)
}

// Update: as update, then the window titled anew when what it shows
// changed (once at first); resized by it, the frame held till it is
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		m.holdUntil = time.Time{} // (its new size: drawn at it)
	}
	model, cmd := m.update(msg)
	m.watchPending() // (the pending work shown, as it is now)
	if t := m.windowTitle(); t != m.title {
		if m.holdResize && m.title != "" && titleSize(t) != titleSize(m.title) {
			m.holdUntil = time.Now().Add(resizeHold)
			cmd = tea.Batch(cmd, tea.Tick(resizeHold, func(time.Time) tea.Msg { return resizeHeldMsg{} }))
		}
		m.title = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return model, cmd
}
