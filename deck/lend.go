package main

import (
	"os/exec"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Neovim in deck's own terminal, deck at work behind it all the while: its
// board reloading, its agents followed, what it had under way carrying on.
// Not tea.ExecProcess: Bubble Tea's loop waits there for what it runs

// lend: what m.exec is: c run in p's terminal, on out, from a command's
// goroutine; done's message once it's over, the terminal deck's again. One
// at a time
func lend(p *tea.Program, out *cursorOutput) func(*exec.Cmd, tea.ExecCallback) tea.Cmd {
	var one sync.Mutex
	return func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		return func() tea.Msg {
			one.Lock()
			defer one.Unlock()
			err := p.ReleaseTerminal() // (its frames kept from it: its renderer stopped)
			if err == nil {
				out.lent.Store(true) // (the rest it writes: a title, say)
				err = c.Run()
				out.lent.Store(false)
			}
			if back := p.RestoreTerminal(); err == nil {
				err = back
			}
			return done(err)
		}
	}
}

// besideNvim: a message, neovim up or just over: what's typed as it takes
// the terminal, or gives it back, not deck's (dropped: true)
func (m *model) besideNvim(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		return m.nvimUp
	}
	return false
}

// nvimGone: deck in sight again: its agent watched at once, the one asked
// for meanwhile (see showWanted), or the project, shown, its files counted (committed there,
// maybe)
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
