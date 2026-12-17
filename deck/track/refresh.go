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

// refreshable: the trackers github-refresh reruns
var refreshable = map[string]bool{"merge-queue": true, "review-queue": true, "local-work": true}

// Refresh: github-refresh [--after <pid>] <tracker>…: GitHub's trackers
// rerun in the background once something changed what they track (a push,
// see config/git/hooks/pre-push; a page of GitHub's left, see
// config/awesome/github_refresh.lua). Returns at once: the trackers run
// detached, side by side, after <pid> exits when given (the push, which
// hasn't happened yet when its hook runs). Each tells the panel itself;
// their lock lets one refresh run at a time (see Lock)
//
// Its usage: deck help github-refresh (help/text/github-refresh.txt)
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // (its own session: outlives the caller)
	if err := cmd.Start(); err != nil {
		return 1
	}
	_ = cmd.Process.Release()
	return 0
}

// refreshDetached: Refresh's background part: the trackers run, side by
// side, once after (a pid, "": none) is over (bounded, should it hang)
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
