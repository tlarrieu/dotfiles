package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"deck/ui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// snapshotOf: a frame to print: size: WIDTHxHEIGHT; detail: the tab shown, "":
// the list alone; cursor: the row's
type snapshotOf struct {
	size, detail string
	cursor       int
	color        bool
}

// snapshot: the exit status
func (m *model) snapshot(o snapshotOf) int {
	if _, err := fmt.Sscanf(o.size, "%dx%d", &m.width, &m.height); err != nil {
		fmt.Fprintln(os.Stderr, "deck: --snapshot takes WIDTHxHEIGHT")
		return 2
	}
	if o.color {
		lipgloss.SetColorProfile(termenv.TrueColor)
	}
	m.cursor = max(min(o.cursor, len(m.visible)-1), 0)
	if o.detail != "" {
		if m.tab = tabNamed(o.detail); m.tab < 0 {
			fmt.Fprintln(os.Stderr, "deck: --detail takes agent, news, overview, activity, code, unseen or jobs")
			return 2
		}
		if r := m.selected(); r != nil {
			m.tabRow = r.Key
		}
	}
	ui.StartCode()
	if read := m.pollTranscript(); read != nil {
		m.Update(read())
	}
	m.runNow(m.fetchDetails())
	m.View()
	if fetch := ui.FetchCode(); fetch != nil {
		m.Update(fetch())
	}
	fmt.Println(m.View())
	return 0
}

// runNow: cmd, and what fetched details ask for next
func (m *model) runNow(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m.runNow(c)
		}
		return
	}
	if _, then := m.Update(msg); then != nil {
		if _, isDetail := msg.(detailMsg); isDetail {
			m.runNow(then)
		}
	}
}

// tabAliases: names a tab goes by too, its former ones
var tabAliases = map[string]int{"discussion": tabActivity, "threads": tabActivity, "diff": tabDiff, "new": tabNew,
	"pr": tabMain, "checks": tabMain, "description": tabMain}

// tabNamed: -1: none
func tabNamed(name string) int {
	if i := slices.IndexFunc(tabNames[:], func(n string) bool { return strings.EqualFold(n, name) }); i >= 0 {
		return i
	}
	if i, ok := tabAliases[strings.ToLower(name)]; ok {
		return i
	}
	return -1
}
