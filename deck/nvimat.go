package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"deck/agents"
	"deck/source"
	"deck/work"
)

// running: a neovim to run in deck's terminal: its command line, in Dir
// (none: a kitty window brought up, see kittyAt)
type running struct {
	Dir  string
	Line []string
	Open []string // what it opens, for one suspended there already (see nvimjob.go)
	PR   string   // the pull request (owner/repo#number) its worktree was taken for ("": none)
}

// nvimAt: nvim_at (deck's t, see openNvim): the neovim to run in a
// directory, in deck's own terminal. A pull request checked out nowhere
// (--pr, no directory): an agent slot's worktree at its head (--head, when
// known), its neovim holding the slot (see agent-hold); the one already
// held for it, if any. A file given (--file, relative to the directory, at
// --line): opened there; not in it (the work deleted it): --old-file at
// --old-line, its revision at the base, read-only. --git: fugitive's status
// instead (ctrl+s)
func nvimAt(args []string) (r running, err error) {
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
	open := nvimOpen{dir: dir, git: *git}
	open.pick(*file, *line, *oldFile, *oldLine)
	if hold {
		return running{Dir: dir, Line: open.held(*pr), Open: open.excmds(), PR: *pr}, nil
	}
	r = running{Dir: dir, Line: open.command(), Open: open.excmds()}
	if *git { // (over what it has, or where it's open already: as nvim's own ctrl+s)
		r.Open = []string{"below Git", "silent! normal ]/"}
	}
	return r, nil
}

// prWorktree: an agent slot's worktree, detached at pull request pr's
// head (in its repository's clone: the commit there already, else fetched
// as PRRefs/<number>, see work.Prefetch)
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

// nvimOpen: what neovim opens: in dir, a file (relative to it; "":
// none) at a line (0: its top); rev: the file's revision there (fugitive's
// rev:path, read-only; "": the file itself). git: fugitive's status alone, on
// its first file, as nvim's ctrl+s has it (see config/nvim/lua/plug/git.lua):
// ctrl+s there closing it, neovim over, back in deck
type nvimOpen struct {
	dir, file, rev string
	line           int
	git            bool
}

// pick: the file opened: file at line when it's in dir; else (the work
// deleted it) oldFile at oldLine, its revision at the base (see baseRev)
func (o *nvimOpen) pick(file string, line int, oldFile string, oldLine int) {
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

// held: command, neovim holding its slot for pull request pr meanwhile
// (deck agent hold, see agents.Hold)
func (o nvimOpen) held(pr string) []string {
	bin := cmp.Or(source.Bin(), "deck")
	line := []string{"fish", "-c", "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(bin) + "' agent hold $argv", "--",
		o.dir, pr, "--"}
	for _, c := range o.excmds() {
		line = append(line, "-c", c)
	}
	return line
}

// excmds: the Ex commands opening it (none: no file)
func (o nvimOpen) excmds() []string {
	switch {
	case o.git:
		return []string{"0Git", "silent! normal ]/"}
	case o.file == "":
		return nil
	case o.rev != "":
		cmds := []string{"Gedit " + vimEscape(o.rev+":"+o.file)}
		if o.line > 0 {
			cmds = append(cmds, strconv.Itoa(o.line))
		}
		return cmds
	case o.line > 0:
		return []string{"drop +" + strconv.Itoa(o.line) + " " + vimEscape(filepath.Join(o.dir, o.file))}
	}
	return []string{"drop " + vimEscape(filepath.Join(o.dir, o.file))}
}

// command: a new neovim's command line, opening it (through fish, for
// its PATH: its arguments $argv)
func (o nvimOpen) command() []string {
	line := []string{"fish", "-c", "nvim $argv", "--"}
	for _, c := range o.excmds() {
		line = append(line, "-c", c)
	}
	return line
}

// vimEscape: a path as an Ex command's argument (fnameescape's way)
func vimEscape(path string) string {
	var b strings.Builder
	for _, r := range path {
		if strings.ContainsRune(" \t\n*?[{`$\\%#'\"|!<", r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// baseRev: the commit dir's work forked from (as its Code tab diffs it,
// see work.Diff), else HEAD
func baseRev(dir string) string {
	out, err := exec.Command("git", "-C", dir, "merge-base", "HEAD", "origin/HEAD").Output()
	if base := strings.TrimSpace(string(out)); err == nil && base != "" {
		return base
	}
	return "HEAD"
}
