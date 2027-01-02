package agents

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"deck/source"
)

// State: an agent's state as its harness tells it, from its hooks, for the
// panel and deck: <idle|running|done|attention|end|subagent> --harness
// <name> --session <id> [--transcript <path>] [--cwd <dir>] [--turn]
// [--message <text>] [--subagent <id> [--subagent-done]]
func State(args []string, errs io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, "agent-state: --harness and --session are required")
		return 2
	}
	t := Told{State: args[0]}
	for i := 1; i < len(args); i++ {
		value := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch args[i] {
		case "--harness":
			t.Harness = value()
		case "--session":
			t.Session = value()
		case "--transcript":
			t.Transcript = value()
		case "--cwd":
			t.Cwd = value()
		case "--turn":
			t.Turn = true
		case "--message":
			t.Message = value()
		case "--subagent":
			t.Subagent = value()
		case "--subagent-done":
			t.SubagentDone = true
		default:
			fmt.Fprintln(errs, "agent-state: unknown option "+args[i])
			return 2
		}
	}
	if t.Session == "" || t.Harness == "" {
		fmt.Fprintln(errs, "agent-state: --harness and --session are required")
		return 2
	}
	return Tell(t, errs)
}

type Told struct {
	State, Harness, Session, Transcript, Cwd, Message string
	Turn                                              bool
	Subagent                                          string
	SubagentDone                                      bool
	Shown                                             bool   // done, under my eyes: seen; asking: no notification
	Row                                               string // the row it was started for: a ticket's, or when nothing it works on tells it; "": none
	Started                                           string // when it did, one resumed ("": now, or as told before)
	Quiet                                             bool   // told before: no notification, no sound
	PID                                               string // the harness's process, one without a terminal, run by deck's daemon ("": up our parents)
}

// Tell: an agent's state as told written down, for the panel and deck, and
// told me
func Tell(t Told, errs io.Writer) int {
	_ = os.MkdirAll(source.AgentsDir(), 0o755)
	if t.Subagent != "" && !t.subagent() || t.State == "subagent" {
		return 0
	}
	if t.State == "end" {
		t.end()
		return 0
	}

	p, window, socket, kwin := t.PID, "-", "-", "-"
	if p == "" {
		if p = t.parent(); p == "" {
			fmt.Fprintf(errs, "agent-state: no %s process among my parents (see %s_alive)\n", t.Harness, t.Harness)
			return 1
		}
		// A background session has no terminal: what it inherited is the one
		// it left, or the one that started it, not its
		if _, bg := do(t.Harness, "background", p); !bg {
			window, socket, kwin = env("WINDOWID"), env("KITTY_LISTEN_ON"), env("KITTY_WINDOW_ID")
		}
	}
	shown := false
	if t.State == "attention" || t.State == "done" {
		shown = t.Shown || t.PID == "" && Displayed(window, socket, kwin)
	}
	if t.State == "done" && shown {
		t.State = "idle"
	}
	// Its turn over, on something still running: still at work (agent-list
	// tells it monitoring), no "Done" to tell yet
	watching, untold := false, "-"
	if t.State == "done" {
		if _, watching = do(t.Harness, "busy", p); watching {
			untold = "yes"
		}
	}
	// Asking: the tools it runs meanwhile, for agent-list to tell a granted
	// one
	tools := "-"
	if t.State == "attention" {
		out, _ := do(t.Harness, "tools", p)
		tools = cmp.Or(strings.Join(strings.Fields(out), ","), "-")
	}

	previous, _ := readFile(file(t.Session))
	if t.same(previous, p, watching) {
		return 0 // awesome not pinged
	}
	now := strconv.FormatInt(time.Now().Unix(), 10)
	started, since := cmp.Or(t.Started, previous["started"], now), cmp.Or(previous["since"], now)
	if t.Turn {
		since = now
	}
	root, project := t.where()
	pr := t.worksOn(previous["pr"], root)
	_ = writeFile(file(t.Session), source.Record{"state": t.State, "pid": p, "started": started, "window": window, "listen_on": socket,
		"kitty_window": kwin, "project": project, "transcript": t.Transcript, "since": since, "pr": pr, "root": root,
		"untold": untold, "harness": t.Harness, "tools": tools, "daemon": map[bool]string{true: "yes"}[t.PID != ""]})
	t.dropMarks(pr, started)
	refreshPanel()

	// Its notification outdated once it moves on, or got seen (idle)
	if t.State == "running" || t.State == "idle" {
		unnotify(t.Session)
	}
	if !t.Quiet && !watching {
		t.announce(project, pr, shown)
	}
	return 0
}

