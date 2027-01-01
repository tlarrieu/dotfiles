package main

import (
	"cmp"
	"deck/ui"
	"os/exec"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Neovim in deck's own terminal, deck running behind it. Not
// tea.ExecProcess: Bubble Tea's loop waits there for what it runs.

// lender: run from a command's goroutine, one at a time.
func lender(p *tea.Program, out *ui.CursorOutput) func(run func() error) error {
	var one sync.Mutex
	return func(run func() error) error {
		one.Lock()
		defer one.Unlock()
		err := p.ReleaseTerminal() // its frames kept from it: its renderer stopped
		if err == nil {
			out.Lent.Store(true) // the rest it writes: a title, say
			err = run()
			out.Lent.Store(false)
		}
		if back := p.RestoreTerminal(); back != nil {
			go p.Quit() // no terminal to go back to: its window closed.
			err = cmp.Or(err, back)
		}
		return err
	}
}

func lend(give func(func() error) error) func(*exec.Cmd, tea.ExecCallback) tea.Cmd {
	return func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return done(give(c.Run)) }
	}
}

// besideNvim: keys and mouse go to neovim while it's up; true: not deck's,
// dropped.
func (m *model) besideNvim(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		return m.nvimUp
	}
	return false
}

func (m *model) nvimGone() tea.Cmd {
	m.liveAsked = ""
	show := m.showWanted()
	m.dirty.next = time.Time{}
	if p := m.project; p != nil {
		m.project = nil
		show = tea.Batch(show, m.openProject(*p))
	}
	return tea.Batch(show, m.countDirty())
}
