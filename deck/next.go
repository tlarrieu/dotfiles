package main

import (
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"deck/agents"
	"deck/board"
	"deck/files"
	"deck/source"
)

// super+u: deck brought up on what needs me most (SIGUSR1, or --next as it
// starts); with deck focused already, on what comes after the row I'm on, in
// the ranking (SIGUSR2). deck tells its pid, for awesome to signal it

// nextMsg: top: the most urgent row needing me to select, else the one after
// the selected one
type nextMsg struct{ top bool }

// pidFile: where deck tells its pid, for awesome to signal it (super+u)
func pidFile() string { return filepath.Join(filepath.Dir(source.AgentsDir()), "deck.pid") }

// writePid: deck's pid, told; the returned func takes it back (unless
// another deck's since)
func writePid() func() {
	file, pid := pidFile(), strconv.Itoa(os.Getpid())
	if files.Write(file, []byte(pid+"\n"), 0o600) != nil {
		return func() {}
	}
	return func() {
		if data, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(data)) == pid {
			_ = os.Remove(file)
		}
	}
}

func watchNext(p *tea.Program) {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGUSR1, syscall.SIGUSR2)
	for s := range sigs {
		if s == syscall.SIGUSR1 { // an agent, a project asked for
			if asked := agents.TakeShown(); asked != "" {
				p.Send(askedMsg(asked))
				continue
			}
		}
		p.Send(nextMsg{top: s == syscall.SIGUSR1})
	}
}

// goNext: u: the cursor on the next row needing me, its details beside the
// list, the filter cleared if it hides it, closed tickets shown if it's one.
// A dialog open (a prompt, a question, the filter typed in, neovim given the
// terminal): nothing done, so nothing typed gets lost
func (m *model) goNext(top bool) tea.Cmd {
	if m.dialogUp() || m.nvimUp {
		return nil
	}
	m.help = false
	if m.mode != nextMode {
		m.detailFull = false
		m.mode = nextMode
		m.refilter()
	}
	ranking := m.ranking()
	if len(ranking) == 0 {
		return nil
	}
	at := 0
	if cur := m.selected(); !top && cur != nil {
		for i, r := range ranking {
			if r.Key == cur.Key {
				at = (i + 1) % len(ranking)
			}
		}
	}
	r := ranking[at]
	m.unfilterFor(r)
	if !m.shows(r) && closedTicket(r) && !m.showDone {
		m.showDone = true
		m.refilter()
	}
	if at := m.visibleAt(r.Key); at >= 0 {
		m.move(at)
	}
	m.center()
	return tea.Batch(m.pollTranscript(), m.fetchDetails())
}

func (m *model) unfilterFor(r *board.Row) {
	if !m.shows(r) && m.filter.Value() != "" {
		m.filter.SetValue("")
		m.refilter()
	}
}

func (m *model) shows(r *board.Row) bool { return m.visibleAt(r.Key) >= 0 }

// visibleAt: -1: not listed
func (m *model) visibleAt(key string) int {
	return slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == key })
}
