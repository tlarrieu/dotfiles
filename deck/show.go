package main

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// An agent shown from outside deck: its row, its Agent tab open, what it
// asks there.

type showMsg string // its session

// showWait: a row not listed yet waits this long (an agent just spawned).
const showWait = 20 * time.Second

func (m *model) wantAgent(session string) tea.Cmd {
	m.wanted, m.wantedAt = session, time.Now()
	return m.showWanted()
}

func (m *model) showWanted() tea.Cmd {
	if m.wanted == "" {
		return nil
	}
	if m.nvimUp { // neovim's time doesn't count against the wait.
		m.wantedAt = time.Now()
		return nil
	}
	if time.Since(m.wantedAt) > showWait {
		m.wanted = ""
		m.warn("No row for this agent")
		return nil
	}
	var r *board.Row
	for _, x := range m.rows {
		if x.Session == m.wanted {
			r = x
			break
		}
	}
	if r == nil {
		return nil
	}
	m.wanted = ""
	if m.dialogUp() {
		m.say("%s: its agent is on its row (a dialog's open)", r.Label())
		return nil
	}
	m.help, m.pool = false, nil
	if m.mode != stagesMode {
		m.mode = stagesMode
		m.refilter()
	}
	m.unfilterFor(r)
	if at := slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Session == r.Session }); at >= 0 {
		m.move(at)
	}
	if !m.detailShown() {
		m.detailFull = true
	}
	m.setTab(tabAgent)
	m.center()
	return tea.Batch(m.pollTranscript(), m.fetchDetails())
}
