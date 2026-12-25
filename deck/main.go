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
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"deck/agentd"
	"deck/agents"
	"deck/board"
	"deck/help"
	"deck/mcp"
	"deck/settings"
	"deck/track"
)

// gitRepo: what names git's repository in the environment, over the
// directory it's run in
var gitRepo = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_PREFIX", "GIT_NAMESPACE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"}

// leaveRepo: gitRepo dropped: run by a git hook (post-checkout, pre-push:
// see config/git/hooks), what deck asks of a repository, by its directory,
// would be answered of the hook's
func leaveRepo() {
	for _, v := range gitRepo {
		_ = os.Unsetenv(v)
	}
}

func main() {
	leaveRepo()
	snapshot := flag.String("snapshot", "", "print one frame at WIDTHxHEIGHT and exit")
	detail := flag.String("detail", "", "with --snapshot: the detail pane open on this tab")
	cursor := flag.Int("cursor", 0, "with --snapshot: the selected row")
	color := flag.Bool("color", false, "with --snapshot: keep the colors")
	filter := flag.String("filter", "", "prefilled filter (also matches :todo, :review, :agent…)")
	demo := flag.Bool("demo", false, "fake rows, nothing read from this machine nor run")
	projects := flag.Bool("projects", false, "open on the projects' view (p)")
	next := flag.Bool("next", false, "open on what needs me the most (super+u)")
	flag.Usage = func() { usage(os.Stderr) }

	// Help: deck help [<command>], deck <command> --help
	if args := os.Args[1:]; len(args) > 0 {
		switch {
		case args[0] == "help" || args[0] == "--help" || args[0] == "-h":
			os.Exit(commandHelp(args[1:]))
		case (args[0] == "agent" || args[0] == "track") && (len(args) == 1 || help.Asked(args[1:])):
			fmt.Printf("deck %s <command> [<argument>…]: one of\n", args[0])
			help.Commands(os.Stdout, args[0])
			fmt.Println("Each one's help: deck help <command>, deck " + args[0] + " <command> --help")
			os.Exit(0)
		case (args[0] == "agent" || args[0] == "track") && help.Asked(args[2:]):
			os.Exit(commandHelp(args[:2]))
		case (args[0] == "mcp-portal" || args[0] == "note" || args[0] == "agentd") && help.Asked(args[1:]):
			os.Exit(commandHelp(args[:1]))
		case args[0] == "agentd" && len(args) > 1 && args[1] != "claude" && help.Asked(args[2:]): // (claude --help: its own)
			os.Exit(commandHelp(args[:1]))
		}
	}

	// The settings' file, missing: created, to fill in
	_ = settings.Ensure()
	if len(os.Args) > 1 && os.Args[1] == "mcp-portal" { // (see deck/mcp)
		os.Exit(mcp.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "note" { // (see notecmd.go)
		os.Exit(noteMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "agent" { // (the agents' commands: see deck/agents)
		os.Exit(agents.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "agentd" { // (the daemon running agents: see deck/agentd)
		os.Exit(agentd.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "track" { // (the trackers: see deck/track)
		os.Exit(track.Main(os.Args[2:], os.Stdout, os.Stderr))
	}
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
		s := settings.Load()
		m.noise, m.specs, m.shortNames = s.GitHub.Noise, s.SpecPatterns(), s.ShortNames()
		m.noiseHidden = loadPRMarks(prMarksFile("noise-hidden"))
		m.focusFiles = loadFocusMarks(prMarksFile("code-focus"))
		m.notesDir = notesDir()
		m.notes = loadNotes(m.notesDir)
		m.levelsFile = levelsFile()
		m.levelMarks = loadLevels(m.levelsFile) // (as seen before: over the board's first guesses)
		m.trackLevels()
	}

	switch {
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
				if strings.EqualFold(n, *detail) || i == tabDiscussion && strings.EqualFold(*detail, "threads") || i == tabDiff && strings.EqualFold(*detail, "diff") ||
					i == tabMain && slices.ContainsFunc([]string{"pr", "checks", "description"}, func(s string) bool { return strings.EqualFold(*detail, s) }) { // (their old names)
					m.tab = i
				}
			}
			if m.tab < 0 {
				fmt.Fprintln(os.Stderr, "deck: --detail takes agent, overview, discussion, code, pending or jobs")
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

	if os.Getenv("GOGC") == "" { // (each frame drawn, thrown away: collected half as often, a few MB more)
		debug.SetGCPercent(200)
	}
	m.prefetch = !*demo
	startPics() // (in kitty: images shown)
	out := &cursorOutput{File: os.Stdout}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out))
	if !*demo { // (it runs none)
		give := lender(p, out)
		m.exec, m.job = lend(give), jobRunner(give)
		m.notify = notifier(agents.Outcome, func(n toldNote) { p.Send(n) })
	}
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
		if asked := agents.TakeShown(); asked != "" { // (started for it: see show.go, project.go)
			go p.Send(askedMsg(asked))
		}
		// local-work's cache lags: refreshed behind us, for the next look
		_, _ = spawn(nil, "local-work")
		go watchBoard(p, loader)
		go watchSettings(p)
		go watchTouched(p)
		go watchNotes(p, m.notesDir)
	}
	_, err := p.Run()
	for _, j := range m.nvims { // (told on q: see quit)
		j.hangUp()
	}
	m.flushSeen() // (those of the last second: kept too)
	m.flushLevels()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// usage: deck's help: the board's flags, its commands
func usage(out io.Writer) {
	fmt.Fprint(out, `deck: the board (pull requests, reviews, tickets, issues, agents), and its commands

Usage: deck [<flag>…]                 the board
       deck <command> [<argument>…]   one of its commands (below)
       deck help <command>            a command's help (deck <command> --help too)

Flags:
`)
	flag.CommandLine.SetOutput(out)
	flag.PrintDefaults()
	fmt.Fprintln(out, "\nCommands:")
	help.Commands(out, "")
}

// commandHelp: deck help [<command>]: a command's help (none: deck's)
func commandHelp(words []string) int {
	if len(words) == 0 {
		usage(os.Stdout)
		return 0
	}
	text, ok := help.Text(words...)
	if !ok {
		fmt.Fprintln(os.Stderr, "deck help: no such command: "+strings.Join(words, " "))
		usage(os.Stderr)
		return 2
	}
	fmt.Print(text)
	return 0
}
