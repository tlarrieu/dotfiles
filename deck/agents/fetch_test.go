package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A clone of an origin holding a pull request's head (refs/pull/7/head),
// for fetchPull, hasCommit; its commit's id
func pullRepo(t *testing.T) (clone, id string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com",
			"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	origin, clone := filepath.Join(t.TempDir(), "origin"), filepath.Join(t.TempDir(), "clone")
	run(".", "init", "-q", "-b", "main", origin)
	run(origin, "commit", "-q", "--allow-empty", "-m", "base")
	run(".", "clone", "-q", origin, clone)
	run(origin, "commit", "-q", "--allow-empty", "-m", "the pull request's")
	id = run(origin, "rev-parse", "HEAD")
	run(origin, "update-ref", "refs/pull/7/head", id)
	return clone, id
}

// hasCommit: a full id the clone has; not one it lacks, nor a short or
// odd one
func TestHasCommit(t *testing.T) {
	clone, id := pullRepo(t)
	if hasCommit(clone, id) {
		t.Fatal("has the pull request's commit, not fetched yet")
	}
	head, _ := git(clone, "rev-parse", "HEAD")
	if !hasCommit(clone, head) {
		t.Errorf("lacks its own HEAD %s", head)
	}
	for _, bad := range []string{"", head[:7], "HEAD", head + "; rm -rf ~"} {
		if hasCommit(clone, bad) {
			t.Errorf("%q: a commit", bad)
		}
	}
}

// fetchPull: the pull request's head fetched into its ref, no trace left;
// failing, why (git's error), the traces kept and said where
func TestFetchPull(t *testing.T) {
	clone, id := pullRepo(t)
	if why := fetchPull(clone, "acme/api#7", "7", "refs/remotes/pull/7"); why != "" {
		t.Fatalf("not fetched: %s", why)
	}
	if got, _ := git(clone, "rev-parse", "refs/remotes/pull/7"); got != id {
		t.Errorf("its ref at %q, want %s", got, id)
	}
	if left, _ := os.ReadDir(fetchTraces()); len(left) != 0 {
		t.Errorf("traces left, fetched: %v", left)
	}
	why := fetchPull(clone, "acme/api#8", "8", "refs/remotes/pull/8")
	if !strings.Contains(why, "refs/pull/8/head") || !strings.Contains(why, "traces: "+filepath.Join(fetchTraces(), "acme_api_8-")) {
		t.Errorf("why: %q", why)
	}
	for _, kind := range []string{"git", "packets"} {
		if kept, _ := filepath.Glob(filepath.Join(fetchTraces(), "acme_api_8-*."+kind)); len(kept) != 1 {
			t.Errorf("its %s trace not kept: %v", kind, kept)
		}
	}
}
