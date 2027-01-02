// deck: my agents, local work and pull requests, the Sentry issues I follow
// and my Linear tickets, live. Rows come from the trackers and agent-list,
// and reload as their caches change. --snapshot WxH prints one frame and
// exits: no terminal needed.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"deck/agentd"
	"deck/agents"
	"deck/board"
	"deck/help"
	"deck/mcp"
	"deck/settings"
	"deck/track"
	"deck/ui"

	tea "github.com/charmbracelet/bubbletea"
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
	o := snapshotOf{}
	flag.StringVar(&o.size, "snapshot", "", "print one frame at WIDTHxHEIGHT and exit")
	flag.StringVar(&o.detail, "detail", "", "with --snapshot: the detail pane open on this tab")
	flag.IntVar(&o.cursor, "cursor", 0, "with --snapshot: the selected row")
	flag.BoolVar(&o.color, "color", false, "with --snapshot: keep the colors")
	filter := flag.String("filter", "", "prefilled filter (also matches :todo, :review, :agent…; !word: not, ^word, word$: starting, ending with)")
	demo := flag.Bool("demo", false, "fake rows, nothing read from this machine nor run")
	projects := flag.Bool("projects", false, "open on the projects' view (gb)")
	next := flag.Bool("next", false, "open on what needs me the most (super+u)")
	flag.Usage = func() { usage(os.Stderr) }

	if code, ok := helpAsked(os.Args[1:]); ok {
		os.Exit(code)
	}
	// Creates the settings file if missing, to fill in.
	_ = settings.Ensure()
	if code, ok := command(os.Args[1:]); ok {
		os.Exit(code)
	}
	flag.Parse()

	var m *model
	loader := new(board.Loader)
	if *demo {
		m = newDemo(*filter)
	} else {
		m = loaded(loader, *filter)
	}
	if *projects {
		m.mode = projectsMode
		m.refilter()
	}
	if o.size != "" {
		os.Exit(m.snapshot(o))
	}
	os.Exit(m.show(loader, *demo, *next))
}

// helpAsked: the help args ask for, printed; ok: false: none asked
func helpAsked(args []string) (code int, ok bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch rest := args[1:]; args[0] {
	case "help", "--help", "-h":
		return commandHelp(rest), true
	case "agent", "track":
		if len(rest) == 0 || help.Asked(rest) {
			groupHelp(args[0])
			return 0, true
		}
		if help.Asked(rest[1:]) {
			return commandHelp(args[:2]), true
		}
	case "agentd":
		if help.Asked(rest) || len(rest) > 1 && rest[0] != "claude" && help.Asked(rest[1:]) {
			return commandHelp(args[:1]), true
		}
	case "mcp-portal", "note":
		if help.Asked(rest) {
			return commandHelp(args[:1]), true
		}
	}
	return 0, false
}

// groupHelp: the commands under group
func groupHelp(group string) {
	fmt.Printf("deck %s <command> [<argument>…]: one of\n", group)
	help.Commands(os.Stdout, group)
	fmt.Println("Each one's help: deck help <command>, deck " + group + " <command> --help")
}

// command: one of deck's run; ok: false: none, the board then
func command(args []string) (code int, ok bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch rest := args[1:]; args[0] {
	case "mcp-portal":
		return mcp.Main(rest, os.Stdout, os.Stderr), true
	case "note":
		return noteMain(rest), true
	case "agent":
		return agents.Main(rest, os.Stdout, os.Stderr), true
	case "agentd":
		return agentd.Main(rest, os.Stdout, os.Stderr), true
	case "track":
		return track.Main(rest, os.Stdout, os.Stderr), true
	}
	return 0, false
}

// show: the board, until quit; the exit status
func (m *model) show(loader *board.Loader, demo, next bool) int {
	if os.Getenv("GOGC") == "" { // it runs half as often, a few MB more: each frame is thrown away
		debug.SetGCPercent(200)
	}
	m.prefetch = !demo
	ui.StartPics() // images, in kitty only
	out := &ui.CursorOutput{File: os.Stdout}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out))
	if !demo {
		give := lender(p, out)
		m.exec, m.job = lend(give), nvimRunner(give)
		m.notify = notifier(agents.Outcome, func(n toldNote) { p.Send(n) })
	}
	ui.Pics.Wake = func() { p.Send(ui.PicsWantedMsg{}) }
	ui.StartCode()
	ui.Codes.Wake = func() { p.Send(ui.CodeWantedMsg{}) }
	codeWatch.send = p.Send
	go watchPalette(p)
	if next { // once sized
		go p.Send(nextMsg{top: true})
	}
	if !demo {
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
		return 1
	}
	return 0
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
