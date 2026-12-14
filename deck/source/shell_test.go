package source

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Against the real libraries, with functions that change nothing
func TestShell(t *testing.T) {
	if _, err := os.Stat(filepath.Join(Scripts(), "lib", "github.sh")); err != nil {
		t.Skip("no scripts here")
	}
	out, err := Shell("queue_concerns", "FAILURE", "DRAFT", "-", "2", "0", "o/r", "1", "no")
	want := "Its CI fails\nIt's a draft\nNone of my teams was asked to review it\n2 review threads unresolved"
	if err != nil || out != want {
		t.Errorf("queue_concerns: %q, %v", out, err)
	}
	if out, err := Shell("agent_free", "no-such-session"); err == nil || out != "gone" {
		t.Errorf("agent_free: %q, %v", out, err)
	}
	if _, err := Shell("pr_spawning_now", "o/r#1"); err == nil {
		t.Error("pr_spawning_now: an agent starting on o/r#1")
	}
	out, err = Shell("harness_do", "claude", "skills", "")
	if err != nil || !strings.Contains(out, "\t") {
		t.Errorf("skills: %q, %v", out, err)
	}
}

// Whys of agents not started: read by pull request, dismissed
func TestUnspawned(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if err := os.MkdirAll(AgentsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(AgentsDir(), ".unspawned.acme:api#12"), []byte("Nothing to fix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Unspawned(); len(got) != 1 || got["acme/api#12"] != "Nothing to fix" {
		t.Fatalf("read %q", got)
	}
	if err := DismissUnspawned("acme/api#12"); err != nil || len(Unspawned()) != 0 {
		t.Fatalf("not dismissed: %v %q", err, Unspawned())
	}
	if err := DismissUnspawned("acme/api#12"); err != nil {
		t.Fatalf("dismissed twice: %v", err)
	}
}

// work_pending: the work not on origin yet: its commits no remote has,
// what's uncommitted, files untracked; its branch pushed or not; all of it
// pushed: nothing
func TestWorkPending(t *testing.T) {
	if _, err := os.Stat(filepath.Join(Scripts(), "lib", "github.sh")); err != nil {
		t.Skip("no scripts here")
	}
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
	git("checkout", "-qb", "feat")
	write("a.txt", "a\nb\n")
	git("commit", "-qam", "pushed")
	git("push", "-qu", "origin", "feat")
	pending := func() string {
		t.Helper()
		out, err := Shell("work_pending", filepath.Join(dir, "w"))
		if err != nil {
			t.Fatalf("work_pending: %v %s", err, out)
		}
		return out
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
}
