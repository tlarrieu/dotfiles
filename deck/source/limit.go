package source

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// runLimit: how long a script (a tracker) runs at most, each GitHub batch
// a minute at most. Past it: killed, it and what it started, as a failure
// (hung: else its row, its refresh, held for ever)
var runLimit = 10 * time.Minute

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
