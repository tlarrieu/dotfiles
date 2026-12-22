package agentd

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"deck/agentd/wire"
)

// A shell command of mine (deck's !, as Claude Code's): run where an agent
// is, in its environment; told it, with what it printed, as a note: no
// turn for it. At work: once its turn's over

// shellMost: how much of what a command prints an agent's told
const shellMost = 30000

// shell: line run for it; once it's over: told
func (a *agent) shell(line string) error {
	if strings.TrimSpace(line) == "" {
		return errors.New("no command")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.over || a.stopping {
		return errors.New("it's gone")
	}
	env := a.kept.Env
	if len(env) == 0 {
		env = os.Environ()
	}
	env = append(environment(env), a.kept.Own...)
	shell := "bash"
	for _, e := range env { // (as Claude's: mine, one of those it knows)
		if s, ok := strings.CutPrefix(e, "SHELL="); ok && slices.Contains([]string{"bash", "zsh"}, filepath.Base(s)) {
			shell = s
		}
	}
	program, err := find(shell, env)
	if err != nil {
		return err
	}
	cmd := exec.Command(program, "-c", line)
	cmd.Dir, cmd.Env = a.info.Dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second // (what it leaves running may hold its output open)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Start(); err != nil {
		return err
	}
	a.shells[cmd] = true
	go func() {
		err := cmd.Wait()
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.shells, cmd)
		if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
			fmt.Fprintf(&errs, "\n(%s)", err)
		}
		note := fmt.Sprintf("<bash-input>%s</bash-input>\n<bash-stdout>%s</bash-stdout><bash-stderr>%s</bash-stderr>",
			line, most(out.String()), most(errs.String()))
		if a.info.State == "running" || a.info.State == "attention" {
			a.notes = append(a.notes, note)
			return
		}
		_ = a.write(a.adapter.note(note))
	}()
	return nil
}

// most: s, its middle left out past shellMost
func most(s string) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	r := []rune(s)
	if len(r) <= shellMost {
		return s
	}
	return string(r[:shellMost/2]) + fmt.Sprintf("\n… (%d characters left out)\n", len(r)-shellMost) + string(r[len(r)-shellMost/2:])
}

// killShells: my commands running ended (a.mu held)
func (a *agent) killShells() {
	for c := range a.shells {
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
	}
}

// can: what it can be told
func (a *agent) can() *wire.Options {
	a.mu.Lock()
	defer a.mu.Unlock()
	o := a.options
	slices.SortStableFunc(o.Commands, func(x, y wire.Choice) int { return cmp.Compare(x.Value, y.Value) })
	return &o
}
