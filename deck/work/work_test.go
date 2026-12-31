package work

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var authorEnv = []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com",
	"GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com"}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), authorEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// home: a clone in ~/dev (origin Own/Repo, refs of pull requests 1, 2, 3),
// one in ~/git, and a directory that isn't a clone.
func home(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for _, c := range []struct{ dir, origin string }{{"dev/repo", "git@github.com:Own/Repo.git"}, {"git/other", "https://github.com/me/other/"}} {
		dir := filepath.Join(h, c.dir)
		_ = os.MkdirAll(dir, 0o755)
		run(t, dir, "init", "-q", "-b", "main")
		run(t, dir, "remote", "add", "origin", c.origin)
		_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
		run(t, dir, "add", "a.txt")
		run(t, dir, "commit", "-q", "-m", "first")
		for _, n := range []string{"1", "2", "3"} {
			if c.dir == "git/other" && n != "1" {
				continue
			}
			run(t, dir, "update-ref", PRRefs+"/"+n, "HEAD")
		}
		run(t, dir, "update-ref", oldPRRefs+"/2/merge", "HEAD")
	}
	_ = os.MkdirAll(filepath.Join(h, "dev", "notes"), 0o755)
	return h
}

func refs(t *testing.T, dir string) string {
	return run(t, dir, "for-each-ref", "--format=%(refname)", PRRefs+"/", oldPRRefs+"/")
}

// Refs of pull requests not given (still open) are pruned; a clone is found
// by its origin, whatever its case.
func TestPruneAndClone(t *testing.T) {
	ctx := context.Background()
	h := home(t)
	got := PrunePRRefs(ctx, []string{"own/repo#2", "Me/Other#9"})
	if want := []string{oldPRRefs + "/2/merge", PRRefs + "/1", PRRefs + "/3", oldPRRefs + "/2/merge", PRRefs + "/1"}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("dropped %q, want %q", got, want)
	}
	if got, want := refs(t, h+"/dev/repo"), PRRefs+"/2\n"; got != want {
		t.Errorf("repo's refs %q, want %q", got, want)
	}
	if got, want := refs(t, h+"/git/other"), ""; got != want {
		t.Errorf("other's refs %q, want %q", got, want)
	}
	for repo, want := range map[string]string{"own/repo": h + "/dev/repo", "OWN/REPO": h + "/dev/repo",
		"me/other": h + "/git/other", "own/rep": "", "nobody/repo": ""} {
		got, err := Clone(ctx, repo)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q %v, want %q", repo, got, err, want)
		}
	}
}

// Lines counted as gitsigns counts them: changed, staged, untracked, before
// a first commit too.
func TestToDefault(t *testing.T) {
	h := home(t)
	dir, up := filepath.Join(h, "dev", "repo"), filepath.Join(h, "up")
	ctx := context.Background()
	run(t, h, "clone", "-q", dir, up)
	run(t, dir, "remote", "set-url", "origin", up)
	run(t, dir, "fetch", "-q", "origin")
	run(t, dir, "remote", "set-head", "origin", "main")
	commit := func(at, file string) {
		t.Helper()
		_ = os.WriteFile(filepath.Join(at, file), []byte(file+"\n"), 0o644)
		run(t, at, "add", file)
		run(t, at, "commit", "-q", "-m", file)
	}
	at := func(when, branch, behind string) {
		t.Helper()
		got, err := ToDefault(ctx, dir)
		if on := strings.TrimSpace(run(t, dir, "branch", "--show-current")); err != nil || got != behind || on != branch {
			t.Errorf("%s: on %s, behind %q, %v", when, on, got, err)
		}
	}
	head := func(d string) string { return run(t, d, "rev-parse", "main") }

	run(t, dir, "switch", "-qc", "wip")
	commit(up, "new")
	run(t, dir, "fetch", "-q", "origin")
	if c := CheckoutOf(ctx, dir); c != (Checkout{"wip", "main", 0, true}) {
		t.Errorf("%+v", c)
	}
	at("on another branch, behind", "main", "")
	if head(dir) != head(up) {
		t.Error("not up to origin's")
	}

	commit(up, "newer")
	run(t, dir, "fetch", "-q", "origin")
	was := head(dir)
	_ = os.WriteFile(filepath.Join(dir, "draft"), []byte("x"), 0o644)
	at("changed", "main", "uncommitted changes")
	run(t, dir, "add", "draft")
	run(t, dir, "commit", "-q", "-m", "mine")
	at("ahead too", "main", "commits not pushed")
	if run(t, dir, "rev-parse", "main^") != was {
		t.Error("my commit moved")
	}

	run(t, dir, "switch", "-q", "wip")
	_ = os.WriteFile(filepath.Join(dir, "draft"), []byte("y"), 0o644)
	if _, err := ToDefault(ctx, dir); err == nil || strings.TrimSpace(run(t, dir, "branch", "--show-current")) != "wip" {
		t.Errorf("changes on another branch: switched (%v)", err)
	}
	if c := CheckoutOf(ctx, h); c != (Checkout{}) {
		t.Errorf("no repository: %+v", c)
	}
}

