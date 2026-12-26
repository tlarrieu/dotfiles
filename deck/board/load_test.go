package board

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// A git stuck: given up on, what it last told kept
func TestGitStuck(t *testing.T) {
	home := t.TempDir()
	stub := func(body string) {
		if err := os.WriteFile(filepath.Join(home, "git"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(k, home)
	}
	t.Setenv("PATH", home+":/usr/bin:/bin")
	_ = os.WriteFile(filepath.Join(home, ".project"), []byte(home), 0o644)
	stub(`case "$*" in *toplevel*|*common*) echo /dir ;; *current*) echo topic ;; *) echo git@github.com:acme/api.git ;; esac`)

	l := &Loader{reads: map[string]read{}}
	l.Load("main")
	trees := worktrees([]string{home}, nil)
	if l.in.MainCheckout != "/dir" || l.in.MainBranch != "topic" || l.in.MainRepo != "acme/api" || trees[home] != (Worktree{"/dir", "topic"}) {
		t.Fatalf("%q %q %q %v", l.in.MainCheckout, l.in.MainBranch, l.in.MainRepo, trees)
	}

	was := gitLimit
	gitLimit = 200 * time.Millisecond
	defer func() { gitLimit = was }()
	stub("sleep 30")
	start := time.Now()
	l.Load("main")
	if l.in.MainCheckout != "/dir" || l.in.MainBranch != "topic" || l.in.MainRepo != "acme/api" {
		t.Errorf("stuck: %q %q %q", l.in.MainCheckout, l.in.MainBranch, l.in.MainRepo)
	}
	if got := worktrees([]string{home}, trees); !reflect.DeepEqual(got, trees) {
		t.Errorf("stuck: %v", got)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("given up on after %s", took)
	}

	stub("exit 1") // failing isn't stuck: it's no checkout any more
	l.Load("main")
	if got := worktrees([]string{home}, trees); l.in.MainCheckout != "" || len(got) != 0 {
		t.Errorf("failing: %q %v", l.in.MainCheckout, got)
	}
}
