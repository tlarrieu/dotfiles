package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/agentd/wire"
	"deck/agents"
	"deck/source"
)

// Harnesses update as their agents run: claude's versions are a binary
// each, ~/.local/bin/claude a link to the last one. An agent stays on the
// one it was started with until it's restarted (deck: R), its session
// resumed. Claude updates itself in a terminal alone, never headless
// (claude -p): the daemon has it do so (see updates)

// versioned: a binary's name that is its version
var versioned = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)

// versions: the version process pid runs, and the one program, its
// harness's, is now; ok false: one isn't told by its binary's name
// (installed some other way, say)
func versions(pid int, program string) (runs, installed string, ok bool) {
	exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return "", "", false
	}
	file, err := filepath.EvalSymlinks(program)
	if err != nil {
		return "", "", false
	}
	runs, installed = filepath.Base(strings.TrimSuffix(exe, " (deleted)")), filepath.Base(file)
	return runs, installed, versioned.MatchString(runs) && versioned.MatchString(installed)
}

// version: the one it runs, and the one restarting it would have it on,
// another ("": the same), into info (a.mu held)
func (a *agent) version(info *Info) {
	env := a.kept.Env
	if len(env) == 0 {
		env = os.Environ()
	}
	program, err := find(a.adapter.program(), env)
	if err != nil || a.over {
		return
	}
	if runs, installed, ok := versions(a.proc.Pid, program); ok {
		info.Version = runs
		if installed != runs {
			info.Installed = installed
		}
	}
}

// retire: its process told to end, for its session to be resumed by
// another: what that takes. Refused where something would be lost: at
// work, being told something, running something behind it
func (a *agent) retire() (k wire.Kept, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.over || a.stopping:
		return k, errors.New("it's gone")
	case a.info.State == "running" || a.info.State == "attention":
		return k, errors.New("it's in the middle of a turn")
	case a.unwritten.Load() > 0 || len(a.shells) > 0:
		return k, errors.New("it's being told something, or runs a shell command of mine")
	}
	if _, err := agents.HarnessDo(a.info.Harness, "busy", strconv.Itoa(a.proc.Pid)); err == nil {
		return k, errors.New("it runs something in the background")
	}
	a.leaving, a.stopping, a.kept.Busy = true, true, false
	a.keep()
	_ = a.proc.Signal(syscall.SIGTERM)
	return a.kept, nil
}

// restart: agent id's process ended, its session resumed by a new one, on
// its harness as it's installed now: as it was, on its model, mode, effort
func (d *daemon) restart(id string) (*agent, error) {
	a, err := d.agent(id)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	busy := d.closing || d.resuming[id]
	if !busy {
		d.resuming[id] = true
		d.starts.Add(1)
	}
	d.mu.Unlock()
	if busy {
		return nil, errors.New("it's being restarted already")
	}
	defer d.starts.Done()
	defer func() { d.mu.Lock(); delete(d.resuming, id); d.mu.Unlock() }()
	k, err := a.retire()
	if err != nil {
		return nil, err
	}
	a.stop()
	if err := d.bring(k); err != nil {
		wire.Forget(id)
		return nil, fmt.Errorf("stopped, but not resumed: %w (its session: %s, in %s)", err, k.Session, k.Dir)
	}
	return d.agent(id)
}

const (
	updateEvery = 3 * time.Hour
	updateCheck = 10 * time.Minute // (how often whether it's time is looked at: it's kept across daemons)
	updateWait  = 10 * time.Minute
)

// updates: claude updated every updateEvery, as long as the daemon runs
func updates() {
	for {
		if err := update(); err != nil {
			fmt.Fprintln(os.Stderr, "claude not updated: "+err.Error())
		}
		time.Sleep(updateCheck)
	}
}

// update: claude told to update, if it's time, it's installed, and I let it
func update() error {
	stamp := filepath.Join(source.StateHome(), "deck", "claude-updated")
	if info, err := os.Stat(stamp); err == nil && time.Since(info.ModTime()) < updateEvery {
		return nil
	}
	program, err := find("claude", os.Environ())
	if err != nil || updatesOff() {
		return nil
	}
	// (before it's run: one failing isn't tried again at once)
	if err := os.MkdirAll(filepath.Dir(stamp), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(stamp, nil, 0o644); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "update")
	cmd.Env = environment(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// updatesOff: whether I told claude not to update itself, in the daemon's
// environment or my settings'
func updatesOff() bool {
	const name = "DISABLE_AUTOUPDATER"
	if os.Getenv(name) != "" {
		return true
	}
	home, _ := os.UserHomeDir()
	for _, file := range []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(source.ConfigHome(), "claude", "settings.json")} {
		var s struct{ Env map[string]any }
		if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &s) == nil && s.Env[name] != nil {
			return true
		}
	}
	return false
}
