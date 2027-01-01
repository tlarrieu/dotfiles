package main

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"
)

// suspendable: a program given deck's terminal, that ctrl+z suspends and
// run resumes, as a shell's job. In a process group of its own: ctrl+z stops
// the whole of it, not deck
type suspendable struct {
	cmd     *exec.Cmd
	resumed func() // called on its way back, beside it (nil: nothing to do)
}

// newSuspendable: line in dir, not started yet
func newSuspendable(dir string, line []string) suspendable {
	c := exec.Command(line[0], line[1:]...)
	c.Dir = dir
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return suspendable{cmd: c}
}

// run: s in the terminal, until it's suspended (true) or over (its status,
// if not 0)
func (s *suspendable) run() (stopped bool, err error) {
	tty := int(os.Stdin.Fd())
	if s.cmd.Process == nil {
		if err := s.cmd.Start(); err != nil {
			return false, err
		}
	} else if s.resumed != nil {
		go s.resumed()
	}
	pid := s.cmd.Process.Pid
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
			_ = s.cmd.Process.Release() // waited for here, not by it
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

func (s *suspendable) hangUp() {
	if p := s.cmd.Process; p != nil {
		_ = unix.Kill(-p.Pid, unix.SIGHUP)
		_ = unix.Kill(-p.Pid, unix.SIGCONT)
	}
}

// suspendRunner: runs one in the terminal give lends, done's message once it's
// suspended or over
func suspendRunner(give func(func() error) error) func(*suspendable, func(bool, error) tea.Msg) tea.Cmd {
	return func(s *suspendable, done func(bool, error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			var stopped bool
			var ran error
			back := give(func() error { stopped, ran = s.run(); return nil })
			return done(stopped, cmp.Or(ran, back))
		}
	}
}
