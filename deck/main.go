// deck: my agents, local work and pull requests (mine, and those waiting
// on my review), the Sentry issues I follow and my Linear tickets, live.
// Its rows come from the trackers (merge-queue, review-queue, local-work,
// sentry-issues, linear-issues) and
// agent-list, and reload as their caches change (see board and watch)
//
// Usage: deck [--filter <words>] [--agents | --projects] [--demo]
//
//	deck --snapshot 160x40 [--detail agent|checks|threads|files|issue|ticket] [--cursor n] [--color]
//	(prints one frame and exits: no terminal needed)
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"deck/board"
)

func main() {
	snapshot := flag.String("snapshot", "", "print one frame at WIDTHxHEIGHT and exit")
	detail := flag.String("detail", "", "with --snapshot: the detail pane open on this tab")
	cursor := flag.Int("cursor", 0, "with --snapshot: the selected row")
	color := flag.Bool("color", false, "with --snapshot: keep the colors")
	filter := flag.String("filter", "", "prefilled filter (also matches :todo, :review, :agent…)")
	demo := flag.Bool("demo", false, "fake rows, nothing read from this machine")
	agents := flag.Bool("agents", false, "open on the agents' view (a)")
	projects := flag.Bool("projects", false, "open on the projects' view (p)")
	flag.Parse()

	var m *model
	if *demo {
		rows, details := demoRows(time.Now())
		spaces, tickets := demoSpaces(time.Now())
		m = newModel(append(rows, tickets...), board.Status{Spaces: spaces}, *filter)
		m.spacesAsked = time.Now() // (no tracker to ask)
		m.details, m.logs, m.where, m.issues = details, demoLogs(), nil, demoIssues(time.Now())
		m.tickets = demoTickets(time.Now())
		demoUnspawned(m)
	} else {
		rows, st := board.Load()
		m = newModel(rows, st, *filter)
		m.unspawned = m.readUnspawned()
		m.labelsDir = labelsDir()
	}

	switch {
	case *agents:
		m.mode = agentsMode
		m.refilter()
	case *projects:
		m.mode = projectsMode
		m.refilter()
	}

	if *snapshot != "" {
		if _, err := fmt.Sscanf(*snapshot, "%dx%d", &m.width, &m.height); err != nil {
			fmt.Fprintln(os.Stderr, "deck: --snapshot takes WIDTHxHEIGHT")
			os.Exit(2)
		}
		if *color {
			lipgloss.SetColorProfile(termenv.TrueColor)
		}
		m.cursor = max(min(*cursor, len(m.visible)-1), 0)
		if *detail != "" {
			m.detailOpen = true
			for i, n := range tabNames {
				if strings.EqualFold(n, *detail) {
					m.tab = i
				}
			}
		}
		if read := m.pollTranscript(); read != nil { // the Agent tab's, at once
			m.Update(read())
		}
		if fetch := m.fetchDetails(); fetch != nil { // the other tabs', at once
			if _, logs := m.Update(fetch()); logs != nil { // the failing checks' logs too
				m.Update(logs())
			}
		}
		fmt.Println(m.View())
		return
	}

	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(&cursorOutput{File: os.Stdout}))
	go watchPalette(p)
	if !*demo {
		// local-work's cache lags: refreshed behind us, for the next look
		_, _ = spawn(nil, "local-work")
		go watchBoard(p)
	}
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
