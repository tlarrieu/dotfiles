package main

import (
	"deck/editor"
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"

	"deck/settings"
)

// ctrl+,: deck's settings in neovim. kitty sends alt+, for it in deck, as
// Bubble Tea can't tell ctrl+, from a comma. Applied as they're written.

func (m *model) editSettings() tea.Cmd {
	if err := settings.Ensure(); err != nil {
		m.failed("No settings to edit: %v", err)
		return nil
	}
	file := settings.File()
	for _, j := range m.nvims {
		if j.settings {
			j.open = []string{"drop " + editor.Escape(file)}
			return m.runJob(j)
		}
	}
	j := newJob(editor.Run{Line: []string{"nvim", file}})
	j.settings = true
	return m.runJob(j)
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
