package agents

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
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
	lock, err := os.OpenFile(filepath.Join(gitDir, "agent-setup.lock"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 1
	}
	defer lock.Close()
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	_ = os.Remove(filepath.Join(gitDir, "agent-setup.pending"))
	spawnMark("setup")
	logFile := filepath.Join(gitDir, "agent-setup.log")
	log, err := os.Create(logFile)
	if err != nil {
		return 1
	}
	defer log.Close()
	cmd := exec.Command(hook, primary)
	cmd.Stdout, cmd.Stderr = log, log
	err = cmd.Run()
	spawnMark("setup-done")
	if err != nil {
		dir, _ := os.Getwd()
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