func TestDeleteBranch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	entry := func(days int) string {
		return time.Now().AddDate(0, 0, -days).Format(time.DateTime) + "\t/c/api\told\tabc\n"
	}
	_ = os.MkdirAll(filepath.Dir(DeletedFile()), 0o755)
	_ = os.WriteFile(DeletedFile(), []byte(entry(40)+entry(31)+entry(20)), 0o644)
	dir, ctx := filepath.Join(home(t), "dev", "repo"), context.Background()
	tip := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	run(t, dir, "branch", "backup")
	if err := DeleteBranch(ctx, dir, "backup", strings.Repeat("0", 40)); err == nil || !strings.Contains(err.Error(), "moved") {
		t.Errorf("moved: %v", err)
	}
	if err := DeleteBranch(ctx, dir, "main", tip); err == nil {
		t.Error("checked out: deleted")
	}
	if run(t, dir, "branch", "--list", "backup") == "" {
		t.Fatal("deleted all the same")
	}
	if err := DeleteBranch(ctx, dir, "backup", tip); err != nil || run(t, dir, "branch", "--list", "backup") != "" {
		t.Errorf("not deleted: %v", err)
	}
	if log, _ := os.ReadFile(DeletedFile()); strings.Count(string(log), "\n") != 2 || !strings.HasPrefix(string(log), entry(20)[:10]) || !strings.HasSuffix(string(log), "\t"+dir+"\tbackup\t"+tip+"\n") {
		t.Errorf("logged: %q", log)
	}
}

func TestUncommitted(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		run(t, dir, args...)
	}
	write := func(f, text string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		_ = os.WriteFile(filepath.Join(dir, f), []byte(text), 0o600)
	}
	want := func(what string, c Changes) {
		t.Helper()
		if got, err := Uncommitted(context.Background(), dir); got != c || err != nil {
			t.Errorf("%s: %+v, want %+v (%v)", what, got, c, err)
		}
	}
	git("init", "-q")
	write("a", "1\n2\n3\n4\n5\n6\n")
	write("b", "one\n")
	git("add", "a")
	want("no commit yet", Changes{Files: 2, Added: 7})
	git("add", "b")
	git("commit", "-qm", "init")
	want("clean", Changes{})
	write("a", "1\ntwo\nand\n3\n4\n6\n")
	want("changed", Changes{Files: 1, Added: 1, Changed: 1, Removed: 1})
	git("add", "a")
	want("staged", Changes{Files: 1, Added: 1, Changed: 1, Removed: 1})
	git("commit", "-qm", "more")
	write("new/c", "@@ -1 +1 @@\nx")
	write("new/d", "bin\x00\n")
	want("untracked", Changes{Files: 1, Added: 2})
	git("branch", "pushed", "HEAD~1")
	git("branch", "-q", "--set-upstream-to=pushed")
	want("ahead, untracked", Changes{Files: 1, Added: 2, Ahead: 1})
	git("add", "new")
	git("commit", "-qm", "last")
	want("ahead, clean", Changes{Ahead: 2})
	if _, err := Uncommitted(context.Background(), t.TempDir()); err == nil {
		t.Error("no repository: no error")
	}
}
