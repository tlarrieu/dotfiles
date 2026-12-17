// deck: my agents, local work and pull requests (mine, and those waiting
// on my review), the Sentry issues I follow and my Linear tickets, live.
// Its rows come from the trackers (merge-queue, review-queue, local-work,
// sentry-issues, linear-issues, linear-projects) and agent-list, and reload
// as their caches change (see board and watch)
//
// Usage: deck [--filter <words>] [--agents | --projects] [--next] [--demo]
//
//	deck --snapshot 160x40 [--detail agent|checks|discussion] [--cursor n] [--color]
//	(prints one frame and exits: no terminal needed; an issue's, a ticket's
//	row: its own pane, whatever the tab)
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"deck/agents"
	"deck/board"
	"deck/mcp"
	"deck/settings"
	"deck/track"
)

func main() {
	// The settings' file, missing: created, to fill in
	_ = settings.Ensure()
	if len(os.Args) > 1 && os.Args[1] == "call" { // (deck call <helper>…: see call)
		os.Exit(call(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-portal" { // (scripts/mcp-portal: see deck/mcp)
		os.Exit(mcp.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "agent" { // (the agent scripts: see deck/agents)
		os.Exit(agents.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "track" { // (the trackers' scripts: see deck/track)
		os.Exit(track.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
	snapshot := flag.String("snapshot", "", "print one frame at WIDTHxHEIGHT and exit")
	detail := flag.String("detail", "", "with --snapshot: the detail pane open on this tab")
	cursor := flag.Int("cursor", 0, "with --snapshot: the selected row")
	color := flag.Bool("color", false, "with --snapshot: keep the colors")
	filter := flag.String("filter", "", "prefilled filter (also matches :todo, :review, :agent…)")
	demo := flag.Bool("demo", false, "fake rows, nothing read from this machine nor run")
	agents := flag.Bool("agents", false, "open on the agents' view (a)")
	projects := flag.Bool("projects", false, "open on the projects' view (p)")
	next := flag.Bool("next", false, "open on what needs me the most (super+u)")
	flag.Parse()

	var m *model
	loader := new(board.Loader)
	if *demo {
		m = newDemo(*filter)
	} else {
		rows, st := loader.Load()
		m = newModel(rows, st, *filter)
		m.unspawned = m.readUnspawned()
		m.listsDir = listsDir()
		m.draftsDir = draftsDir()
		m.drafts = loadDrafts(m.draftsDir)
		m.ackedFile = ackedFile()
		m.keptDir = keptDir() // (the details fetched last time: shown at once)
		m.loadKept(m.keptDir, keptKeys(m))
		m.seenFile = seenFile() // (what was seen before: over what's seen first here)
		for k, e := range loadSeen(m.seenFile) {
			m.seen[k] = e
		}
		m.seedSeen()
		m.levelsFile = levelsFile()
		m.levelMarks = loadLevels(m.levelsFile) // (as seen before: over the board's first guesses)
		m.trackLevels()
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
			m.tab = -1
			for i, n := range tabNames {
				if strings.EqualFold(n, *detail) || i == tabDiscussion && strings.EqualFold(*detail, "threads") || i == tabDiff && strings.EqualFold(*detail, "diff") { // (their old names)
					m.tab = i
				}
			}
			if m.tab < 0 {
				fmt.Fprintln(os.Stderr, "deck: --detail takes agent, checks, discussion, description, code or pending")
				os.Exit(2)
			}
			if r := m.selected(); r != nil { // (its row's, as chosen on it: see shownTab)
				m.tabRow = r.Key
			}
		}
		// Its code colored at once (see below)
		startCode()
		if read := m.pollTranscript(); read != nil { // the Agent tab's, at once
			m.Update(read())
		}
		// The other tabs', at once (the details, the diff: a batch), the
		// failing checks' logs too
		var run func(tea.Cmd)
		run = func(cmd tea.Cmd) {
			if cmd == nil {
				return
			}
			msg := cmd()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					run(c)
				}
				return
			}
			if _, then := m.Update(msg); then != nil {
				if _, isDetail := msg.(detailMsg); isDetail {
					run(then)
				}
			}
		}
		run(m.fetchDetails())
		m.View()
		if fetch := fetchCode(); fetch != nil { // the code it shows, colored
			m.Update(fetch())
		}
		fmt.Println(m.View())
		return
	}

	m.prefetch = !*demo
	startPics() // (in kitty: images shown)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(&cursorOutput{File: os.Stdout}))
	pics.wake = func() { p.Send(picsWantedMsg{}) }
	startCode()
	codes.wake = func() { p.Send(codeWantedMsg{}) }
	pendingWatch.send = p.Send
	go watchPalette(p)
	if *next { // (once sized: see goNext's center)
		go p.Send(nextMsg{top: true})
	}
	if !*demo {
		defer writePid()() // (super+u's: see next.go)
		go watchNext(p)
		// local-work's cache lags: refreshed behind us, for the next look
		_, _ = spawn(nil, "local-work")
		go watchBoard(p, loader)
		go watchSettings(p)
		go watchTouched(p)
	}
	_, err := p.Run()
	m.flushSeen() // (those of the last second: kept too)
	m.flushLevels()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
