package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"deck/agents"
	"deck/source"
	"deck/work"
)

// nvimAt: deck nvim-at (see deck help nvim-at): neovim in dir, a kitty
// window's, never deck's terminal (T, see openNvim). An agent on it
// (--agent): the neovim of its kitty OS window open in dir, else a tab
// of it made, running one. None: a neovim open in dir (or below it), in
// any kitty, else a kitty window of its own running one. A pull request
// checked out nowhere (--pr, no dir): an agent slot's worktree at its
// head, its neovim holding the slot (see agent-hold); the one already
// held for it, if any. A file given (--file, at --line): opened there
// (one running: over its socket, in its current window); not in dir (the
// work deleted it): --old-file at --old-line, its revision at the base,
// read-only. Failures told (notify-send: nobody reads its output)
func nvimAt(args []string, errs io.Writer) int {
	fs := flag.NewFlagSet("nvim-at", flag.ContinueOnError)
	fs.SetOutput(errs)
	session := fs.String("agent", "", "the agent on it: its kitty window's neovim")
	pr := fs.String("pr", "", "a pull request checked out nowhere (<owner/repo>#<number>), no <dir>")
	head := fs.String("head", "", "with --pr: its head commit, if known")
	file := fs.String("file", "", "a file to open, relative to <dir>")
	line := fs.Int("line", 0, "the file's line")
	oldFile := fs.String("old-file", "", "the file's old path, opened at the base when the file isn't in <dir>")
	oldLine := fs.Int("old-line", 0, "the old file's line")
	usage := "usage: deck nvim-at [--agent <session>] [--file <path> [--line <n>]] [--old-file <path> [--old-line <n>]] <dir>\n" +
		"       deck nvim-at --pr <owner/repo>#<number> [--head <commit>] [--file …]"
	if fs.Parse(args) != nil || fs.NArg() != 1 && *pr == "" || fs.NArg() > 1 {
		fmt.Fprintln(errs, usage)
		return 2
	}
	fail := func(why string) int {
		fmt.Fprintln(errs, "nvim-at: "+why)
		_ = exec.Command("notify-send", "--app-name=deck", "deck", "No neovim: "+why).Run()
		return 1
	}
	dir := strings.TrimSuffix(fs.Arg(0), "/")
	hold := false
	if *pr != "" && dir == "" {
		if dir = agents.HeldFor(*pr); dir == "" {
			wt, err := prWorktree(*pr, *head)
			if err != nil {
				return fail(err.Error())
			}
			dir, hold = wt, true
		}
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fail("no such directory: " + dir)
	}
	open := nvimOpen{dir: dir}
	open.pick(*file, *line, *oldFile, *oldLine)
	if hold {
		return newKitty(append([]string{"--directory", dir}, open.held(*pr)...), fail)
	}
	if *session != "" {
		if code, done := nvimOfAgent(*session, open); done {
			return code
		}
	}
	for _, s := range kittySockets() {
		socket := "unix:" + s
		osWindows, ok := kittyLs(socket)
		if !ok {
			continue
		}
		if w, ok := nvimIn(osWindows, dir, nil); ok {
			open.send(w.pid)
			if jumpToX(w.window) {
				_ = exec.Command("kitty", "@", "--to", socket, "focus-window", "--match", fmt.Sprint("id:", w.id)).Run()
			}
			return 0
		}
	}
	return newKitty(append([]string{"--directory", dir}, open.command()...), fail)
}

// newKitty: a kitty window of its own, args its arguments, detached
func newKitty(args []string, fail func(string) int) int {
	cmd := exec.Command("kitty", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fail(err.Error())
	}
	_ = cmd.Process.Release()
	return 0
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

// nvimOfAgent: open in agent session's kitty OS window: its neovim in
// open.dir, else a tab of it made, running one (done false: its terminal
// unknown, a neovim elsewhere then)
func nvimOfAgent(session string, open nvimOpen) (code int, done bool) {
	socket, id, err := agents.Terminal(session)
	if err != nil {
		return 0, false
	}
	osWindows, ok := kittyLs(socket)
	if !ok {
		return 0, false
	}
	agentID, _ := strconv.Atoi(id)
	if agents.Jump(session) != 0 { // (its X window up, the other agents' sent back)
		return 1, true
	}
	if w, ok := nvimIn(osWindows, open.dir, &agentID); ok {
		open.send(w.pid)
		_ = exec.Command("kitty", "@", "--to", socket, "focus-window", "--match", fmt.Sprint("id:", w.id)).Run()
		return 0, true
	}
	launch := append([]string{"@", "--to", socket, "launch", "--type=tab", "--match", "window_id:" + id, "--cwd", open.dir},
		open.command()...)
	if out, err := exec.Command("kitty", launch...).CombinedOutput(); err != nil {
		fmt.Fprintln(os.Stderr, "nvim-at: no tab beside the agent:", strings.TrimSpace(string(out)))
		return 1, true
	}
	return 0, true
}

// nvimWindow: a kitty window running neovim: its OS window (an X window
// id), its own id, neovim's pid
type nvimWindow struct {
	window  int64
	id, pid int
}

// nvimIn: the kitty window running neovim open in dir (or below it), of
// those OS windows (beside: only the one holding that kitty window, an
// agent's), its OS window's active tab first; ok false: none
func nvimIn(osWindows []kittyOS, dir string, beside *int) (best nvimWindow, ok bool) {
	rank := 0
	for _, o := range osWindows {
		if beside != nil && !holds(o, *beside) {
			continue
		}
		for _, t := range o.Tabs {
			for _, w := range t.Windows {
				if w.Cwd != dir && !strings.HasPrefix(w.Cwd, dir+"/") {
					continue
				}
				for _, p := range w.Running {
					if len(p.Cmdline) == 0 || filepath.Base(p.Cmdline[0]) != "nvim" {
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

// holds: whether OS window o holds kitty window id
func holds(o kittyOS, id int) bool {
	for _, t := range o.Tabs {
		for _, w := range t.Windows {
			if w.ID == id {
				return true
			}
		}
	}
	return false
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
