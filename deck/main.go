// deck: my agents, local work and pull requests, the Sentry issues I follow
// and my Linear tickets, live. Rows come from the trackers and agent-list,
// and reload as their caches change. --snapshot WxH prints one frame and
// exits: no terminal needed.
package main

import (
	"deck/ui"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"runtime/debug"
	"slices"
	"strings"

	"deck/agentd"
	"deck/agents"
	"deck/archive"
	"deck/board"
	"deck/files"
	"deck/help"
	"deck/mcp"
	"deck/settings"
	"deck/source"
	"deck/track"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// gitRepo: git's env vars naming a repository, which win over the directory.
var gitRepo = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_PREFIX", "GIT_NAMESPACE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"}

// leaveRepo: drops gitRepo, so a git hook's repository doesn't answer for
// deck's directory.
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
	filter := flag.String("filter", "", "prefilled filter (also matches :todo, :review, :agent…; !word: not, ^word, word$: starting, ending with)")
	demo := flag.Bool("demo", false, "fake rows, nothing read from this machine nor run")
	projects := flag.Bool("projects", false, "open on the projects' view (gb)")
	next := flag.Bool("next", false, "open on what needs me the most (super+u)")
	flag.Usage = func() { usage(os.Stderr) }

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
		case args[0] == "agentd" && len(args) > 1 && args[1] != "claude" && help.Asked(args[2:]):
			os.Exit(commandHelp(args[:1]))
		}
	}

	// Creates the settings file if missing, to fill in.
	_ = settings.Ensure()
	if len(os.Args) > 1 {
		args := os.Args[2:]
		switch os.Args[1] {
		case "mcp-portal":
			os.Exit(mcp.Main(args, os.Stdout, os.Stderr))
		case "note":
			os.Exit(noteMain(args))
		case "agent":
			os.Exit(agents.Main(args, os.Stdout, os.Stderr))
		case "agentd":
			os.Exit(agentd.Main(args, os.Stdout, os.Stderr))
		case "track":
			os.Exit(track.Main(args, os.Stdout, os.Stderr))
		}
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
		m.reload = func() tea.Msg {
			rows, st := loader.Load("main") // the least it reads: the rest as last read
			return boardMsg{rows, st}
		}
		m.claim = func(rec source.Record, on bool) {
			if on {
				loader.Claim(rec)
			} else {
				loader.Unclaim(rec.Get("id"))
			}
		}
		m.letGoOf = func(id string, on bool) {
			if on {
				loader.Release(id)
			} else {
				loader.Unrelease(id)
			}
		}
		m.rebuild = func() tea.Msg {
			rows, st := loader.Rebuild()
			return boardMsg{rows, st}
		}
		m.keep = func(pr string, on, bench bool) {
			if on {
				loader.Keep(pr, bench)
			} else {
				loader.LetGo(pr)
			}
		}
		m.listsDir = listsDir()
		m.draftsDir = draftsDir()
		m.drafts = loadDrafts(m.draftsDir)
		m.loadUnsent(unsentDir())
		m.clearedFile = clearedFile()
		verifyLog = verifyLogFile()
		m.jobsCleared = loadCleared(m.clearedFile)
		m.keptDir = keptDir()
		m.loadKept(m.keptDir, keptKeys(m))
		m.seenFile = seenFile()
		marks := loadSeen(m.seenFile)
		m.seenKept = files.Keep(marks)
		maps.Copy(m.seen, marks)
		m.seedSeen()
		s := settings.Load()
		m.noise, m.specs, m.shortNames = s.GitHub.Noise, s.SpecPatterns(), s.ShortNames()
		m.noiseHidden = loadPRMarks(prMarksFile("noise-hidden"))
		m.focusFiles = loadFocusMarks(prMarksFile("code-focus"))
		m.notesDir = notesDir()
		m.notes = loadNotes(m.notesDir)
		verifyDir = verifyKeptDir()
		m.loadVerifies() // before the levels: held, a row's is by it
		m.levelsFile = levelsFile()
		m.levelMarks = loadLevels(m.levelsFile) // over the board's first guesses
		m.levelsKept = files.Keep(m.levelMarks)
		m.trackLevels()
		m.archived, m.saveArchive = archive.Open()
		m.snoozeFile = prMarksFile("snooze")
		m.comeBack()
		m.refilter()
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
				if strings.EqualFold(n, *detail) || i == tabActivity && slices.ContainsFunc([]string{"discussion", "threads"}, func(s string) bool { return strings.EqualFold(*detail, s) }) || i == tabDiff && strings.EqualFold(*detail, "diff") || i == tabNew && strings.EqualFold(*detail, "new") ||
					i == tabMain && slices.ContainsFunc([]string{"pr", "checks", "description"}, func(s string) bool { return strings.EqualFold(*detail, s) }) { // their old names
					m.tab = i
				}
			}
			if m.tab < 0 {
				fmt.Fprintln(os.Stderr, "deck: --detail takes agent, news, overview, activity, code, unseen or jobs")
				os.Exit(2)
			}
			if r := m.selected(); r != nil {
				m.tabRow = r.Key
			}
		}
		ui.StartCode()
		if read := m.pollTranscript(); read != nil {
			m.Update(read())
		}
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
		if fetch := ui.FetchCode(); fetch != nil { // GC runs half as often, a few MB more: each frame is thrown away.
			m.Update(fetch())
		}
		fmt.Println(m.View())
		return
	}

	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(200)
	}
	m.prefetch = !*demo
	ui.StartPics() // images, in kitty only
	out := &ui.CursorOutput{File: os.Stdout}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out))
	if !*demo {
		give := lender(p, out)
		m.exec, m.job = lend(give), nvimRunner(give)
		m.notify = notifier(agents.Outcome, func(n toldNote) { p.Send(n) })
	}
	ui.Pics.Wake = func() { p.Send(ui.PicsWantedMsg{}) }
	ui.StartCode()
	ui.Codes.Wake = func() { p.Send(ui.CodeWantedMsg{}) }
	codeWatch.send = p.Send
	go watchPalette(p)
	if *next { // once sized
		go p.Send(nextMsg{top: true})
	}
	if !*demo {
		defer writePid()()
		go watchNext(p)
		if asked := agents.TakeShown(); asked != "" {
			go p.Send(askedMsg(asked))
		}
		// local-work's cache lags: refreshed for the next look.
		_, _ = spawn(nil, "local-work")
		go watchBoard(p, loader)
		go watchSettings(p)
		go watchTouched(p)
		go watchNotes(p, m.notesDir)
	}
	_, err := p.Run()
	for _, j := range m.nvims {
		j.hangUp()
	}
	m.flushSeen()
	m.flushLevels()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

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

// commandHelp: deck help [<command>]: none: deck's own.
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
