package agentd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"

	"deck/agentd/wire"
	"deck/agents"
)

func Main(args []string, out, errs io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(errs, "deck agentd: "+strings.TrimSpace(err.Error()))
		return 1
	}
	if len(args) == 0 {
		return run(errs)
	}
	usage := func() int {
		fmt.Fprintln(errs, "usage: deck agentd [spawn|claude|adopt|check|list|watch|prompt|shell|set|interrupt|restart|stop|upgrade] (see deck help agentd)")
		return 2
	}
	q := Request{Do: args[0]}
	show := false
	rest := args[1:]
	switch q.Do {
	case "claude": // claude's arguments: a session, unless it's the real one's to do
		dir, err := os.Getwd()
		if err != nil {
			return fail(err)
		}
		mine, ok, err := proxied(rest, func() string { return lastSession(dir) })
		if !ok || !terminal(os.Stdin) || !terminal(os.Stdout) { // a script's, in a pipe: -p's, as claude has it
			return fail(realClaude(rest))
		}
		if err != nil {
			return fail(err)
		}
		if !trusted(dir) && !askTrust(dir, os.Stdin, out) {
			return 1
		}
		q, show = mine, true
		q.Dir, q.Env = dir, os.Environ()
	case "spawn":
		dir := "."
		show = terminal(os.Stdout) // asked by hand: deck on it; not by a script
	options:
		for len(rest) > 0 {
			switch {
			case rest[0] == "--":
				rest = rest[1:]
				break options
			case rest[0] == "--no-show":
				show, rest = false, rest[1:]
				continue
			case len(rest) > 1 && rest[0] == "--dir":
				dir = rest[1]
			case len(rest) > 1 && rest[0] == "--harness":
				q.Harness = rest[1]
			case len(rest) > 1 && rest[0] == "--resume":
				q.Resume = rest[1]
			case strings.HasPrefix(rest[0], "-"):
				fmt.Fprintln(errs, "deck agentd spawn: unknown option, or no value: "+rest[0])
				return 2
			default:
				break options
			}
			rest = rest[2:]
		}
		full, err := filepath.Abs(dir)
		if err != nil {
			return fail(err)
		}
		q.Dir, q.Prompt, q.Env = full, strings.Join(rest, " "), os.Environ()
		if q.Harness == "" {
			q.Harness = os.Getenv("AGENT_HARNESS")
		}
	case "check":
		return checkCLI(rest, out, errs)
	case "ready": // a build checked, before the daemon runs it
		return 0
	case "list", "upgrade":
	case "watch", "interrupt", "restart", "stop", "adopt":
		if len(rest) != 1 {
			return usage()
		}
		q.Agent = rest[0]
	case "set":
		if len(rest) != 3 {
			return usage()
		}
		q.Agent, q.What, q.Value = rest[0], rest[1], rest[2]
	case "prompt", "shell":
		if len(rest) < 2 {
			return usage()
		}
		q.Agent, q.Prompt = rest[0], strings.Join(rest[1:], " ")
	default:
		return usage()
	}

	if q.Do == "spawn" { // the others: about agents of one running
		r, err := wire.Spawn(q)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, r.Agents[0].ID)
		if show && agents.Show(r.Agents[0].ID) != nil {
			fmt.Fprintln(errs, "deck agentd: it runs, but deck couldn't be brought up on it")
		}
		return 0
	}
	c, err := Dial()
	if err != nil {
		return fail(fmt.Errorf("can't reach the daemon: %w", err))
	}
	defer c.Close()
	r, err := c.Ask(q)
	if q.Do == "upgrade" && errors.Is(err, io.EOF) { // its program replaced: the new one answers
		c.Close()
		if c, err = Dial(); err == nil {
			_, err = c.Ask(Request{Do: "list"})
		}
	}
	if err != nil {
		return fail(err)
	}
	switch q.Do {
	case "list":
		fmt.Fprintln(out, "#id\tharness\tstate\tdir")
		for _, a := range r.Agents {
			fmt.Fprintln(out, strings.Join([]string{a.ID, a.Harness, a.State, a.Dir}, "\t"))
		}
	case "watch":
		w := json.NewEncoder(out)
		for {
			_ = w.Encode(r)
			if r.Event != nil && r.Event.Kind == Ended {
				return 0
			}
			if r, err = c.Next(); err != nil {
				return fail(err)
			}
		}
	}
	return 0
}

func terminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

func orOurs(env []string) []string {
	if len(env) == 0 {
		return os.Environ()
	}
	return env
}

// environment: env, an agent's, but what tells the terminal, or the agent,
// it was asked from
func environment(env []string) []string {
	var out []string
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		switch {
		case k == "WINDOWID", k == "TERM", k == "TERMINFO", k == "COLORTERM", strings.HasPrefix(k, "KITTY_"),
			k == "CLAUDECODE", k == "CLAUDE_PID", k == "CLAUDE_EFFORT", k == "CLAUDE_MODEL", strings.HasPrefix(k, "CLAUDE_CODE_") && k != "CLAUDE_CODE_USE_BEDROCK",
			strings.HasPrefix(k, "DECK_") && k != "DECK_BIN", strings.HasPrefix(k, "AGENT_"):
			continue
		}
		out = append(out, e)
	}
	return out
}

// run: the daemon, until told to stop; its agents stopped too, for the next
// to resume. The ones a program before us had are ours
func run(errs io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(errs, "deck agentd: "+err.Error())
		return 1
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	d := &daemon{agents: map[string]*agent{}, resuming: map[string]bool{}, checks: newChecks()}
	l, lock, ok, err := d.takeOver()
	if err != nil {
		return fail(err)
	}
	if !ok {
		if l, lock, err = listen(); err != nil {
			return fail(err)
		}
		d.resume()
	}
	defer lock.Close()
	defer l.Close()
	d.hand = func() error { return d.handOver(l, lock) }
	go d.serve(l)
	go updates()
	<-signals
	l.Close()
	d.close()
	return 0
}
