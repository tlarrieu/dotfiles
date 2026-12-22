package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"deck/agentd/wire"
)

// poolRepo: a world, a repository of two commits (its HEAD the second)
// in a directory of its own, state and the temporary directory throwaway,
// notifications stubbed; the repository's top, its first commit
func poolRepo(t *testing.T) (*world, string, string) {
	t.Helper()
	w := newWorld(t, "")
	_ = os.WriteFile(filepath.Join(w.bin, "notify-send"), []byte("#!/bin/sh\n"), 0o755)
	for k, v := range map[string]string{"XDG_STATE_HOME": t.TempDir(), "XDG_CONFIG_HOME": t.TempDir(), "TMPDIR": t.TempDir(),
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_AUTHOR_NAME": "Ada", "GIT_AUTHOR_EMAIL": "ada@example.com",
		"GIT_COMMITTER_NAME": "Ada", "GIT_COMMITTER_EMAIL": "ada@example.com", "AGENT_SLOTS": ""} {
		t.Setenv(k, v)
	}
	root := filepath.Join(t.TempDir(), "app")
	run(t, ".", "init", "-q", "-b", "main", root)
	_ = os.WriteFile(filepath.Join(root, "a.rb"), []byte("one\n"), 0o644)
	run(t, root, "add", ".")
	run(t, root, "commit", "-q", "-m", "first")
	first := run(t, root, "rev-parse", "HEAD")
	_ = os.WriteFile(filepath.Join(root, "a.rb"), []byte("two\n"), 0o644)
	run(t, root, "commit", "-q", "-am", "second")
	return w, root, first
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// spawned: a worktree taken (agent-worktree), its slot file aged past its
// fresh minute (the sweep free to take it back)
func spawned(t *testing.T, root, commit, branch string) (int, string, bool) {
	t.Helper()
	slot, wt, reused, err := Worktree(root, commit, branch)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Minute)
	_ = os.Chtimes(filepath.Join(slotsDir(), "app", strconv.Itoa(slot)), old, old)
	return slot, wt, reused
}

// A pool slot: made beside the repository the first time, kept once its
// agent ends (detached, its branch let go and deleted, empty), then reused
// at the commit asked; overflow past the pool, in the temporary directory,
// removed once swept
func TestWorktreePool(t *testing.T) {
	_, root, first := poolRepo(t)
	slot, wt, reused := spawned(t, root, "", "")
	if want := filepath.Join(filepath.Dir(root), "app-agents", "app-1"); slot != 1 || wt != want || reused {
		t.Fatalf("slot %d at %s (reused %v), want 1 at %s, made", slot, wt, reused, want)
	}
	run(t, wt, "switch", "-q", "-c", "agent-work") // (the agent's branch, nothing on it)
	Sweep(0)
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("a pool worktree removed: %v", err)
	}
	if taken(filepath.Join(slotsDir(), "app", "1")) {
		t.Error("its slot still taken")
	}
	if b, _ := git(wt, "branch", "--show-current"); b != "" {
		t.Errorf("still on %s", b)
	}
	if _, err := git(root, "rev-parse", "--verify", "--quiet", "refs/heads/agent-work"); err == nil {
		t.Error("its empty branch kept")
	}
	slot, again, reused := spawned(t, root, first, "")
	if slot != 1 || again != wt || !reused {
		t.Fatalf("not reused: slot %d at %s (reused %v)", slot, again, reused)
	}
	if head, _ := git(wt, "rev-parse", "HEAD"); head != first {
		t.Errorf("at %s, not the commit asked %s", head, first)
	}
	// Past the pool: overflow, removed once its agent ends
	t.Setenv("AGENT_SLOTS", "5-6")
	for range 2 { // (their slots fresh: taken, as by agents just spawned)
		if _, _, _, err := Worktree(root, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Minute)
	for _, n := range []string{"5", "6"} {
		_ = os.Chtimes(filepath.Join(slotsDir(), "app", n), old, old)
	}
	over := filepath.Join(os.TempDir(), "app-agents", "app-6")
	if _, err := os.Stat(over); err != nil {
		t.Fatalf("no overflow in the temporary directory: %v", err)
	}
	Sweep(0)
	if _, err := os.Stat(over); !os.IsNotExist(err) {
		t.Error("overflow kept once swept")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "app-agents", "app-5")); err != nil {
		t.Error("pool slot 5 removed")
	}
}

