package agents

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"deck/source"
)

// State: agent-state, an agent's state as its harness tells it (from its
// hooks), for the panel and deck: <idle|running|done|attention|end|subagent>
// --harness <name> --session <id> [--transcript <path>] [--cwd <dir>]
// [--turn] [--message <text>] [--subagent <id> [--subagent-done]] (see
// deck help agent-state, whose usage tells what each means)
//
// Its usage: deck help agent-state (help/text/agent-state.txt)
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

// Told: what's told of an agent's state (see State's options)
type Told struct {
	State, Harness, Session, Transcript, Cwd, Message string
	Turn                                              bool   // a new one
	Subagent                                          string // a subagent's, its id
	SubagentDone                                      bool
	Shown                                             bool   // done, under my eyes: seen
	Row                                               string // the row it was started for, its when nothing it works on tells ("": none told)
	Started                                           string // when it did, one resumed ("": now, or as told before)
	Quiet                                             bool   // told before: no notification, no sound
	PID                                               string // the harness's process, one without a terminal, run by deck's daemon ("": up our parents)
}

// Tell: an agent's state recorded, told the panel, notified (see State)
func Tell(t Told, errs io.Writer) int {
	state, h, session, transcript, cwd, message, agent := t.State, t.Harness, t.Session, t.Transcript, t.Cwd, t.Message, t.Subagent
	path := file(session)
	subagents := path + ".subagents"
	_ = os.MkdirAll(source.AgentsDir(), 0o755)

	// Subagents keep their session marked as running, and surface their
	// requests for attention on it. A marker holding "attention": a
	// subagent waiting for us, its next tool use (or its end) putting the
	// session back to running
	if agent != "" {
		marker := filepath.Join(subagents, agent)
		b, _ := os.ReadFile(marker)
		waiting := strings.TrimRight(string(b), "\n") == "attention"
		switch state {
		case "subagent":
			if !t.SubagentDone {
				if os.MkdirAll(subagents, 0o755) == nil {
					touch(marker)
				}
				refreshPanel()
				return 0
			}
			_ = os.Remove(marker)
			_ = os.Remove(subagents) // (empty: gone)
			if !waiting {
				refreshPanel()
				return 0
			}
			state = "running"
		case "running":
			if _, err := os.Stat(marker); err != nil {
				return 0
			}
			_ = os.WriteFile(marker, nil, 0o644) // (emptied, its mtime refreshed)
			if !waiting {
				return 0
			}
		case "attention":
			if os.MkdirAll(subagents, 0o755) == nil {
				_ = os.WriteFile(marker, []byte("attention\n"), 0o644)
			}
		default:
			return 0
		}
	}
	if state == "subagent" {
		return 0
	}
	if state == "end" {
		unnotify(session)
		// Its worktree's slot freed once it's gone (a sweep, behind, giving
		// it time to exit)
		if a, ok := readFile(path); ok && slotOf(a["root"]) {
			if line := source.Command("agent-sweep", "--wait", "15"); line != nil {
				setsid(line...)
			}
		}
		_ = os.RemoveAll(path)
		_ = os.RemoveAll(subagents)
		refreshPanel()
		return 0
	}

	p := t.PID
	window, socket, kwin := "-", "-", "-"
	if p == "" {
		// The harness's process running this session, up our parents
		// (agent-list prunes those whose process is gone)
		pid := os.Getppid()
		for pid > 1 && !aliveAs(strconv.Itoa(pid), h) {
			if pid = ppid(pid); pid == 0 {
				pid = 1
			}
		}
		if pid <= 1 {
			fmt.Fprintf(errs, "agent-state: no %s process among my parents (see %s_alive)\n", h, h)
			return 1
		}
		p = strconv.Itoa(pid)

		// A background session has no terminal: what it inherited is the one
		// it left (or the one that started it), not its
		if _, bg := do(h, "background", p); !bg {
			window, socket, kwin = env("WINDOWID"), env("KITTY_LISTEN_ON"), env("KITTY_WINDOW_ID")
		}
	}
	shown := false
	if state == "attention" || state == "done" {
		shown = t.Shown || t.PID == "" && Displayed(window, socket, kwin)
	}
	if state == "done" && shown {
		state = "idle"
	}
	// Its turn over, on something still running: still at work (agent-list
	// tells it monitoring), no "Done" to tell yet
	watching := false
	if state == "done" {
		_, watching = do(h, "busy", p)
	}
	untold := "-"
	if watching {
		untold = "yes"
	}
	// Asking: the tools it runs the while, for agent-list to tell it
	// granted what it asked
	tools := "-"
	if state == "attention" {
		out, _ := do(h, "tools", p)
		if t := strings.Join(strings.Fields(out), ","); t != "" {
			tools = t
		}
	}

	previous, _ := readFile(path)
	now := strconv.FormatInt(time.Now().Unix(), 10)
	started, since := orNow(orElse(t.Started, previous["started"]), now), orNow(previous["since"], now)
	// A prompt starts a new turn, even when an interrupt (no hook) left the
	// session running. What it left running, once over, wakes it with no
	// prompt: a turn done as the last one, its "Done" still to tell
	switch {
	case t.Turn:
		since = now
	case t.PID != "" && previous["state"] == state && previous["transcript"] != transcript: // (/clear's)
	case previous["state"] == state && (t.PID == "" || previous["pid"] == p) && (previous["untold"] != "yes" || watching):
		return 0 // (nothing changed: awesome not pinged)
	}

	// Project: the git repository holding the session's cwd, else the cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	root := cwd
	if out, err := exec.Command("git", "-C", cwd, "rev-parse", "--show-toplevel").Output(); err == nil {
		root = strings.TrimRight(string(out), "\n")
	}
	project := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return '_'
		}
		return r
	}, filepath.Base(root))
	if strings.ContainsFunc(root, unicode.IsSpace) {
		root = "-" // (fields are space separated)
	}
	// The pull request it works on, from what it is, at each hook (it may
	// open one, or switch branches). Not from the environment: a
	// terminal's may be another's
	pr := orElse(orElse(sessionPR(h, transcript, root), t.Row), "-")
	_ = writeFile(path, source.Record{"state": state, "pid": p, "started": started, "window": window, "listen_on": socket,
		"kitty_window": kwin, "project": project, "transcript": transcript, "since": since, "pr": pr, "root": root,
		"untold": untold, "harness": h, "tools": tools, "daemon": map[bool]string{true: "yes"}[t.PID != ""]})
	if pr != "-" { // (its spawn's over, if any: it's up)
		_ = os.Remove(filepath.Join(source.AgentsDir(), ".spawning."+strings.Replace(pr, "/", ":", 1)))
	}
	// Its own spawn's mark too, whatever pull request it's on (none: tied to
	// it no more, swept from under it, the mark would hold the next spawn
	// off for its 15 minutes). Not a later spawn's, made since it started
	mark := os.Getenv("DECK_SPAWNING")
	if t.Row != "" {
		mark = spawningMark(t.Row)
	}
	if mark != "" && filepath.Dir(mark) == source.AgentsDir() && strings.HasPrefix(filepath.Base(mark), ".spawning.") {
		at, _ := strconv.ParseInt(started, 10, 64)
		if info, err := os.Stat(mark); err == nil && info.ModTime().Unix() <= at {
			_ = os.Remove(mark)
		}
	}
	refreshPanel()

	// Its notification outdated once it moves on (or got seen, as idle)
	if state == "running" || state == "idle" {
		unnotify(session)
	}
	if t.Quiet {
		return 0
	}
	// Off screen, or wanting us: which agent, a click away
	switch state {
	case "attention":
		notify(session, h, "normal", name(project, pr, h, transcript), orElse(message, "Needs your attention"))
	case "done":
		if watching {
			return 0
		}
		if message == "" {
			message, _ = do(h, "last_words", transcript)
		}
		notify(session, h, "low", "Done: "+name(project, pr, h, transcript), orElse(message, "Its turn is over"))
	}
	if sound := brand(h, "sound"); (state == "attention" || state == "done") && !shown && sound != "" {
		setsid("paplay", sound)
	}
	// A turn's end: what it left in its worktree, for local work
	if state == "done" || state == "idle" {
		if line := source.Command("local-work"); line != nil {
			setsid(line...)
		}
	}
	return 0
}

// env: a variable's value, - when unset or empty
func env(name string) string { return orElse(os.Getenv(name), "-") }

func orElse(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}

func orNow(s, now string) string {
	if s == "" {
		return now
	}
	return s
}

// touch: a file made, or its times now
func touch(path string) {
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.Close()
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}
