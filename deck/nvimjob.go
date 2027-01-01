package main

import (
	"cmp"
	"context"
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"
)

// A neovim suspended (ctrl+z in it) is kept as a shell's job: t goes back to
// it, ctrl+s shows fugitive's status over what it had; ctrl+, to the settings'
// own. Deck quitting: they go too, once told (my nvim keeps no swap file:
// what's unsaved is lost)

// nvimJob: a neovim of deck's, in a process group of its own: ctrl+z stops
// the whole of it (fish, deck agent hold, neovim: not deck)
type nvimJob struct {
	dir  string
	pr   string // the pull request its worktree was taken for
	cmd  *exec.Cmd
	sock string   // its server's, to tell it what to open ("": none)
	open []string // the Ex commands it's told on its way back

	settings bool // on deck's settings (ctrl+,): no row's, dir ""
}

// where: what it's told as, and the key back to it
func (j *nvimJob) where() (name, key string) {
	if j.settings {
		return "deck's settings", "ctrl+,"
	}
	return filepath.Base(j.dir), "t there"
}

// newJob: r's neovim, not started yet, listening on a socket of its own
func newJob(r running) *nvimJob {
	j := &nvimJob{dir: r.Dir, pr: r.PR}
	line := r.Line
	if run := os.Getenv("XDG_RUNTIME_DIR"); run != "" {
		j.sock = filepath.Join(run, fmt.Sprintf("deck-nvim-%d-%d", os.Getpid(), time.Now().UnixNano()))
		line = append(line[:len(line):len(line)], "--listen", j.sock) // its arguments last, held or not
	}
	j.cmd = exec.Command(line[0], line[1:]...)
	j.cmd.Dir = r.Dir
	j.cmd.Stdin, j.cmd.Stdout, j.cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	j.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return j
}

// run: j in the terminal, until it's suspended (true) or over (its status,
// if not 0)
func (j *nvimJob) run() (stopped bool, err error) {
	tty := int(os.Stdin.Fd())
	if j.cmd.Process == nil {
		if err := j.cmd.Start(); err != nil {
			return false, err
		}
	} else {
		go j.tell()
	}
	pid := j.cmd.Process.Pid
	defer func() { _ = foreground(tty, unix.Getpgrp()) }()
	front := func() {
		_ = foreground(tty, pid)
		// (started: it may have asked for the terminal before it had it;
		// stopped for that)
		_ = unix.Kill(-pid, unix.SIGCONT)
		_ = unix.Kill(-pid, unix.SIGWINCH) // resized meanwhile, maybe
	}
	front()
	for {
		var ws unix.WaitStatus
		_, err := unix.Wait4(pid, &ws, unix.WUNTRACED, nil)
		switch {
		case err == unix.EINTR:
		case err != nil:
			return false, err
		case ws.Stopped() && (ws.StopSignal() == unix.SIGTTIN || ws.StopSignal() == unix.SIGTTOU):
			front()
		case ws.Stopped():
			return true, nil
		default:
			_ = j.cmd.Process.Release() // waited for here, not by it
			switch {
			case ws.Signaled():
				return false, fmt.Errorf("signal: %v", ws.Signal())
			case ws.ExitStatus() != 0:
				return false, fmt.Errorf("exit status %d", ws.ExitStatus())
			}
			return false, nil
		}
	}
}

// foreground: the terminal to process group pgrp. SIGTTOU held off on this
// thread alone (not ignored: what deck starts would inherit it), or it would
// stop deck, asking from the background
func foreground(tty, pgrp int) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var hold, was unix.Sigset_t
	hold.Val[0] = 1 << (uint(unix.SIGTTOU) - 1)
	if err := unix.PthreadSigmask(unix.SIG_BLOCK, &hold, &was); err != nil {
		return err
	}
	defer func() { _ = unix.PthreadSigmask(unix.SIG_SETMASK, &was, nil) }()
	return unix.IoctlSetPointerInt(tty, unix.TIOCSPGRP, pgrp)
}

// tell: its server told what to open, the files an agent wrote meanwhile
// read anew first. Nothing answering (a prompt up): left as it is
func (j *nvimJob) tell() {
	if j.sock == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "nvim", "--server", j.sock, "--remote-expr", vimExecute(append([]string{"silent! checktime"}, j.open...))).Run()
}

func vimExecute(cmds []string) string {
	quoted := make([]string, len(cmds))
	for i, c := range cmds {
		quoted[i] = "'" + strings.ReplaceAll(c, "'", "''") + "'"
	}
	return "execute([" + strings.Join(quoted, ",") + "])"
}

