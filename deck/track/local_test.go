package track

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"deck/work"
)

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

// A worktree's changes: its files, their lines, its untracked ones' too
func TestCountChanges(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=x", "-c", "user.email=x@x"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	run("init", "-q")
	_ = os.WriteFile(filepath.Join(dir, "a"), []byte("one\ntwo\n"), 0o600)
	run("add", "a")
	run("commit", "-qm", "init")
	_ = os.WriteFile(filepath.Join(dir, "a"), []byte("one\ndeux\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "b"), []byte("new\nfile\n"), 0o600)
	into := map[string]*changes{}
	countChanges(context.Background(), []string{dir}, into, func(string) bool { return false })
	if c := into[dir]; c == nil || c.count != 2 || c.lines != (work.Changes{Added: 2, Changed: 1}) || c.at == 0 {
		t.Errorf("%+v", c)
	}
}