// A pool worktree removed by hand: made again; one changed by hand while
// idle: skipped, kept as it is
func TestWorktreeRepair(t *testing.T) {
	_, root, _ := poolRepo(t)
	_, wt, _ := spawned(t, root, "", "")
	Sweep(0)
	run(t, root, "worktree", "remove", "--force", wt)
	slot, again, reused := spawned(t, root, "", "")
	if slot != 1 || again != wt || reused {
		t.Fatalf("not made again: slot %d at %s (reused %v)", slot, again, reused)
	}
	Sweep(0)
	_ = os.WriteFile(filepath.Join(wt, "a.rb"), []byte("by hand\n"), 0o644)
	slot, other, _ := spawned(t, root, "", "")
	if slot != 2 || other == wt {
		t.Errorf("a worktree changed by hand taken: slot %d", slot)
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "a.rb")); string(b) != "by hand\n" {
		t.Errorf("its change lost: %q", b)
	}
}

// agent-warm: the pool's missing slots made, at HEAD, set up (the hook in
// each, TEST_ENV_NUMBER its slot); those there left be
func TestWarm(t *testing.T) {
	_, root, _ := poolRepo(t)
	hooks := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "deck", "agent-setup")
	_ = os.MkdirAll(hooks, 0o755)
	_ = os.WriteFile(filepath.Join(hooks, "app"), []byte("#!/bin/sh\necho $TEST_ENV_NUMBER >slot.txt\n"), 0o755)
	var out strings.Builder
	if err := Warm(root, &out); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= poolSize; n++ {
		wt := filepath.Join(filepath.Dir(root), "app-agents", "app-"+strconv.Itoa(n))
		if b, _ := os.ReadFile(filepath.Join(wt, "slot.txt")); strings.TrimSpace(string(b)) != strconv.Itoa(n) {
			t.Errorf("slot %d not set up: %q\n%s", n, b, out.String())
		}
	}
	out.Reset()
	_ = Warm(root, &out)
	if strings.Count(out.String(), ": there\n") != poolSize {
		t.Errorf("made again:\n%s", out.String())
	}
	if _, _, reused, _ := Worktree(root, "", ""); !reused {
		t.Error("a spawn after it: not reused")
	}
}

