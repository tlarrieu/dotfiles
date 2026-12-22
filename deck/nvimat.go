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
// (none: one open there already, brought up)
type running struct {
	Dir  string
	Line []string
}

// nvimAt: nvim_at (deck's t, see openNvim): neovim in a directory. One
// open in it (or below it), in any kitty: brought up. None: the one to
// run, in deck's own terminal. A pull request checked out nowhere (--pr,
// no directory): an agent slot's worktree at its head (--head, when known),
// its neovim holding the slot (see agent-hold); the one already held for
// it, if any. A file given (--file, relative to the directory, at --line):
// opened there (one running: over its socket, in its current window); not
// in it (the work deleted it): --old-file at --old-line, its revision at
// the base, read-only
func nvimAt(args []string) (r running, err error) {
	fs := flag.NewFlagSet("nvim_at", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pr, head := fs.String("pr", "", ""), fs.String("head", "", "")
	file, line := fs.String("file", "", ""), fs.Int("line", 0, "")
	oldFile, oldLine := fs.String("old-file", "", ""), fs.Int("old-line", 0, "")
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
	open := nvimOpen{dir: dir}
	open.pick(*file, *line, *oldFile, *oldLine)
	if hold {
		return running{dir, open.held(*pr)}, nil
	}
	for _, s := range kittySockets() {
		socket := "unix:" + s
		osWindows, ok := kittyLs(socket)
		if !ok {
			continue
		}
		if w, ok := nvimIn(osWindows, dir); ok && jumpToX(w.window) {
			open.send(w.pid)
			_ = exec.Command("kitty", "@", "--to", socket, "focus-window", "--match", fmt.Sprint("id:", w.id)).Run()
			return r, nil
		}
	}
	return running{dir, open.command()}, nil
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

// nvimWindow: a kitty window running neovim: its OS window (an X window
// id), its own id, neovim's pid
type nvimWindow struct {
	window  int64
	id, pid int
}

// nvimIn: the kitty window running neovim open in dir (or below it), of
// those OS windows, its OS window's active tab first; ok false: none. One
// deck runs in its own terminal too: where it runs, not its window
func nvimIn(osWindows []kittyOS, dir string) (best nvimWindow, ok bool) {
	in := func(cwd string) bool { return cwd == dir || strings.HasPrefix(cwd, dir+"/") }
	rank := 0
	for _, o := range osWindows {
		for _, t := range o.Tabs {
			for _, w := range t.Windows {
				for _, p := range w.Running {
					if len(p.Cmdline) == 0 || filepath.Base(p.Cmdline[0]) != "nvim" || !in(w.Cwd) && !in(p.Cwd) {
						continue
					}
					if r := 1 + b2i(t.Active); r > rank {
						best, rank = nvimWindow{o.Window, w.ID, p.Pid}, r
					}
					break
				}
			}
		}
	}
	return best, rank > 0
}

// nvimOpen: what neovim opens: in dir, a file (relative to it; "":
// none) at a line (0: its top); rev: the file's revision there (fugitive's
// rev:path, read-only; "": the file itself)
type nvimOpen struct {
	dir, file, rev string
	line           int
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

// send: it opened in the neovim of pid (or of its embedded server, a
// child of its), over its socket; nothing opened: none found
func (o nvimOpen) send(pid int) {
	cmds := o.excmds()
	socket := nvimSocket(pid)
	if len(cmds) == 0 || socket == "" {
		return
	}
	quoted := make([]string, len(cmds))
	for i, c := range cmds {
		quoted[i] = "'" + strings.ReplaceAll(c, "'", "''") + "'"
	}
	_ = exec.Command("nvim", "--server", socket, "--remote-expr", "execute(["+strings.Join(quoted, ", ")+"])").Run()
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

// nvimSocket: the socket neovim pid listens on, its default one
// ($XDG_RUNTIME_DIR/nvim.<pid>.0): its own, else one of its children's
// (the TUI's server, nvim --embed); "": none
func nvimSocket(pid int) string {
	run := cmp.Or(os.Getenv("XDG_RUNTIME_DIR"), os.TempDir())
	pids := []string{strconv.Itoa(pid)}
	if kids, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid)); err == nil {
		pids = append(pids, strings.Fields(string(kids))...)
	}
	for _, p := range pids {
		s := filepath.Join(run, "nvim."+p+".0")
		if info, err := os.Stat(s); err == nil && info.Mode()&os.ModeSocket != 0 {
			return s
		}
	}
	return ""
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
