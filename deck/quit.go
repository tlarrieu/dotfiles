package main

import (
	"deck/ui"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// quit: q: what it would lose, told first, quit on the next one
func (m *model) quit() tea.Cmd {
	m.saveUnsent()
	lost := m.unsaved()
	if len(lost) == 0 || time.Now().Before(m.quitBy) {
		return tea.Quit
	}
	m.warn("Quitting may lose: %s · q again: quit", strings.Join(lost, ", "))
	m.quitBy = m.noteUntil
	return nil
}

// unsaved: what's in memory alone, and what's being sent
func (m *model) unsaved() []string {
	var lost []string
	if len(m.nvims) > 0 {
		var dirs []string
		for _, j := range m.nvims {
			name, _ := j.where()
			dirs = append(dirs, name)
		}
		lost = append(lost, "neovim suspended in "+strings.Join(dirs, ", "))
	}
	drafts, notes, sending := m.unsentLost(), 0, 0
	for _, l := range m.workNotes {
		notes += count(l, func(n *workNote) bool { return !n.sent })
	}
	for _, n := range m.syncing {
		sending += n
	}
	for _, c := range []struct {
		n    int
		what string
	}{{drafts, "unsent draft"}, {notes, "unsent note"}, {sending, "change"}} {
		if c.n > 0 {
			lost = append(lost, ui.Plural(c.n, c.what))
		}
	}
	if sending > 0 {
		lost[len(lost)-1] += " under way"
	}
	return lost
}
