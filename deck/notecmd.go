package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// noteEnv: what deck note reads as it runs: the row its agent is on
// ($DECK_ROW, see agents.Spawn; an agent started before it was set: its
// worktree's agent-pr), its stdin (nil: a terminal, nothing piped)
type noteEnv struct {
	dir   string
	row   func() string
	stdin io.Reader
}

// noteMain: deck note [show|path|add|set|clear] [--on <row>] [<text>…]
// (see deck help note): a row's note read, written, by an agent (its own
// row's, unless --on names another) or anyone
func noteMain(args []string) int {
	var stdin io.Reader
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice == 0 {
		stdin = os.Stdin
	}
	return runNote(args, noteEnv{dir: notesDir(), row: agentRow, stdin: stdin}, os.Stdout, os.Stderr)
}

// agentRow: the row the agent running deck note is on ("": none known)
func agentRow() string {
	if row := os.Getenv("DECK_ROW"); row != "" {
		return row
	}
	out, err := exec.Command("git", "rev-parse", "--absolute-git-dir").Output()
	if err != nil {
		return ""
	}
	data, _ := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "agent-pr"))
	return strings.TrimSpace(string(data))
}

func runNote(args []string, env noteEnv, out, errs io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(errs, "deck note:", err)
		return 1
	}
	on, onSet, words, sub := "", false, []string{}, ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--on" && i+1 < len(args):
			on, onSet = args[i+1], true
			i++
		case strings.HasPrefix(a, "--on="):
			on, onSet = strings.TrimPrefix(a, "--on="), true
		case a == "--": // (the rest: the text, as is)
			words, i = append(words, args[i+1:]...), len(args)
		case sub == "" && len(words) == 0 && isNoteSub(a):
			sub = a
		default:
			words = append(words, a)
		}
	}
	if sub == "" {
		sub = "show"
	}
	if !onSet {
		on = env.row()
	}
	key, err := noteTarget(on)
	if err != nil {
		return fail(err)
	}
	if (sub == "show" || sub == "path" || sub == "clear") && len(words) > 0 {
		fmt.Fprintln(errs, "usage: deck note [show|path|clear] [--on <row>]; deck note add|set [--on <row>] [<text>…]")
		return 2
	}
	old := loadNotes(env.dir)[key]
	switch sub {
	case "show":
		if old == "" {
			fmt.Fprintf(errs, "deck note: no note on %s\n", key)
			return 0
		}
		fmt.Fprintln(out, old)
		return 0
	case "path":
		fmt.Fprintln(out, noteFile(env.dir, key))
		return 0
	case "clear":
		if err := writeNote(env.dir, key, ""); err != nil {
			return fail(err)
		}
		fmt.Fprintf(errs, "deck note: %s's note cleared\n", key)
		return 0
	}
	text := strings.Join(words, " ")
	if len(words) == 0 && env.stdin != nil {
		data, err := io.ReadAll(env.stdin)
		if err != nil {
			return fail(err)
		}
		text = string(data)
	}
	if text = strings.TrimSpace(text); text == "" {
		return fail(errBadNote)
	}
	if sub == "add" && old != "" {
		text = old + "\n\n" + text
	}
	if err := writeNote(env.dir, key, text); err != nil {
		return fail(err)
	}
	fmt.Fprintf(errs, "deck note: %s's note saved\n", key)
	return 0
}

// isNoteSub: a deck note subcommand's name
func isNoteSub(a string) bool {
	switch a {
	case "show", "path", "add", "set", "clear":
		return true
	}
	return false
}
