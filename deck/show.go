package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// An agent shown from outside deck: its notification clicked, agent-jump,
// deck agentd spawn (see agents.Show): deck brought up, or started, on
// its row, its Agent tab open, what it asks there

type showMsg string // (its session)

// showWait: how long a row not listed yet is waited for (an agent just
// spawned)
const showWait = 20 * time.Second

// showWanted: the agent asked for, shown, its row there (else as it comes:
// see boardMsg). A dialog open: nothing done, as goNext
func (m *model) showWanted() tea.Cmd {
	if m.wanted == "" {
		return nil
	}
	if m.nvimUp { // (once it's over: see nvimGone)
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
	if m.confirm != nil || m.ask != nil || m.answer != nil || m.picker != nil || m.filtering {
		m.say("%s: its agent is on its row (a dialog's open)", r.Label())
		return nil
	}
	m.help, m.pool = false, nil
	if m.mode != stagesMode {
		m.mode = stagesMode
		m.refilter()
	}
	if !m.shows(r) && m.filter.Value() != "" {
		m.filter.SetValue("")
		m.refilter()
	}
	for i, v := range m.visible {
		if v.Session == r.Session {
			m.move(i)
			break
		}
	}
	if !m.detailShown() {
		m.detailFull = true
	}
	m.setTab(tabAgent)
	m.center()
	return tea.Batch(m.pollTranscript(), m.fetchDetails())
}
