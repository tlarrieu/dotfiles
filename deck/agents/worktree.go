package agents

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// poolSize: the slots whose worktrees are kept for good (1 on), made ahead;
// past them, overflow: in the temporary directory, removed as its agent ends
const poolSize = 5

// slotsLast: the last slot (Redis's 16 databases: TEST_ENV_NUMBER 15 at most)
const slotsLast = 15

// slotWorktree: slot n's worktree of repository repo at root: the pool's
// beside it (<parent>/<repo>-agents), overflow's in the temporary directory
func slotWorktree(root, repo string, n int) string {
	dir := filepath.Dir(root)
	if n > poolSize {
		dir = os.TempDir()
	}
	return filepath.Join(dir, repo+"-agents", repo+"-"+strconv.Itoa(n))
}

func pooled(n int) bool { return n <= poolSize }

// idle: whether dir, which no slot names, is a pool worktree waiting for its
// next agent: detached, nothing changed. Else someone's at work there
func idle(dir string) bool {
	if !strings.HasSuffix(filepath.Dir(dir), "-agents") {
		return false
	}
	branch, err := git(dir, "branch", "--show-current")
	return err == nil && branch == "" && !dirty(dir)
}

func worktreeOf(root, dir string) bool {
	mine, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return false
	}
	theirs, _ := git(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	top, _ := git(dir, "rev-parse", "--show-toplevel")
	return mine == theirs && top == dir
}

// taken: whether slot file names a worktree still there (its agent's, or
// kept)
func taken(slot string) bool {
	wt, _ := slotLine(slot)
	info, err := os.Stat(wt)
	return wt != "" && err == nil && info.IsDir()
}