func (j *nvimJob) hangUp() {
	if p := j.cmd.Process; p != nil {
		_ = unix.Kill(-p.Pid, unix.SIGHUP)
		_ = unix.Kill(-p.Pid, unix.SIGCONT)
	}
}

type nvimStopped struct{ job *nvimJob }

// suspendedIn: the neovim suspended in dir (nil: none)
func (m *model) suspendedIn(dir string) *nvimJob {
	for _, j := range m.nvims {
		if !j.settings && j.dir == dir {
			return j
		}
	}
	return nil
}

// suspendedOn: the neovim that t and ctrl+s on r go back to, one a row: its
// checkout or pull request's worktree. The last one suspended (nil: none)
func (m *model) suspendedOn(r *board.Row) *nvimJob {
	if r == nil || len(m.nvims) == 0 {
		return nil
	}
	dirs, pr := []string{m.checkoutOf(r)}, ""
	if dir := nvimDir(r); dirExists(dir) {
		dirs = append(dirs, dir)
	} else if p := detailRow(r); r.Issue == nil && r.Ticket == nil && p != nil && prRow(p) {
		pr = prName(p)
	}
	for _, j := range slices.Backward(m.nvims) {
		if j.settings { // (a row checked out nowhere: dir "" too)
			continue
		}
		if slices.Contains(dirs, j.dir) || pr != "" && j.pr == pr {
			return j
		}
	}
	return nil
}

func (m *model) runJob(j *nvimJob) tea.Cmd {
	var left []*nvimJob
	for _, o := range m.nvims {
		if o != j {
			left = append(left, o)
		}
	}
	m.nvims = left
	m.nvimUp, m.nvimSince, m.title = true, time.Now(), nvimTitle
	return tea.Sequence(tea.SetWindowTitle(nvimTitle), m.job(j, func(stopped bool, err error) tea.Msg {
		if stopped {
			return nvimStopped{j}
		}
		return nvimOver{err}
	}))
}

func (m *model) gotNvimStopped(msg nvimStopped) tea.Cmd {
	cmd := m.gotNvimOver(nvimOver{})
	msg.job.open = nil
	m.nvims = append(m.nvims, msg.job)
	name, key := msg.job.where()
	m.say("Neovim suspended in %s · %s: back to it", name, key)
	return cmd
}

// quit: q: what it would lose, told first, quit on the next one
func (m *model) quit() tea.Cmd {
	m.saveUnsent()
	lost := m.unsaved()
	if len(lost) == 0 || time.Now().Before(m.quitBy) {
		return tea.Quit
	}
	m.warn("Quitting may lose: %s · q again: quit", strings.Join(lost, ", "))
	m.quitBy = m.noteUntil
	return nil
}

// unsaved: what's in memory alone, and what's being sent
func (m *model) unsaved() []string {
	var lost []string
	if len(m.nvims) > 0 {
		var dirs []string
		for _, j := range m.nvims {
			name, _ := j.where()
			dirs = append(dirs, name)
		}
		lost = append(lost, "neovim suspended in "+strings.Join(dirs, ", "))
	}
	drafts, notes, sending := m.unsentLost(), 0, 0
	for _, l := range m.workNotes {
		notes += count(l, func(n *workNote) bool { return !n.sent })
	}
	for _, n := range m.syncing {
		sending += n
	}
	for _, c := range []struct {
		n    int
		what string
	}{{drafts, "unsent draft"}, {notes, "unsent note"}, {sending, "change"}} {
		if c.n > 0 {
			lost = append(lost, ui.Plural(c.n, c.what))
		}
	}
	if sending > 0 {
		lost[len(lost)-1] += " under way"
	}
	return lost
}

// jobsMark: the neovims suspended, on the bottom line ("": none)
func (m *model) jobsMark() string {
	switch n := len(m.nvims); n {
	case 0:
		return ""
	case 1:
		return theme.Green.Render(glyphs.Nvim)
	default:
		return theme.Green.Render(glyphs.Nvim + " " + itoa(n))
	}
}

// jobRunner: what m.job is: j in deck's terminal, done's message once it's
// suspended or over
func jobRunner(give func(func() error) error) func(*nvimJob, func(bool, error) tea.Msg) tea.Cmd {
	return func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			var stopped bool
			var ran error
			back := give(func() error { stopped, ran = j.run(); return nil })
			return done(stopped, cmp.Or(ran, back))
		}
	}
}
