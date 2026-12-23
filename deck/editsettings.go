package main

import (
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"

	"deck/settings"
)

// ctrl+, (kitty sends alt+, for it in deck: Bubble Tea can't tell it from
// a comma, see config/kitty/keymaps.conf): deck's settings in neovim, the
// file created first when missing (every setting unset, see
// settings.Ensure); deck back once it quits, the settings applied as
// they're written (see watchSettings)

// settingsEdited: neovim quit, the settings edited (err: its status, if
// not 0)
type settingsEdited struct{ err error }

func (m *model) editSettings() tea.Cmd {
	if err := settings.Ensure(); err != nil {
		m.failed("No settings to edit: %v", err)
		return nil
	}
	c := exec.Command("nvim", settings.File())
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr // (the terminal itself, not Bubble Tea's piped output: neovim would draw at 80x24)
	m.nvimUp, m.title = true, nvimTitle
	return tea.Sequence(tea.SetWindowTitle(nvimTitle), m.exec(c, func(err error) tea.Msg { return settingsEdited{err} }))
}

func (m *model) gotSettingsEdited(msg settingsEdited) tea.Cmd {
	m.nvimUp = false
	if msg.err != nil {
		m.failed("nvim: %v", msg.err)
	}
	return tea.EnableMouseCellMotion
}
