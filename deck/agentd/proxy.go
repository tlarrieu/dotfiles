package agentd

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"deck/source"
)

// claudeCommands: claude's own subcommands: no prompt's
var claudeCommands = []string{"accept-program", "agents", "attach", "auth", "auto-mode", "doctor", "gateway", "import", "install", "logs",
	"mcp", "plugin", "plugins", "purge", "respawn", "rm", "setup-token", "stop", "kill", "ultrareview", "update", "upgrade", "help"}

// claudePassed: its options a session of the daemon's takes as they are,
// each with a value
var claudePassed = []string{"--model", "--effort", "--agent", "--fallback-model", "--permission-mode", "--append-system-prompt"}

// proxied: claude's arguments, as typed, as a spawn asked the daemon;
// false: not one it can do as they say (a subcommand, -p, an option it
// doesn't know): the real one's. last: the latest session here, for -c
func proxied(args []string, last func() string) (Request, bool, error) {
	q := Request{Do: "spawn", Harness: "claude"}
	var words []string
	continued := false
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		take := func() bool { // (its value: after =, else the next one)
			if !joined && i+1 < len(args) {
				i++
				value, joined = args[i], true
			}
			return joined
		}
		switch {
		case args[i] == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case args[i] == "-c", args[i] == "--continue":
			continued = true
		case name == "-r", name == "--resume":
			if !take() || !sessionID.MatchString(value) { // (its picker, a session by its name)
				return q, false, nil
			}
			q.Resume = value
		case slices.Contains(claudePassed, name):
			if !take() {
				return q, false, nil
			}
			if value != "" { // (a script's variable, unset)
				q.Args = append(q.Args, name, value)
			}
		case strings.HasPrefix(args[i], "-"):
			return q, false, nil
		case len(words) == 0 && slices.Contains(claudeCommands, args[i]):
			return q, false, nil
		default:
			words = append(words, args[i])
		}
	}
	q.Prompt = strings.Join(words, " ")
	if continued && q.Resume == "" {
		if q.Resume = last(); q.Resume == "" {
			return q, true, errors.New("no conversation to continue here")
		}
	}
	return q, true, nil
}

// lastSession: the latest Claude session of dir ("": none)
func lastSession(dir string) string {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir((&claude{}).transcript("x", dir)), "*.jsonl"))
	last, at := "", int64(0)
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if info, err := os.Stat(f); err == nil && sessionID.MatchString(id) && info.ModTime().UnixNano() > at {
			last, at = id, info.ModTime().UnixNano()
		}
	}
	return last
}

// realClaude: claude itself on args, in our place, with my settings
func realClaude(args []string) error {
	program, err := find("claude", os.Environ())
	if err != nil {
		return err
	}
	line := []string{"claude"}
	if s := filepath.Join(source.ConfigHome(), "claude", "settings.json"); exists(s) {
		line = append(line, "--settings", s)
	}
	return syscall.Exec(program, append(line, args...), os.Environ())
}

// trusted: whether I trust what dir holds (its settings, its hooks run as
// Claude starts there): told Claude, there or above it (a worktree: its
// repository too), or us. Claude asks it itself, but headless
func trusted(dir string) bool {
	var c struct {
		Projects map[string]struct{ HasTrustDialogAccepted bool }
	}
	home, _ := os.UserHomeDir()
	b, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	_ = json.Unmarshal(b, &c)
	from := []string{dir}
	if r := repositoryOf(dir); r != "" {
		from = append(from, r)
	}
	for _, d := range from {
		for ; ; d = filepath.Dir(d) {
			if c.Projects[d].HasTrustDialogAccepted {
				return true
			}
			if d == filepath.Dir(d) {
				break
			}
		}
	}
	b, _ = os.ReadFile(trustFile())
	return slices.Contains(strings.Split(string(b), "\n"), dir)
}

// repositoryOf: the main checkout of the repository dir is a worktree of, as
// it says itself, not dir alone (whose .git may claim any); "": none
func repositoryOf(dir string) string {
	git := func(dir string, args ...string) string {
		out, _ := exec.Command("git", append([]string{"-C", dir, "--no-optional-locks"}, args...)...).Output()
		return strings.TrimSpace(string(out))
	}
	top, common := git(dir, "rev-parse", "--show-toplevel"), git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if top == "" || common == "" {
		return ""
	}
	main := filepath.Dir(common)
	if !slices.Contains(strings.Split(git(main, "worktree", "list", "--porcelain"), "\n"), "worktree "+top) {
		return ""
	}
	return main
}

// trustFile: the directories I told us I trust, one a line: those alone,
// not what they hold
func trustFile() string { return filepath.Join(source.StateHome(), "deck", "trusted") }

// askTrust: whether I trust dir, asked once
func askTrust(dir string, in io.Reader, out io.Writer) bool {
	fmt.Fprintf(out, "First agent in %s: it may read, edit and run what's there,\nits own Claude settings and hooks included. Trust it? [y/N] ", dir)
	l, _ := bufio.NewReader(in).ReadString('\n')
	if l = strings.ToLower(strings.TrimSpace(l)); l != "y" && l != "yes" {
		return false
	}
	if os.MkdirAll(filepath.Dir(trustFile()), 0o755) == nil {
		if f, err := os.OpenFile(trustFile(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			fmt.Fprintln(f, dir)
			f.Close()
		}
	}
	return true
}
