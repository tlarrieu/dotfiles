package work

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// run: a command in dir, its output (failing the test when it fails)
func run(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v %s", name, args, err, out)
	}
	return string(out)
}

// home: a home of its own, a clone in ~/dev (origin: Own/Repo on GitHub,
// a commit, refs of pull requests 1, 2 and 3 kept), one in ~/git (another
// origin, ref 1), a directory not a clone
func home(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	env := []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com",
		"GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com"}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	for _, c := range []struct{ dir, origin string }{{"dev/repo", "git@github.com:Own/Repo.git"}, {"git/other", "https://github.com/me/other/"}} {
		dir := filepath.Join(h, c.dir)
		_ = os.MkdirAll(dir, 0o755)
		run(t, dir, env, "git", "init", "-q", "-b", "main")
		run(t, dir, env, "git", "remote", "add", "origin", c.origin)
		_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
		run(t, dir, env, "git", "add", "a.txt")
		run(t, dir, env, "git", "commit", "-q", "-m", "first")
		for _, n := range []string{"1", "2", "3"} {
			if c.dir == "git/other" && n != "1" {
				continue
			}
			run(t, dir, env, "git", "update-ref", PRRefs+"/"+n, "HEAD")
		}
		run(t, dir, env, "git", "update-ref", oldPRRefs+"/2/merge", "HEAD")
	}
	_ = os.MkdirAll(filepath.Join(h, "dev", "notes"), 0o755)
	return h
}

func refs(t *testing.T, dir string) string {
	return run(t, dir, nil, "git", "for-each-ref", "--format=%(refname)", PRRefs+"/", oldPRRefs+"/")
}

// PrunePRRefs: the refs of pull requests but those given (still open)
// dropped, and listed; Clone: the clone whose origin a repository is, whatever
// its case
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

// Diff, Pending: as the shell's were (testdata), the work changed (a commit unpushed,
// a file changed, one untracked)
func TestWork(t *testing.T) {
	ctx := context.Background()
	h := home(t)
	dir := h + "/dev/repo"
	env := []string{"GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com"}
	_ = os.WriteFile(dir+"/b.txt", []byte("two\n"), 0o644)
	run(t, dir, env, "git", "add", "b.txt")
	run(t, dir, env, "git", "commit", "-q", "-m", "second")
	_ = os.WriteFile(dir+"/a.txt", []byte("one, changed\n"), 0o644)
	_ = os.WriteFile(dir+"/new file.txt", []byte("new\n"), 0o644)
	for fn, f := range map[string]func(context.Context, string) (string, error){"work_diff": Diff, "work_pending": Pending} {
		got, err := f(ctx, dir)
		if want := golden(t, fn); err != nil || got != want {
			t.Errorf("%s: %v\n%s\nwant:\n%s", fn, err, got, want)
		}
	}
	if got, _ := Pending(ctx, dir); !strings.HasPrefix(got, "# base unpushed\n") || !strings.Contains(got, "+new") || !strings.Contains(got, "+two") {
		t.Errorf("%s", got)
	}
}

// golden: testdata/<name>.golden, what the shell's version gave (recorded
// from it before it went)
func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".golden"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Pending: the work not on origin yet: its commits no remote has,
// what's uncommitted, files untracked; its branch pushed or not; all of it
// pushed: nothing
func TestWorkPending(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Join(dir, "w")
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, "w", name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.MkdirAll(filepath.Join(dir, "w"), 0o755)
	if out, err := exec.Command("git", "init", "-q", "--bare", filepath.Join(dir, "origin.git")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	git("init", "-q", "-b", "main")
	git("remote", "add", "origin", filepath.Join(dir, "origin.git"))
	write("a.txt", "a\n")
	git("add", "a.txt")
	git("commit", "-qm", "base")
	git("push", "-q", "origin", "main")
	git("remote", "set-head", "origin", "main")
	git("checkout", "-qb", "feat")
	write("a.txt", "a\nb\n")
	git("commit", "-qam", "pushed")
	git("push", "-qu", "origin", "feat")
	pending := func() string {
		t.Helper()
		out, err := Pending(context.Background(), filepath.Join(dir, "w"))
		if err != nil {
			t.Fatalf("Pending: %v %s", err, out)
		}
		return strings.TrimRight(out, "\n") // (as deck's helper has it)
	}
	if out := pending(); out != "# base pushed" {
		t.Errorf("all pushed: %q", out)
	}
	write("a.txt", "a\nb\nc\n")
	git("commit", "-qam", "unpushed")
	write("a.txt", "a\nb\nc\nd\n")
	write("new.txt", "new\n")
	out := pending()
	if !strings.HasPrefix(out, "# base pushed\n") || !strings.Contains(out, "+c\n+d\n") || strings.Contains(out, "+b") ||
		!strings.Contains(out, "+++ b/new.txt") {
		t.Errorf("pending, pushed:\n%s", out)
	}
	git("checkout", "-qb", "fresh")
	if out := pending(); !strings.HasPrefix(out, "# base unpushed\n") || !strings.Contains(out, "+c\n") {
		t.Errorf("never pushed:\n%s", out)
	}
	// The default branch: all its work, uncommitted, then committed
	git("stash", "-q")
	git("checkout", "-q", "main")
	write("a.txt", "a\nz\n")
	if out := pending(); !strings.HasPrefix(out, "# base whole\n") || !strings.Contains(out, "+z\n") {
		t.Errorf("the default branch, uncommitted:\n%s", out)
	}
	git("commit", "-qam", "ahead")
	write("a.txt", "a\nz\ny\n")
	out = pending()
	if code, err := Diff(context.Background(), filepath.Join(dir, "w")); err != nil || !strings.Contains(out, "+z\n+y\n") ||
		!strings.HasPrefix(out, "# base whole\n"+strings.TrimRight(code, "\n")) {
		t.Errorf("the default branch, ahead: %v\n%s\nits Code:\n%s", err, out, code)
	}
}

// What's uncommitted: files, and lines as gitsigns counts them: changed,
// staged, untracked, before a first commit too
func TestUncommitted(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=x", "-c", "user.email=x@x"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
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
	run("init", "-q")
	write("a", "1\n2\n3\n4\n5\n6\n")
	write("b", "one\n")
	run("add", "a")
	want("no commit yet", Changes{Files: 2, Added: 7})
	run("add", "b")
	run("commit", "-qm", "init")
	want("clean", Changes{})
	write("a", "1\ntwo\nand\n3\n4\n6\n") // (2 replaced by two lines, 5 gone)
	want("changed", Changes{Files: 1, Added: 1, Changed: 1, Removed: 1})
	run("add", "a")
	want("staged", Changes{Files: 1, Added: 1, Changed: 1, Removed: 1})
	run("commit", "-qm", "more")
	write("new/c", "@@ -1 +1 @@\nx")
	write("new/d", "bin\x00\n")
	want("untracked", Changes{Files: 1, Added: 2})
	if _, err := Uncommitted(context.Background(), t.TempDir()); err == nil {
		t.Error("no repository: no error")
	}
}
