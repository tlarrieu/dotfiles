package track

import (
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"

	"deck/source"
)

var refreshable = map[string]bool{"merge-queue": true, "review-queue": true, "local-work": true}

// Refresh: github-refresh [--after <pid>] <tracker>…. Returns at once, the
// trackers detached; --after: once <pid> exits (the push, which hasn't
// happened yet when its hook runs)
func Refresh(args []string, errs io.Writer) int {
	after := ""
	if len(args) > 0 && args[0] == "--after" {
		if len(args) > 1 {
			after = args[1]
			args = args[1:]
		}
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(errs, "Usage: github-refresh [--after <pid>] <tracker>…")
		return 2
	}
	for _, tracker := range args {
		if !refreshable[tracker] {
			fmt.Fprintln(errs, "github-refresh: unknown tracker "+tracker)
			return 2
		}
	}
	self := source.Bin()
	if self == "" {
		return 1
	}
	cmd := exec.Command(self, append([]string{"track", "github-refresh-detached", after}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own session: outlives the caller
	if err := cmd.Start(); err != nil {
		return 1
	}
	_ = cmd.Process.Release()
	return 0
}

// refreshDetached: after: a pid ("": none), waited for, but not forever
func refreshDetached(args []string) int {
	if len(args) == 0 {
		return 2
	}
	if pid, err := strconv.Atoi(args[0]); err == nil && args[0] != "" {
		for range 600 {
			if syscall.Kill(pid, 0) != nil {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	var wg sync.WaitGroup
	for _, tracker := range args[1:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if line := source.Command(tracker); line != nil {
				_ = exec.Command(line[0], line[1:]...).Run()
			}
		}()
	}
	wg.Wait()
	return 0
}
