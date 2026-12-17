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
			run(t, dir, env, "git", "update-ref", PRRefs+"/"+n+"/merge", "HEAD")
		}
	}
	_ = os.MkdirAll(filepath.Join(h, "dev", "notes"), 0o755)
	return h
}

// shell: a function of scripts/lib/github.sh, run in home
func shell(t *testing.T, h, fn string, args ...string) string {
	t.Helper()
	lib, _ := filepath.Abs("../../scripts/lib/github.sh")
	cmd := exec.Command("bash", append([]string{"-c", `. "$0"; "$@"`, lib, fn}, args...)...)
	cmd.Env = append(os.Environ(), "HOME="+h, "XDG_CONFIG_HOME="+h+"/.config", "XDG_STATE_HOME="+h+"/.state")
	out, _ := cmd.Output()
	return string(out)
}

func refs(t *testing.T, dir string) string {
	return run(t, dir, nil, "git", "for-each-ref", "--format=%(refname)", PRRefs+"/")
}

// PrunePRRefs, Clone: as the shell's (each on a home of its own)
func TestAsTheShell(t *testing.T) {
	ctx := context.Background()
	sh := home(t)
	want := shell(t, sh, "github_prune_pr_refs", "own/repo#2", "Me/Other#9")
	wantRepo, wantOther := refs(t, sh+"/dev/repo"), refs(t, sh+"/git/other")
	h := home(t)
	got := PrunePRRefs(ctx, []string{"own/repo#2", "Me/Other#9"})
	if strings.Join(got, "\n")+"\n" != want || refs(t, h+"/dev/repo") != wantRepo || refs(t, h+"/git/other") != wantOther {
		t.Errorf("%q, shell %q; refs %q %q, shell's %q %q", got, want, refs(t, h+"/dev/repo"), refs(t, h+"/git/other"), wantRepo, wantOther)
	}
	if want != PRRefs+"/1/merge\n"+PRRefs+"/3/merge\n"+PRRefs+"/1/merge\n" {
		t.Errorf("shell: %q", want)
	}
	for _, repo := range []string{"own/repo", "OWN/REPO", "me/other", "own/rep", "nobody/repo"} {
		got, err := Clone(ctx, repo)
		want := strings.TrimSuffix(shell(t, h, "github_clone", repo), "\n")
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q %v, shell %q", repo, got, err, want)
		}
	}
}

// Diff, Pending: as the shell's, the work changed (a commit unpushed,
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
		if want := shell(t, h, fn, dir); err != nil || got != want {
			t.Errorf("%s: %v\n%s\nshell:\n%s", fn, err, got, want)
		}
	}
	if got, _ := Pending(ctx, dir); !strings.HasPrefix(got, "# base unpushed\n") || !strings.Contains(got, "+new") || !strings.Contains(got, "+two") {
		t.Errorf("%s", got)
	}
}