// subagent: one of its subagents'. They keep their session marked as running,
// and surface their requests for attention on it. A marker holding
// "attention": a subagent waits for us; its next tool use or its end puts the
// session back to running. false: nothing more to tell, else t is its
// session's
func (t *Told) subagent() bool {
	dir := file(t.Session) + ".subagents"
	marker := filepath.Join(dir, t.Subagent)
	b, err := os.ReadFile(marker)
	waiting := strings.TrimRight(string(b), "\n") == "attention"
	switch t.State {
	case "subagent":
		if !t.SubagentDone {
			if os.MkdirAll(dir, 0o755) == nil {
				touch(marker)
			}
			subagentsMoved()
			refreshPanel()
			return false
		}
		_ = os.Remove(marker)
		_ = os.Remove(dir) // empty: gone
		subagentsMoved()
		if !waiting {
			refreshPanel()
		}
		t.State = "running"
		return waiting
	case "running":
		if err != nil {
			return false
		}
		_ = os.WriteFile(marker, nil, 0o644) // emptied, its mtime refreshed
		return waiting
	case "attention":
		if os.MkdirAll(dir, 0o755) == nil {
			_ = os.WriteFile(marker, []byte("attention\n"), 0o644)
		}
		return true
	}
	return false
}

func (t Told) end() {
	unnotify(t.Session)
	path := file(t.Session)
	// Its worktree's slot freed once it's gone: a sweep, behind, giving it
	// time to exit
	if a, ok := readFile(path); ok && slotOf(a["root"]) {
		behind("agent-sweep", "--wait", "15")
	}
	_ = os.RemoveAll(path)
	_ = os.RemoveAll(path + ".subagents")
	refreshPanel()
}

// parent: its harness's process, among our parents; "": none
func (t Told) parent() string {
	for pid := os.Getppid(); pid > 1; pid = ppid(pid) {
		if p := strconv.Itoa(pid); Runs(p, t.Harness) {
			return p
		}
	}
	return ""
}

// same: nothing changed since previous. A prompt starts a new turn, even when
// an interrupt (no hook) left the session running. What it left running, once
// over, wakes it with no prompt: a turn done as the last one, its "Done"
// still to tell
func (t Told) same(previous source.Record, pid string, watching bool) bool {
	if t.Turn || previous["state"] != t.State || t.PID != "" && previous["transcript"] != t.Transcript { // /clear's
		return false
	}
	return (t.PID == "" || previous["pid"] == pid) && (previous["untold"] != "yes" || watching)
}

// where: its checkout, else its directory; its project's name. Fields are
// space separated: none in them
func (t Told) where() (root, project string) {
	root = t.Cwd
	if root == "" {
		root, _ = os.Getwd()
	}
	if out, err := git(root, "rev-parse", "--show-toplevel"); err == nil {
		root = out
	}
	project = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return '_'
		}
		return r
	}, filepath.Base(root))
	if strings.ContainsFunc(root, unicode.IsSpace) {
		root = "-"
	}
	return root, project
}

// worksOn: the pull request it works on, from what it is at each hook (it may
// open one, or switch branches); "-": none. Not from the environment: a
// terminal's may be another's. Started for a ticket or a project: that one
// throughout, whichever of its pull requests' branches it is on.
func (t Told) worksOn(before, root string) string {
	if row := cmp.Or(t.Row, before); onLinear(row) { // a subagent's hook tells no row
		return row
	}
	return cmp.Or(sessionPR(t.Harness, t.Transcript, root), t.Row, "-")
}

// dropMarks: its spawn's over: it's up. Its own spawn's mark too, whatever
// pull request it's on: a mark left behind would hold the next spawn off for
// its 15 minutes. Not a later spawn's, made since it started.
func (t Told) dropMarks(pr, started string) {
	if pr != "-" {
		_ = os.Remove(spawningMark(pr))
	}
	mark := os.Getenv("DECK_SPAWNING")
	if t.Row != "" {
		mark = spawningMark(t.Row)
	}
	if filepath.Dir(mark) != source.AgentsDir() || !strings.HasPrefix(filepath.Base(mark), ".spawning.") {
		return
	}
	at, _ := strconv.ParseInt(started, 10, 64)
	if info, err := os.Stat(mark); err == nil && info.ModTime().Unix() <= at {
		_ = os.Remove(mark)
	}
}

// announce: a notification, a sound unless its terminal is under my eyes
func (t Told) announce(project, pr string, shown bool) {
	who := func() string { return name(project, pr, t.Harness, t.Transcript) }
	switch t.State {
	case "attention":
		if t.Shown {
			return
		}
		notify(t.Session, t.Harness, "normal", who(), cmp.Or(t.Message, "Needs your attention"))
	case "done":
		words := t.Message
		if words == "" {
			words, _ = do(t.Harness, "last_words", t.Transcript)
		}
		notify(t.Session, t.Harness, "low", "Done: "+who(), cmp.Or(words, "Its turn is over"))
	case "idle":
		behind("local-work")
		return
	default:
		return
	}
	if sound := brand(t.Harness, "sound"); !shown && sound != "" {
		setsid("paplay", sound)
	}
	if t.State == "done" {
		behind("local-work")
	}
}

func env(name string) string { return cmp.Or(os.Getenv(name), "-") }

// subagentsMoved: deck watches the agents' directory, not those in it
func subagentsMoved() { touch(filepath.Join(source.AgentsDir(), ".subagents")) }

// SubagentsGone: killed, should no hook tell: their session would be told
// running till they're deemed gone
func SubagentsGone(session string, ids []string) {
	dir := file(session) + ".subagents"
	for _, id := range ids {
		_ = os.Remove(filepath.Join(dir, filepath.Base(id)))
	}
	_ = os.Remove(dir) // empty: gone
	subagentsMoved()
}

func touch(path string) {
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.Close()
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}
