package track

import "testing"

// An agent worktree no slot names, beside the clone or in the temporary
// directory: idle, not looked into; one an agent holds, or anyone else's
// worktree: looked into
func TestIdleAgentWorktree(t *testing.T) {
	clone := "/home/ada/dev/app"
	held := map[string]bool{"/home/ada/dev/app-agents/app-2": true}
	for wt, want := range map[string]bool{
		"/home/ada/dev/app-agents/app-1": true,
		"/tmp/app-agents/app-6":          true,
		"/home/ada/dev/app-agents/app-2": false,
		"/home/ada/dev/app-review":       false,
		"/home/ada/dev/other-agents/x-1": false,
	} {
		if got := idleAgentWorktree(clone, wt, held); got != want {
			t.Errorf("%s: idle %v, want %v", wt, got, want)
		}
	}
}
