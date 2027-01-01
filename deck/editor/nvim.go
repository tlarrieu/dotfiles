// Package editor: where deck's t and enter take a directory: a neovim to run
// in it, on a file, or the kitty window already there
package editor

import (
	"cmp"
	"context"
	"deck/agents"
	"deck/source"
	"deck/work"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Run: a neovim run in deck's terminal, in Dir. Without Dir, a kitty
// window is brought up.
type Run struct {
	Dir  string
	Line []string
	Open []string
	PR   string // owner/repo#number; "": none
}

// Nvim: the neovim run in a directory, in deck's terminal. A --file
// deleted from the work opens --old-file at --old-line, read-only at the
// base. --pr: the agent slot's worktree at the head.
func Nvim(args []string) (r Run, err error) {
	fs := flag.NewFlagSet("nvim_at", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pr, head := fs.String("pr", "", ""), fs.String("head", "", "")
	file, line := fs.String("file", "", ""), fs.Int("line", 0, "")
	oldFile, oldLine := fs.String("old-file", "", ""), fs.Int("old-line", 0, "")
	git := fs.Bool("git", false, "")
	if err := fs.Parse(args); err != nil {
		return r, err
	}
	dir := strings.TrimSuffix(fs.Arg(0), "/")
	hold := false
	if *pr != "" && dir == "" {
		if dir = agents.HeldFor(*pr); dir == "" {
			if dir, err = prWorktree(*pr, *head); err != nil {
				return r, err
			}
			hold = true
		}
	}
	if !dirExists(dir) {
		return r, errors.New("no such directory: " + dir)
	}
	open := target{dir: dir, git: *git}
	open.pick(*file, *line, *oldFile, *oldLine)
	if hold {
		return Run{Dir: dir, Line: open.held(*pr), Open: open.excmds(), PR: *pr}, nil
	}
	r = Run{Dir: dir, Line: open.command(), Open: open.excmds()}
	if *git {
		r.Open = []string{"below Git", "silent! normal ]/"}
	}
	return r, nil
}

// prWorktree: an agent slot's worktree, detached at pr's head. The commit is
// fetched as PRRefs/<number> when the clone lacks it.
func prWorktree(pr, head string) (string, error) {
	repo, number, ok := strings.Cut(pr, "#")
	if !ok || repo == "" || number == "" {
		return "", fmt.Errorf("not a pull request: %s", pr)
	}
	ctx := context.Background()
	clone, err := work.Clone(ctx, repo)
	if err != nil {
		return "", err
	}
	if head == "" || exec.Command("git", "-C", clone, "cat-file", "-e", head+"^{commit}").Run() != nil {
		if err := work.Prefetch(ctx, clone, repo, number); err != nil {
			return "", fmt.Errorf("could not fetch %s: %v", pr, err)
		}
		out, err := exec.Command("git", "-C", clone, "rev-parse", work.PRRefs+"/"+number).Output()
		if err != nil {
			return "", fmt.Errorf("no head fetched for %s", pr)
		}
		head = strings.TrimSpace(string(out))
	}
	_, wt, _, err := agents.Worktree(clone, head, "")
	return wt, err
}

// target: what neovim opens: a file in dir (relative; "": none) at a line
// (0: its top). rev: its revision there, read-only ("": the file itself).
// git: fugitive's status alone, on its first file; ctrl+s there closes it,
// back to deck.
type target struct {
	dir, file, rev string
	line           int
	git            bool
}

// pick: opens file at line if it's in dir; else oldFile at oldLine, its base
// revision.
func (o *target) pick(file string, line int, oldFile string, oldLine int) {
	if file != "" {
		if _, err := os.Stat(filepath.Join(o.dir, file)); err == nil {
			o.file, o.line = file, line
			return
		}
	}
	if oldFile = cmp.Or(oldFile, file); oldFile != "" {
		o.file, o.line, o.rev = oldFile, oldLine, baseRev(o.dir)
	}
}

func (o target) held(pr string) []string {
	bin := cmp.Or(source.Bin(), "deck")
	line := []string{"fish", "-c", "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(bin) + "' agent hold $argv", "--",
		o.dir, pr, "--"}
	for _, c := range o.excmds() {
		line = append(line, "-c", c)
	}
	return line
}

// excmds: Ex commands opening it; none without a file.
func (o target) excmds() []string {
	switch {
	case o.git:
		return []string{"0Git", "silent! normal ]/"}
	case o.file == "":
		return nil
	case o.rev != "":
		cmds := []string{"Gedit " + Escape(o.rev+":"+o.file)}
		if o.line > 0 {
			cmds = append(cmds, strconv.Itoa(o.line))
		}
		return cmds
	case o.line > 0:
		return []string{"drop +" + strconv.Itoa(o.line) + " " + Escape(filepath.Join(o.dir, o.file))}
	}
	return []string{"drop " + Escape(filepath.Join(o.dir, o.file))}
}

// command: a new neovim's command line, through fish for its PATH.
func (o target) command() []string {
	line := []string{"fish", "-c", "nvim $argv", "--"}
	for _, c := range o.excmds() {
		line = append(line, "-c", c)
	}
	return line
}

// Escape: a path escaped as fnameescape does, for an Ex command.
func Escape(path string) string {
	var b strings.Builder
	for _, r := range path {
		if strings.ContainsRune(" \t\n*?[{`$\\%#'\"|!<", r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// baseRev: the commit dir's work forked from, else HEAD.
func baseRev(dir string) string {
	out, err := exec.Command("git", "-C", dir, "merge-base", "HEAD", "origin/HEAD").Output()
	if base := strings.TrimSpace(string(out)); err == nil && base != "" {
		return base
	}
	return "HEAD"
}

func dirExists(d string) bool { st, err := os.Stat(d); return err == nil && st.IsDir() }
