package agents

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"deck/source"
)

// A worktree's setup runs beside its agent, not before it: the agent starts
// at once. agent-spawn writes <git dir>/agent-setup.pending; the agent's
// shell runs Setup in the background (DECK_SETUP: that git dir). Setup takes
// <git dir>/agent-setup.lock, removes .pending, runs the hook and lets go.
// The agent's shell commands wait for it, and agent-sweep leaves a worktree
// being set up be.

// setupPendingFor: how long a .pending file is waited for, when its setup
// never started (its shell gone before)
const setupPendingFor = 30 * time.Second

// setupHook: the hook of the repository checked out at primary, by its
// origin's name, else its checkout's:
// ~/.config/deck/agent-setup/<repository>; executable or not
func setupHook(primary string) string {
	origin, _ := git(primary, "remote", "get-url", "origin")
	hooks := filepath.Join(source.ConfigHome(), "deck", "agent-setup")
	hook := filepath.Join(hooks, strings.TrimSuffix(filepath.Base(orElse(origin, primary)), ".git"))
	if !executable(hook) {
		hook = filepath.Join(hooks, filepath.Base(primary))
	}
	return hook
}

// runSetup: the hook run in dir, holding gitDir's setup lock; its output in
// <git dir>/agent-setup.log (its path, the error). Done is told by <git
// dir>/agent-setup.done: gone while it runs, kept by a failure.
func runSetup(gitDir, hook, primary, dir string, env ...string) (string, error) {
	lock, err := os.OpenFile(filepath.Join(gitDir, "agent-setup.lock"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	_ = os.Remove(filepath.Join(gitDir, "agent-setup.pending"))
	done := filepath.Join(gitDir, "agent-setup.done")
	_ = os.Remove(done)
	spawnMark("setup")
	logFile := filepath.Join(gitDir, "agent-setup.log")
	log, err := os.Create(logFile)
	if err != nil {
		return logFile, err
	}
	defer log.Close()
	cmd := exec.Command(hook, primary)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		return logFile, err
	}
	_ = os.WriteFile(done, nil, 0o644)
	return logFile, nil
}

// setupFor: the hook a worktree's setup runs: for a reused one, set up
// before (agent-setup.done in its git dir), its <hook>.refresh if there is
// one (what a new commit needs; the rest there already); else the full hook.
func setupFor(primary, gitDir string, reused bool) string {
	hook := setupHook(primary)
	refresh := hook + ".refresh"
	if _, err := os.Stat(filepath.Join(gitDir, "agent-setup.done")); reused && err == nil && executable(refresh) {
		return refresh
	}
	return hook
}

// Setup: the hook run in the worktree (the current directory), holding its
// lock; its output in <git dir>/agent-setup.log; failing, told in a
// notification. Its agent's window closing doesn't stop it.
func Setup(args []string) int {
	if len(args) < 3 {
		return 2
	}
	gitDir, hook, primary := args[0], args[1], args[2]
	signal.Ignore(syscall.SIGHUP)
	dir, _ := os.Getwd()
	logFile, err := runSetup(gitDir, hook, primary, dir)
	settle(dir) // its index settled for the next reuse's check
	if logFile == "" {
		return 1
	}
	spawnMark("setup-done")
	if err != nil {
		spawnNotify("failed", "Worktree setup failed in "+filepath.Base(dir)+": its agent carries on without it (see "+home(logFile)+")")
		return 1
	}
	return 0
}

// SetupWait: while the worktree of $DECK_SETUP is being set up, waits for
// it: a shell command of its agent's runs once it's done (a PreToolUse
// hook's)
func SetupWait() int {
	gitDir := os.Getenv("DECK_SETUP")
	if gitDir == "" {
		return 0
	}
	start := time.Now()
	for pending := filepath.Join(gitDir, "agent-setup.pending"); time.Since(start) < setupPendingFor; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(pending); err != nil {
			break
		}
	}
	if lock, err := os.Open(filepath.Join(gitDir, "agent-setup.lock")); err == nil {
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_SH)
		lock.Close()
	}
	if time.Since(start) > 500*time.Millisecond {
		spawnMark("setup-waited")
	}
	return 0
}
