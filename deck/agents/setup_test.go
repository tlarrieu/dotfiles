package agents

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// setupWorld: a world, a worktree's git dir with its setup pending, a
// notify-send keeping what it's told (see notified)
func setupWorld(t *testing.T) (*world, string) {
	t.Helper()
	w := newWorld(t, "", "")
	_ = os.WriteFile(filepath.Join(w.bin, "notify-send"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$KITTY_SENT.notified\"\n"), 0o755)
	gitDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(gitDir, "agent-setup.pending"), nil, 0o644)
	return w, gitDir
}

func (w *world) notified() string {
	b, _ := os.ReadFile(w.runtime + "/sent.notified")
	return string(b)
}

// locked: whether the setup lock of gitDir is held
func locked(gitDir string) bool {
	f, err := os.Open(filepath.Join(gitDir, "agent-setup.lock"))
	if err != nil {
		return false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return true
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

// Setup: the hook run holding the lock, .pending gone once it holds it, its
// output in the log; its phases timed; nothing told
func TestSetup(t *testing.T) {
	w, gitDir := setupWorld(t)
	t.Setenv("DECK_SPAWN", "s1")
	hook := filepath.Join(t.TempDir(), "hook")
	_ = os.WriteFile(hook, []byte("#!/bin/sh\necho \"set up from $1\"\nif [ -e \""+gitDir+"/agent-setup.pending\" ]; then echo pending; fi\n"), 0o755)
	if code := Setup([]string{gitDir, hook, "/primary"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	log, _ := os.ReadFile(filepath.Join(gitDir, "agent-setup.log"))
	if string(log) != "set up from /primary\n" {
		t.Errorf("log: %q (pending: still there as it ran)", log)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "agent-setup.pending")); err == nil || locked(gitDir) {
		t.Error("pending, or locked, once done")
	}
	if w.notified() != "" {
		t.Errorf("told: %q", w.notified())
	}
	var out bytes.Buffer
	SpawnTimes(nil, &out)
	times, _ := os.ReadFile(spawnTimesFile())
	if !strings.Contains(string(times), " s1 setup\n") || !strings.Contains(string(times), " s1 setup-done\n") {
		t.Errorf("not timed: %q", times)
	}
}

// Setup failing: told, its log named, its exit 1
func TestSetupFails(t *testing.T) {
	w, gitDir := setupWorld(t)
	hook := filepath.Join(t.TempDir(), "hook")
	_ = os.WriteFile(hook, []byte("#!/bin/sh\necho no database >&2\nexit 3\n"), 0o755)
	if code := Setup([]string{gitDir, hook, "/primary"}); code != 1 {
		t.Errorf("exit %d", code)
	}
	if log, _ := os.ReadFile(filepath.Join(gitDir, "agent-setup.log")); string(log) != "no database\n" {
		t.Errorf("log: %q", log)
	}
	if n := w.notified(); !strings.Contains(n, "Worktree setup failed") || !strings.Contains(n, "agent-setup.log") {
		t.Errorf("not told: %q", n)
	}
}

// SetupWait: back at once without DECK_SETUP, or nothing pending nor
// held; else once the setup's done
func TestSetupWait(t *testing.T) {
	_, gitDir := setupWorld(t)
	t.Setenv("DECK_SETUP", "")
	start := time.Now()
	SetupWait()
	if time.Since(start) > 200*time.Millisecond {
		t.Error("waited, no setup")
	}
	t.Setenv("DECK_SETUP", gitDir)
	hook := filepath.Join(t.TempDir(), "hook")
	_ = os.WriteFile(hook, []byte("#!/bin/sh\nsleep 0.6\n"), 0o755)
	done := make(chan time.Time, 1)
	go func() {
		time.Sleep(300 * time.Millisecond) // (pending a while: its shell slow to run it)
		Setup([]string{gitDir, hook, "/primary"})
		done <- time.Now()
	}()
	SetupWait()
	waited := time.Now()
	if finished := <-done; waited.Before(finished.Add(-100 * time.Millisecond)) {
		t.Errorf("back %v before the setup's end", finished.Sub(waited))
	}
	start = time.Now()
	SetupWait()
	if time.Since(start) > 200*time.Millisecond {
		t.Error("waited, setup done")
	}
}

// settingUp: a worktree's setup pending (a fresh .pending), or under way
// (its lock held); neither: not
func TestSettingUp(t *testing.T) {
	newWorld(t, "", "")
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	gitDir := filepath.Join(dir, ".git")
	if settingUp(dir) {
		t.Error("nothing pending: setting up")
	}
	pending := filepath.Join(gitDir, "agent-setup.pending")
	_ = os.WriteFile(pending, nil, 0o644)
	if !settingUp(dir) {
		t.Error("pending: not setting up")
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(pending, old, old)
	if settingUp(dir) {
		t.Error("pending for an hour (its shell gone): setting up")
	}
}

// spawn-times: each spawn's phases, since its start and the one before;
// agent-pr's not spawning (sent to an agent already) left out
func TestSpawnTimes(t *testing.T) {
	newWorld(t, "", "")
	var out bytes.Buffer
	SpawnTimes(nil, &out)
	if out.String() != "No spawn timed yet\n" {
		t.Errorf("none: %q", out.String())
	}
	_ = os.MkdirAll(filepath.Dir(spawnTimesFile()), 0o755)
	_ = os.WriteFile(spawnTimesFile(), []byte("1000 a agent-pr\n1700 a gh-pr-view\n1000 b agent-pr\n2000 a spawn\n4500 a worktree\n"), 0o644)
	out.Reset()
	SpawnTimes(nil, &out)
	got := out.String()
	var lines []string // (its columns' padding aside)
	for _, l := range strings.Split(got, "\n") {
		lines = append(lines, strings.Join(strings.Fields(l), " "))
	}
	for _, want := range []string{"0.0s agent-pr", "0.7s +0.7s gh-pr-view", "1.0s +0.3s spawn", "3.5s +2.5s worktree"} {
		if !slices.Contains(lines, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, " b\n") || !strings.Contains(got, " a\n") {
		t.Errorf("b spawned nothing, told:\n%s", got)
	}
	// Marked once: the first prompt, not the next ones
	t.Setenv("DECK_SPAWN", "c")
	if spawnMarked("prompt") {
		t.Error("marked before")
	}
	spawnMark("prompt")
	if !spawnMarked("prompt") {
		t.Error("not marked")
	}
}
