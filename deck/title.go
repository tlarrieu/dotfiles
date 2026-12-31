package main

import tea "github.com/charmbracelet/bubbletea"

// the details, or neovim given the terminal
const (
	detailsTitle = "deck · details"
	nvimTitle    = "deck · nvim" // then neovim's own
)

func (m *model) windowTitle() string {
	if m.nvimUp {
		return nvimTitle
	}
	return detailsTitle
}

// retitles the window when what it shows changed, first time too
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.saveUnsent()
	if m.besideNvim(msg) {
		m.drawn, m.reuse = false, false
		return m, nil
	}
	up := m.nvimUp
	m.reuse = m.drawn && m.quiet(msg)
	m.drawn = m.reuse
	_, m.relight = msg.(glowMsg)
	model, cmd := m.update(msg)
	if up && !m.nvimUp {
		cmd = tea.Batch(cmd, m.nvimGone())
	}
	m.watchCode() // the code shown, as it is now
	if live := m.followLive(); live != nil {
		cmd = tea.Batch(cmd, live)
		m.drawn, m.reuse = false, false
	}
	if t := m.windowTitle(); t != m.title {
		m.title = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return model, cmd
}
