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
	"syscall"
)

// poolSize: the slots whose worktrees are kept for good (1 on), made
// ahead (see Warm), reused from agent to agent; past them, overflow: in
// the temporary directory, removed as their agent ends (see Sweep)
const poolSize = 5

// slotsLast: the last slot (Redis's 16 databases: TEST_ENV_NUMBER 15 at most)
const slotsLast = 15

// slotWorktree: slot n's worktree, of the repository repo checked out at
// root: the pool's beside it (<parent>/<repo>-agents), overflow's in the
// temporary directory (<tmp>/<repo>-agents)
func slotWorktree(root, repo string, n int) string {
	dir := filepath.Dir(root)
	if n > poolSize {
		dir = os.TempDir()
	}
	return filepath.Join(dir, repo+"-agents", repo+"-"+strconv.Itoa(n))
}

// pooled: whether slot n's worktree is kept between agents
func pooled(n int) bool { return n <= poolSize }

// worktreeOf: whether dir is a worktree of the repository checked out at
// root, its top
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
// kept: see Sweep)
func taken(slot string) bool {
	wt, _ := slotLine(slot)
	info, err := os.Stat(wt)
	return wt != "" && err == nil && info.IsDir()
}

// Worktree: agent-worktree, an isolated git worktree for an agent, on a
// detached HEAD at commit (the repository's HEAD: ""), else checking out
// branch (at commit, checked out nowhere else); a slot reserved for it
// (the TEST_ENV_NUMBER its specs run with), taken as long as its slot file
// is there. The pool's first (an idle one reused, the commit checked out;
// gone or broken: made again; changed by hand: skipped), then
// overflow's. Its slot, the worktree, whether it was reused. Slot files:
// "<worktree> <base commit> [<branch>]", then the repository's branches at
// that time, one a line
//
// Its usage: deck help agent-worktree (help/text/agent-worktree.txt)
func Worktree(repository, commit, branch string) (int, string, bool, error) {
	first, last := 1, slotsLast // (AGENT_SLOTS overrides it, 1-5 say)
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

	base, err := git(root, "rev-parse", "--verify", orElse(commit, "HEAD")+"^{commit}")
	if err != nil {
		return 0, "", false, errors.New("no commit " + orElse(commit, "HEAD") + " in " + root)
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
		switch {
		case pooled(n) && reuse(wt, base, branch):
			reused = true
		case pooled(n) && worktreeOf(root, wt) && dirty(wt):
			continue // (changed by hand since its agent: not ours to throw away)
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

// reuse: an idle pool worktree made ready: base checked out detached,
// else branch. Nothing to clean: the sweep frees only those with no
// changes, untracked files included (see Sweep: status, clean, both too
// slow for a spawn); its tracked files checked still (see unchanged).
// Whether it could (not a worktree of ours, changed, its checkout
// refused: no)
func reuse(worktree, base, branch string) bool {
	common, err := git(worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || !worktreeOf(filepath.Dir(common), worktree) {
		return false
	}
	if !unchanged(worktree) {
		return false // (changed by hand while idle: see Worktree)
	}
	checkout := []string{"checkout", "--quiet", "--detach", base}
	if branch != "" {
		checkout = []string{"checkout", "--quiet", branch}
	} else if head, _ := git(worktree, "rev-parse", "HEAD"); head == base {
		return true // (there already: a checkout would cost a quarter of a second, for nothing)
	}
	_, err = git(worktree, checkout...)
	return err == nil
}

// unchanged: whether worktree's tracked files are as committed (a check
// of a tenth of a second on 132k files; status, untracked ones too: three
// times that). Its index refreshed before saying no: a stale one tells
// files changed by their times alone
func unchanged(worktree string) bool {
	if _, err := git(worktree, "diff-index", "--quiet", "HEAD"); err == nil {
		return true
	}
	_, _ = git(worktree, "update-index", "-q", "--refresh")
	_, err := git(worktree, "diff-index", "--quiet", "HEAD")
	return err == nil
}

// dirty: whether worktree holds changes (uncommitted, untracked)
func dirty(worktree string) bool {
	status, _ := git(worktree, "status", "--porcelain")
	return status != ""
}

// makeWorktree: worktree made anew, at base detached, else on branch;
// whatever was there before (a broken one, overflow's left over) removed
func makeWorktree(root, worktree, base, branch string) error {
	if _, err := os.Stat(worktree); err == nil {
		_, _ = git(root, "worktree", "remove", "--force", worktree)
		if _, err := os.Stat(worktree); err == nil && strings.HasSuffix(filepath.Dir(worktree), "-agents") {
			_ = os.RemoveAll(worktree) // (not a worktree git knows: ours still, by its place)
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
	return nil
}

// Warm: agent-warm, the pool of the repository at repository made whole:
// each of its slots (1-5) free, its worktree gone or broken, made again at
// the repository's HEAD, its full setup run (TEST_ENV_NUMBER its slot:
// its test databases made, see agent-setup). What it did, a line a slot
//
// Its usage: deck help agent-warm (help/text/agent-warm.txt)
func Warm(repository string, out io.Writer) error {
	root, err := git(repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("not a git repository: " + repository)
	}
	repo := filepath.Base(root)
	slots := filepath.Join(slotsDir(), repo)
	if err := os.MkdirAll(slots, 0o755); err != nil {
		return err
	}
	base, err := git(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return err
	}
	hook := setupHook(root)
	for n := 1; n <= poolSize; n++ {
		wt := slotWorktree(root, repo, n)
		made, err := func() (bool, error) { // (under the slots' lock: no spawn takes it meanwhile)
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
			fmt.Fprintf(out, "%d %s: %v\n", n, wt, err)
			continue
		case !made:
			fmt.Fprintf(out, "%d %s: there\n", n, wt)
			continue
		}
		gitDir, _ := git(wt, "rev-parse", "--absolute-git-dir")
		if !executable(hook) {
			fmt.Fprintf(out, "%d %s: made (no setup hook)\n", n, wt)
			continue
		}
		if log, err := runSetup(gitDir, hook, root, wt, "TEST_ENV_NUMBER="+strconv.Itoa(n)); err != nil {
			fmt.Fprintf(out, "%d %s: made, its setup failed (see %s)\n", n, wt, log)
			continue
		}
		fmt.Fprintf(out, "%d %s: made, set up\n", n, wt)
	}
	return nil
}