// A setup that succeeds leaves its mark (one failing, none); a reused
// worktree set up before refreshes (its hook's .refresh), else the full
// hook: a new one, a reused one never set up or whose setup failed, a
// repository with no refresh hook
func TestSetupFor(t *testing.T) {
	_, root, _ := poolRepo(t)
	hooks := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "deck", "agent-setup")
	_ = os.MkdirAll(hooks, 0o755)
	hook := filepath.Join(hooks, "app")
	_ = os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	gitDir := t.TempDir()
	if got := setupFor(root, gitDir, true); got != hook {
		t.Errorf("no refresh hook: %s", got)
	}
	_ = os.WriteFile(hook+".refresh", []byte("#!/bin/sh\nexit 0\n"), 0o755)
	if got := setupFor(root, gitDir, true); got != hook {
		t.Errorf("never set up: %s", got)
	}
	if _, err := runSetup(gitDir, hook, root, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := setupFor(root, gitDir, true); got != hook+".refresh" {
		t.Errorf("reused, set up: %s", got)
	}
	if got := setupFor(root, gitDir, false); got != hook {
		t.Errorf("new: %s", got)
	}
	failing := filepath.Join(t.TempDir(), "failing")
	_ = os.WriteFile(failing, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	if _, err := runSetup(gitDir, failing, root, t.TempDir()); err == nil {
		t.Fatal("a failure not told")
	}
	if got := setupFor(root, gitDir, true); got != hook {
		t.Errorf("its last setup failed: %s", got)
	}
}

// The slots as the worktrees' view shows them: taken (stopped, no agent
// there), idle, changed by hand, missing, broken; overflow's only when
// there. Remove: refused while taken, else gone (missing); Recreate: made
// again, idle
func TestSlots(t *testing.T) {
	_, root, _ := poolRepo(t)
	if _, _, _, err := Worktree(root, "", ""); err != nil { // (1: fresh, taken)
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Warm(root, &out); err != nil {
		t.Fatal(err)
	}
	pool := filepath.Join(filepath.Dir(root), "app-agents")
	_ = os.WriteFile(filepath.Join(pool, "app-2", "a.rb"), []byte("by hand\n"), 0o644)
	run(t, root, "worktree", "remove", "--force", filepath.Join(pool, "app-3"))
	_ = os.MkdirAll(filepath.Join(pool, "app-3"), 0o755) // (a directory, not a worktree)
	run(t, root, "worktree", "remove", "--force", filepath.Join(pool, "app-4"))
	var got []string
	for _, v := range Slots(root) {
		got = append(got, strconv.Itoa(v.N)+" "+v.State)
	}
	if want := "1 stopped,2 changed,3 broken,4 missing,5 idle"; strings.Join(got, ",") != want {
		t.Fatalf("slots %q, want %q", got, want)
	}
	if err := Remove(root, 1); err == nil {
		t.Error("a taken slot removed")
	}
	if err := Remove(root, 5); err != nil {
		t.Fatal(err)
	}
	if err := Recreate(root, 3); err != nil {
		t.Fatal(err)
	}
	got = got[:0]
	for _, v := range Slots(root) {
		got = append(got, strconv.Itoa(v.N)+" "+v.State)
	}
	if want := "1 stopped,2 changed,3 idle,4 missing,5 missing"; strings.Join(got, ",") != want {
		t.Errorf("after: %q, want %q", got, want)
	}
	touch(filepath.Join(slotsDir(), "app", "1.kept")) // (its agent gone, kept for what it held)
	if err := Recreate(root, 1); err != nil {
		t.Fatalf("a kept slot not recreated: %v", err)
	}
	if v := Slots(root)[0]; v.State != "idle" {
		t.Errorf("the kept slot recreated: %s", v.State)
	}
}

// A stopped agent's worktree, its slot held for a spawn in place, unless
// swept since
func TestHoldSlot(t *testing.T) {
	_, root, _ := poolRepo(t)
	_, wt, _, err := Worktree(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	slot := filepath.Join(slotsDir(), "app", "1")
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(slot, old, old)
	if slotted, held := holdSlot(wt); !slotted || !held || !fresh(slot) {
		t.Errorf("a taken slot: slotted %v, held %v, fresh %v", slotted, held, fresh(slot))
	}
	if slotted, held := holdSlot(root); slotted || !held {
		t.Errorf("the user's checkout: slotted %v, held %v", slotted, held)
	}
	_ = os.Chtimes(slot, old, old)
	// An agent of the daemon's there, to be resumed: left be
	kept := wire.Kept{ID: "a1", Dir: filepath.Join(wt, "sub")}
	if err := kept.Keep(); err != nil {
		t.Fatal(err)
	}
	Sweep(0)
	if !slotOf(wt) {
		t.Error("swept from under an agent to resume")
	}
	wire.Forget("a1")
	Sweep(0)
	if _, err := os.Stat(wt); err != nil {
		t.Fatal("the pool's worktree removed")
	}
	if slotted, _ := holdSlot(wt); slotted {
		t.Error("a swept slot held")
	}
	if _, ok := retake(wt); ok {
		t.Error("an idle worktree retaken: the next spawn's")
	}
	if _, ok := retake(root); !ok {
		t.Error("the user's checkout refused")
	}
	_ = os.WriteFile(filepath.Join(wt, "a.rb"), []byte("by hand\n"), 0o644)
	if _, ok := retake(wt); !ok {
		t.Error("an idle worktree changed by hand refused")
	}
}

// An agent on a pull request, in the worktree deck last saw its branch in
// (--in): a sweep freed it since: one of its own, on its branch, not the
// idle one as it is. Still its slot's: right there. Its pull request's
// either way, by its mark
func TestPRInFreed(t *testing.T) {
	w, root, first := poolRepo(t)
	t.Setenv("HOME", filepath.Dir(root))
	_ = os.Mkdir(filepath.Join(filepath.Dir(root), "dev"), 0o755)
	moved := filepath.Join(filepath.Dir(root), "dev", "app")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	root = moved
	run(t, root, "remote", "add", "origin", "git@example.com:acme/app.git")
	run(t, root, "branch", "feature", first)
	_ = os.WriteFile(filepath.Join(w.bin, "gh"), []byte("#!/bin/sh\nprintf 'feature\\tmain\\t"+first+"\\n'\n"), 0o755)
	slot := filepath.Join(slotsDir(), "app", "1")
	asked := w.daemon(t)

	_, wt, _ := spawned(t, root, first, "feature")
	Sweep(0)
	if !idle(wt) {
		t.Fatal("the worktree not freed")
	}
	var errs strings.Builder
	if code := PR([]string{"--prompt", "Look at it", "--in", wt, "fix", "acme/app", "42"}, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if at, _ := slotLine(slot); at != wt {
		t.Errorf("no slot for it: %q", at)
	}
	if b := run(t, wt, "branch", "--show-current"); b != "feature" || prOf(wt) != "acme/app#42" {
		t.Errorf("on %q, for %q", b, prOf(wt))
	}

	// Kept, moved off its branch by its agent: there all the same, its own
	run(t, wt, "checkout", "--quiet", "--detach")
	gitDir := run(t, wt, "rev-parse", "--absolute-git-dir")
	_ = os.Remove(filepath.Join(gitDir, "agent-pr"))
	_ = os.Remove(spawningMark("acme/app#42"))
	if code := PR([]string{"--prompt", "Look again", "--in", wt, "fix", "acme/app", "42"}, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if b := run(t, wt, "branch", "--show-current"); b != "" || prOf(wt) != "acme/app#42" {
		t.Errorf("kept: on %q, for %q", b, prOf(wt))
	}
	if _, err := os.Stat(filepath.Join(slotsDir(), "app", "2")); err == nil {
		t.Error("another worktree taken")
	}

	// What the daemon's asked: the agent there, on its prompt, for its row,
	// its environment a terminal's, its slot's
	all := asked()
	if len(all) != 2 {
		t.Fatalf("asked %+v", all)
	}
	q := all[0]
	if q.Do != "spawn" || q.Harness != "claude" || q.Dir != wt || q.Row != "acme/app#42" || !strings.Contains(q.Prompt, "Look at it") {
		t.Errorf("asked %+v", q)
	}
	if !strings.Contains(q.Context, "It sits on the branch feature") || !strings.HasSuffix(q.Context, untrusted) {
		t.Errorf("its context: %s", q.Context)
	}
	if !slices.Contains(q.Env, "FROM_FISH=yes") || !slices.Contains(q.Own, "TEST_ENV_NUMBER=1") || !slices.Contains(q.Own, "DECK_ROW=acme/app#42") {
		t.Errorf("its environment: %q", q.Own)
	}
	if slices.Contains(all[1].Own, "TEST_ENV_NUMBER=1") || all[1].Dir != wt {
		t.Errorf("in place: %+v", all[1])
	}
}

// Idle pool worktrees moved to origin's default branch, plain spawns
// starting there; a taken one, one changed by hand, left be. A move cut
// short: told, finished by the next spawn
func TestFreshen(t *testing.T) {
	_, root, _ := poolRepo(t)
	var out strings.Builder
	if err := Warm(root, &out); err != nil {
		t.Fatal(err)
	}
	second := run(t, root, "rev-parse", "HEAD")
	_ = os.WriteFile(filepath.Join(root, "a.rb"), []byte("three\n"), 0o644)
	run(t, root, "commit", "-q", "-am", "third")
	run(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	run(t, root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	third := run(t, root, "rev-parse", "HEAD")
	run(t, root, "reset", "-q", "--hard", second)

	_, wt1, _, err := Worktree(root, "", "") // (slot 1, at origin's: a plain spawn; fresh, kept taken)
	if err != nil {
		t.Fatal(err)
	}
	if head := run(t, wt1, "rev-parse", "HEAD"); head != third {
		t.Fatalf("a plain spawn at %s, not origin's %s", head, third)
	}
	pool := filepath.Join(filepath.Dir(root), "app-agents")
	_ = os.WriteFile(filepath.Join(pool, "app-2", "a.rb"), []byte("by hand\n"), 0o644)
	lock, _ := os.OpenFile(filepath.Join(slotsDir(), "app", ".freshen"), os.O_CREATE|os.O_WRONLY, 0o644)
	_ = syscallFlock(lock)
	out.Reset()
	if err := Freshen(root, &out); err != nil || !strings.Contains(out.String(), "under way") {
		t.Errorf("one under way already: %q, %v", out.String(), err)
	}
	lock.Close()
	out.Reset()
	if err := Freshen(root, &out); err != nil {
		t.Fatal(err)
	}
	short := third[:12]
	if want := "1: taken\n2: changed by hand: left be\n3: moved to " + short + "\n4: moved to " + short + "\n5: moved to " + short + "\n"; out.String() != want {
		t.Fatalf("freshen:\n%s\nwant:\n%s", out.String(), want)
	}

	// Slot 3's move back to the second, cut short: half its files, git's
	// lock left, its mark unlocked
	wt3 := filepath.Join(pool, "app-3")
	_ = os.WriteFile(moveMark(wt3), []byte(second+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wt3, "a.rb"), []byte("two\n"), 0o644)
	gitDir := run(t, wt3, "rev-parse", "--absolute-git-dir")
	_ = os.WriteFile(filepath.Join(gitDir, "index.lock"), nil, 0o644)
	states := map[int]string{}
	for _, v := range Slots(root) {
		states[v.N] = v.State
	}
	if states[3] != "interrupted" {
		t.Errorf("a move cut short: %q", states[3])
	}
	_, wt, _, err := Worktree(root, "", "") // (1 taken, 2 changed: 3)
	if err != nil {
		t.Fatal(err)
	}
	if wt != wt3 {
		t.Fatalf("spawned in %s", wt)
	}
	if head := run(t, wt3, "rev-parse", "HEAD"); head != third || !unchanged(wt3) {
		t.Errorf("slot 3 after its spawn: %s, unchanged %v", head, unchanged(wt3))
	}
	if _, err := os.Stat(moveMark(wt3)); err == nil {
		t.Error("its mark left")
	}

	// Slot 5 being moved: removed once its git is done there
	func() {
		wt5 := filepath.Join(pool, "app-5")
		mark, _ := os.Create(moveMark(wt5))
		_, _ = mark.WriteString(third + "\n")
		_ = syscallFlock(mark)
		removed := make(chan error, 1)
		go func() { removed <- Remove(root, 5) }()
		select {
		case <-removed:
			t.Error("removed under its move")
		case <-time.After(200 * time.Millisecond):
		}
		mark.Close()
		if err := <-removed; err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(wt5); err == nil {
			t.Error("not removed")
		}
	}()

	// A move under way (its mark locked): told
	wt4 := filepath.Join(pool, "app-4")
	mark, _ := os.Create(moveMark(wt4))
	_ = syscallFlock(mark)
	defer mark.Close()
	if live, _ := moving(wt4); !live {
		t.Error("a move under way not told")
	}
}

func syscallFlock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
