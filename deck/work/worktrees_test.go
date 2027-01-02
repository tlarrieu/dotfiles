package work

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWorktrees(t *testing.T) {
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	dir, bare := filepath.Join(tmp, "a clone"), filepath.Join(tmp, "bare.git")
	run(t, tmp, "init", "-q", "-b", "main", dir)
	run(t, dir, "-c", "user.name=a", "-c", "user.email=a@b.c", "commit", "-q", "--allow-empty", "-m", "first")
	run(t, dir, "worktree", "add", "-q", "-b", "fix/one", filepath.Join(tmp, "one"))
	run(t, dir, "worktree", "add", "-q", "--detach", filepath.Join(tmp, "two"))
	head := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	want := []Worktree{{Dir: dir, Head: head, Branch: "main"}, {Dir: filepath.Join(tmp, "one"), Head: head, Branch: "fix/one"},
		{Dir: filepath.Join(tmp, "two"), Head: head, Detached: true}}
	if got := Worktrees(context.Background(), dir); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	run(t, tmp, "clone", "-q", "--bare", dir, bare)
	if got := Worktrees(context.Background(), bare); !reflect.DeepEqual(got, []Worktree{{Dir: bare}}) {
		t.Errorf("bare: %+v", got)
	}
	if got := Worktrees(context.Background(), tmp); got != nil {
		t.Errorf("no repository: %+v", got)
	}
}
