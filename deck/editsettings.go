package main

import (
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"

	"deck/settings"
)

// ctrl+,: deck's settings in neovim. kitty sends alt+, for it in deck, as
// Bubble Tea can't tell ctrl+, from a comma. Applied as they're written.

// settingsEdited: neovim quit. err: its status, if not 0.
type settingsEdited struct{ err error }

func (m *model) editSettings() tea.Cmd {
	if err := settings.Ensure(); err != nil {
		m.failed("No settings to edit: %v", err)
		return nil
	}
	return m.editFile(settings.File(), "", func(err error) tea.Msg { return settingsEdited{err} })
}

// editFile: beside: another, compared with it ("": none)
func (m *model) editFile(file, beside string, done func(error) tea.Msg) tea.Cmd {
	c := exec.Command("nvim", file)
	if beside != "" {
		c = exec.Command("nvim", "-d", file, beside)
	}
	// The real terminal, not Bubble Tea's piped output: neovim would draw at
	// 80x24.
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	m.nvimUp, m.title = true, nvimTitle
	return tea.Sequence(tea.SetWindowTitle(nvimTitle), m.exec(c, done))
}

func (m *model) gotSettingsEdited(msg settingsEdited) tea.Cmd {
	m.nvimUp = false
	if msg.err != nil {
		m.failed("nvim: %v", msg.err)
	}
	return tea.EnableMouseCellMotion
}
