package source

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Time limits: a shell function's (the organization's people, the
// slowest, take up to 3 minutes), a tracker's (each GitHub batch a minute
// at most). Past it: killed, it and what it started, as a failure (hung:
// else its row, its refresh, held for ever)
var (
	shellLimit = 5 * time.Minute
	runLimit   = 10 * time.Minute
)

// limited: cmd made to run within limit, its context (its Err: why it
// stopped) and its cancel
func limited(name string, args []string, limit time.Duration) (*exec.Cmd, context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // its group, killed whole
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second // (its output's pipes, held by a child: given up on)
	return cmd, ctx, cancel
}

// Shell calls one of the shell libraries' functions (lib/github.sh,
// lib/sentry.sh, lib/linear.sh, lib/agents.sh, sourced with $assets set: some need it), returning what it
// printed. When it fails, the error says why: what it printed, else its
// stderr
func Shell(fn string, args ...string) (string, error) {
	script := `assets=$0; . "$assets/lib/github.sh"; . "$assets/lib/sentry.sh"; . "$assets/lib/linear.sh"; . "$assets/lib/agents.sh"; "$@"`
	cmd, ctx, cancel := limited("bash", append([]string{"-c", script, Scripts(), fn}, args...), shellLimit)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := strings.TrimRight(stdout.String(), "\n")
	if err == nil {
		return out, nil
	}
	why := strings.TrimSpace(out)
	if why == "" {
		why = strings.TrimSpace(stderr.String())
	}
	if why == "" {
		why = err.Error()
	}
	if ctx.Err() != nil {
		why = fn + " took over " + shellLimit.String() + ": stopped"
	}
	return out, errors.New(why)
}
