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

// A worktree's setup (its repository's agent-setup hook) runs beside its
// agent, not before it: the agent starts at once, the setup meanwhile.
// agent-spawn writes <git dir>/agent-setup.pending, then the agent's shell
// runs Setup in the background (DECK_SETUP: that git dir, exported); it
// takes <git dir>/agent-setup.lock, removes .pending, runs the hook and
// lets go. The agent's shell commands wait for it (see SetupWait: a
// PreToolUse hook, on Bash), and agent-sweep leaves a worktree being set
// up be (see settingUp)

// setupPendingFor: how long a .pending file is waited for, its setup never
// started (its shell gone before)
const setupPendingFor = 30 * time.Second

// setupHook: the setup hook of the repository checked out at primary:
// ~/.config/deck/agent-setup/<repository> (by its origin's name, else its
// checkout's); executable or not
func setupHook(primary string) string {
	origin, _ := git(primary, "remote", "get-url", "origin")
	hooks := filepath.Join(source.ConfigHome(), "deck", "agent-setup")
	hook := filepath.Join(hooks, strings.TrimSuffix(filepath.Base(orElse(origin, primary)), ".git"))
	if !executable(hook) {
		hook = filepath.Join(hooks, filepath.Base(primary))
	}
	return hook
}

// runSetup: hook run in dir (env added), holding gitDir's setup lock, its
// output in <git dir>/agent-setup.log (its path, the error); done, told by
// <git dir>/agent-setup.done (gone while it runs, kept by a failure)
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

// setupFor: the hook a worktree's setup runs: a reused one, set up
// before (agent-setup.done in its git dir, see runSetup), its hook's
// refresh (<hook>.refresh: what a new commit needs, the rest there
// already) if there's one; else the full hook (see setupHook)
func setupFor(primary, gitDir string, reused bool) string {
	hook := setupHook(primary)
	refresh := hook + ".refresh"
	if _, err := os.Stat(filepath.Join(gitDir, "agent-setup.done")); reused && err == nil && executable(refresh) {
		return refresh
	}
	return hook
}

// Setup: deck agent setup <git dir> <hook> <primary checkout>: the hook run
// in the worktree (the current directory), holding its lock; its output in
// <git dir>/agent-setup.log; failing, told in a notification. Its agent's
// window closing doesn't stop it
func Setup(args []string) int {
	if len(args) < 3 {
		return 2
	}
	gitDir, hook, primary := args[0], args[1], args[2]
	signal.Ignore(syscall.SIGHUP)
	dir, _ := os.Getwd()
	logFile, err := runSetup(gitDir, hook, primary, dir)
	settle(dir) // (its index settled for the next reuse's check, see unchanged)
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

// SetupWait: deck agent setup-wait: while the worktree of $DECK_SETUP (its
// git dir) is being set up (see Setup), waiting for it: a shell command of
// its agent's runs once it's done (a PreToolUse hook's)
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