// Worktree: an isolated git worktree for an agent, on a detached HEAD at
// commit ("": origin's default branch), or on branch (at commit, checked out
// nowhere else). A slot is reserved for it, taken as long as its slot file
// is there. The pool's slots come first: an idle one reused, the commit
// checked out, a move to the target waited for or finished; gone or broken,
// made again; changed by hand, skipped. Then overflow's. Slot files:
// "<worktree> <base commit> [<branch>]", then the repository's branches at
// that time, one a line
func Worktree(repository, commit, branch string) (int, string, bool, error) {
	first, last := 1, slotsLast // AGENT_SLOTS overrides it, 1-5 say
	if s := os.Getenv("AGENT_SLOTS"); s != "" {
		a, b, _ := strings.Cut(s, "-")
		first, _ = strconv.Atoi(a)
		last, _ = strconv.Atoi(b)
	}
	root, err := git(repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return 0, "", false, errors.New("not a git repository: " + repository)
	}
	repo := filepath.Base(root)
	slots := filepath.Join(slotsDir(), repo)
	if err := os.MkdirAll(slots, 0o755); err != nil {
		return 0, "", false, err
	}
	// The slots of agents stopped without us noticing freed
	Sweep(0)

	// Spawns serialized: two can't grab the same slot
	lock, err := os.OpenFile(filepath.Join(slots, ".lock"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, "", false, err
	}
	defer lock.Close()
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)

	base, err := target(root)
	if commit != "" {
		base, err = git(root, "rev-parse", "--verify", commit+"^{commit}")
	}
	if err != nil {
		return 0, "", false, errors.New("no commit " + orElse(commit, "to start from") + " in " + root)
	}
	if branch != "" {
		if at, _ := git(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); at != base {
			return 0, "", false, fmt.Errorf("Branch %s is not at %s", branch, base)
		}
	}
	slot, worktree, reused := 0, "", false
	for n := first; n <= last && slot == 0; n++ {
		if taken(filepath.Join(slots, strconv.Itoa(n))) {
			continue
		}
		wt := slotWorktree(root, repo, n)
		if pooled(n) {
			settleMove(wt)
		}
		switch {
		case pooled(n) && reuse(wt, base, branch):
			reused = true
		case pooled(n) && worktreeOf(root, wt) && dirty(wt):
			continue // changed by hand since its agent: not ours to throw away
		default:
			if err := makeWorktree(root, wt, base, branch); err != nil {
				return 0, "", false, err
			}
		}
		slot, worktree = n, wt
	}
	if slot == 0 {
		return 0, "", false, fmt.Errorf("All %s agent slots are taken (free some: deck agent sweep)", repo)
	}
	line := worktree + " " + base
	if branch != "" {
		line += " " + branch
	}
	branches, _ := git(root, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	content := line + "\n"
	if branches != "" {
		content += branches + "\n"
	}
	if err := os.WriteFile(filepath.Join(slots, strconv.Itoa(slot)), []byte(content), 0o644); err != nil {
		return 0, "", false, err
	}
	return slot, worktree, reused, nil
}

// reuse: makes an idle pool worktree ready: base checked out detached, else
// branch. False when it can't: not one of ours, changed, or its checkout
// refused
func reuse(worktree, base, branch string) bool {
	common, err := git(worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !worktreeOf(filepath.Dir(common), worktree) {
		return false
	}
	if !unchanged(worktree) {
		return false // changed by hand while idle
	}
	checkout := []string{"checkout", "--quiet", "--detach", base}
	if branch != "" {
		checkout = []string{"checkout", "--quiet", branch}
	} else if head, _ := git(worktree, "rev-parse", "HEAD"); head == base {
		return true // there already: a checkout would cost a quarter of a second, for nothing
	}
	_, err = git(worktree, checkout...)
	return err == nil
}

// unchanged: whether worktree's tracked files are as committed. A tenth of a
// second on 132k files; with untracked ones, three times that. Its index is
// refreshed before saying no: a stale one tells changed files by their times
// alone
func unchanged(worktree string) bool {
	if _, err := git(worktree, "diff-index", "--quiet", "HEAD"); err == nil {
		return true
	}
	_, _ = git(worktree, "update-index", "-q", "--refresh")
	_, err := git(worktree, "diff-index", "--quiet", "HEAD")
	return err == nil
}

func dirty(worktree string) bool {
	status, _ := git(worktree, "status", "--porcelain")
	return status != ""
}

func makeWorktree(root, worktree, base, branch string) error {
	if _, err := os.Stat(worktree); err == nil {
		_, _ = git(root, "worktree", "remove", "--force", worktree)
		if _, err := os.Stat(worktree); err == nil && strings.HasSuffix(filepath.Dir(worktree), "-agents") {
			_ = os.RemoveAll(worktree) // not a worktree git knows: ours still, by its place
		}
	}
	if err := os.MkdirAll(filepath.Dir(worktree), 0o755); err != nil {
		return err
	}
	_, _ = git(root, "worktree", "prune")
	add := []string{"-C", root, "worktree", "add", "--quiet", "--detach", worktree, base}
	if branch != "" {
		add = []string{"-C", root, "worktree", "add", "--quiet", worktree, branch}
	}
	cmd := exec.Command("git", add...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.New("git worktree add failed")
	}
	settle(worktree)
	return nil
}

// settle: worktree's index refreshed and written back. Files checked out
// within the second stay racy, so each check reads them whole till then
func settle(worktree string) { _, _ = git(worktree, "update-index", "-q", "--refresh") }

// Warm: makes the pool of repository whole: each free slot (1-5) made again
// at the target if gone or broken, its full setup run. Prints one line a
// slot
func Warm(repository string, out io.Writer) error {
	root, err := git(repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("not a git repository: " + repository)
	}
	for n := 1; n <= poolSize; n++ {
		fmt.Fprintf(out, "%d %s: %s\n", n, slotWorktree(root, filepath.Base(root), n), warmSlot(root, n))
	}
	return nil
}

// warmSlot: slot n made again if free and gone; returns what came of it
func warmSlot(root string, n int) string {
	repo := filepath.Base(root)
	slots := filepath.Join(slotsDir(), repo)
	if err := os.MkdirAll(slots, 0o755); err != nil {
		return err.Error()
	}
	base, err := target(root)
	if err != nil {
		return err.Error()
	}
	wt := slotWorktree(root, repo, n)
	made, err := func() (bool, error) { // under the slots' lock: no spawn takes it meanwhile
		lock, err := os.OpenFile(filepath.Join(slots, ".lock"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return false, err
		}
		defer lock.Close()
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		if taken(filepath.Join(slots, strconv.Itoa(n))) || worktreeOf(root, wt) {
			return false, nil
		}
		return true, makeWorktree(root, wt, base, "")
	}()
	switch {
	case err != nil:
		return err.Error()
	case !made:
		return "there"
	}
	hook := setupHook(root)
	if !executable(hook) {
		return "made (no setup hook)"
	}
	gitDir, _ := git(wt, "rev-parse", "--absolute-git-dir")
	log, err := runSetup(gitDir, hook, root, wt, "TEST_ENV_NUMBER="+strconv.Itoa(n))
	settle(wt) // what the setup wrote, settled too
	if err != nil {
		return "made, its setup failed (see " + log + ")"
	}
	return "made, set up"
}

type SlotView struct {
	N        int
	Worktree string
	// State: busy (an agent runs there), kept (a stopped agent's, for what
	// it holds), stopped (its agent gone, not swept yet, or just spawned),
	// idle (a pool's, free), changed (idle, its tracked files changed by
	// hand: skipped by spawns), missing (a pool's, no worktree), broken (a
	// directory there, not a worktree of ours), warming (idle, being moved
	// to the target), interrupted (its move cut short: finished by the next
	// spawn, or Freshen)
	State          string
	Branch, Commit string // its branch, else "" and the commit it's at (short)
}

// Slots: the slots of the repository at root: the pool's (1-5) all, the
// overflow's taken or left over. A tenth of a second a slot: not for every
// frame
func Slots(root string) []SlotView {
	repo := filepath.Base(root)
	slots := filepath.Join(slotsDir(), repo)
	mine := ours()
	views := make([]*SlotView, slotsLast+1)
	var wg sync.WaitGroup
	for n := 1; n <= slotsLast; n++ {
		wg.Add(1)
		go func() { // side by side: a tenth of a second each
			defer wg.Done()
			views[n] = slotView(root, repo, filepath.Join(slots, strconv.Itoa(n)), n, mine)
		}()
	}
	wg.Wait()
	var out []SlotView
	for _, v := range views {
		if v != nil {
			out = append(out, *v)
		}
	}
	return out
}

// slotView: slot n as it is (nil: an overflow slot with nothing there)
func slotView(root, repo, file string, n int, mine map[int]bool) *SlotView {
	wt := slotWorktree(root, repo, n)
	v := SlotView{N: n, Worktree: wt}
	_, statErr := os.Stat(wt)
	switch {
	case taken(file) && busyIn(wt, mine):
		v.State = "busy"
	case taken(file):
		v.State = "stopped"
		if _, err := os.Stat(file + ".kept"); err == nil {
			v.State = "kept"
		}
	case statErr != nil && pooled(n):
		v.State = "missing"
	case statErr != nil:
		return nil
	case !worktreeOf(root, wt):
		v.State = "broken"
	}
	if v.State == "" {
		if live, interrupted := moving(wt); live {
			v.State = "warming"
		} else if interrupted {
			v.State = "interrupted"
		}
	}
	switch {
	case v.State != "":
	case unchanged(wt):
		v.State = "idle"
	default:
		v.State = "changed"
	}
	if v.State != "missing" && v.State != "broken" {
		v.Branch, _ = git(wt, "branch", "--show-current")
		if id, _ := git(wt, "rev-parse", "HEAD"); v.Branch == "" && len(id) >= 12 {
			v.Commit = id[:12] // --short: unique among all the objects, a costly check
		}
	}
	return &v
}

// Recreate: slot n made anew at the target, its full setup run; refused
// while taken. Its changes, if any, are lost: ask first
func Recreate(root string, n int) error {
	if err := Remove(root, n); err != nil {
		return err
	}
	if !pooled(n) {
		return nil // overflow's: made by the spawn needing it
	}
	if got := warmSlot(root, n); got != "made, set up" && got != "made (no setup hook)" && got != "there" { // there: a spawn made it meanwhile
		return errors.New(got)
	}
	return nil
}

// Remove: slot n's worktree of the repository at root removed (a pool's:
// missing till made again); refused while taken, but for a kept one (its
// agent gone: what it holds, the user's to drop)
func Remove(root string, n int) error {
	repo := filepath.Base(root)
	slots := filepath.Join(slotsDir(), repo)
	if err := os.MkdirAll(slots, 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(slots, ".lock"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	file := filepath.Join(slots, strconv.Itoa(n))
	wt := slotWorktree(root, repo, n)
	if _, err := os.Stat(file + ".kept"); taken(file) && (err != nil || busyIn(wt, ours())) {
		return fmt.Errorf("slot %d is taken by an agent", n)
	}
	settleMove(wt) // its git under way there: waited for
	stopIn(wt, ours())
	_, _ = git(root, "worktree", "remove", "--force", wt)
	if _, err := os.Stat(wt); err == nil {
		_ = os.RemoveAll(wt) // not a worktree git knows: ours still, by its place
	}
	_, _ = git(root, "worktree", "prune")
	_ = os.Remove(file)
	_ = os.Remove(file + ".kept")
	return nil
}
