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

	"deck/source"
)

// target: the commit idle pool worktrees are kept at (see Freshen), plain
// spawns start from: origin's default branch as last fetched (no fetch
// here), else the repository's HEAD
func target(root string) (string, error) {
	if id, err := git(root, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/HEAD^{commit}"); err == nil && id != "" {
		return id, nil
	}
	return git(root, "rev-parse", "--verify", "HEAD^{commit}")
}

// moveMark: where worktree's move to the target is marked (its git dir's
// agent-warming: the commit it goes to), "": not a worktree
func moveMark(worktree string) string {
	gitDir, err := git(worktree, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return ""
	}
	return filepath.Join(gitDir, "agent-warming")
}

// moving: whether worktree is being moved (its mark there, locked: a
// freshen, or its git, alive), or was, and got interrupted (its mark
// there, not locked: see settleMove)
func moving(worktree string) (live, interrupted bool) {
	mark := moveMark(worktree)
	f, err := os.Open(mark)
	if mark == "" || err != nil {
		return false, false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return true, false
	}
	return false, true
}

// settleMove: worktree's move, if one's under way, waited for (under the
// slots' lock: a freshen claims none meanwhile, see freshenSlot); one
// interrupted (its process gone) finished: its index lock, left by a kill,
// removed, the commit checked out by force (nothing of anyone's there: an
// idle worktree, its tracked files as committed before the move)
func settleMove(worktree string) {
	mark := moveMark(worktree)
	f, err := os.Open(mark)
	if mark == "" || err != nil {
		return
	}
	defer f.Close()
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
	b, err := os.ReadFile(mark)
	if err != nil {
		return // (done meanwhile)
	}
	to := strings.TrimSpace(string(b))
	_ = os.Remove(filepath.Join(filepath.Dir(mark), "index.lock"))
	if _, err := git(worktree, "checkout", "--force", "--quiet", "--detach", to); err != nil {
		return // (its mark kept: tried again next time)
	}
	settle(worktree)
	_ = os.Remove(mark)
}

// Freshen: agent-freshen, the pool's idle worktrees of the repository at
// repository moved to the target (see target), one a time, so a spawn
// reusing one checks out little. A slot taken, or its tracked files
// changed by hand, left be. Interrupted (deck closed, a kill): its mark
// tells, the slot finished by the next spawn or Freshen (see settleMove).
// One at a time: another under way, it does nothing; the target moved
// while it ran, it goes again. What it did, a line a slot
//
// Its usage: deck help agent-freshen (help/text/agent-freshen.txt)
func Freshen(repository string, out io.Writer) error {
	root, err := git(repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("not a git repository: " + repository)
	}
	slots := filepath.Join(slotsDir(), filepath.Base(root))
	if err := os.MkdirAll(slots, 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(slots, ".freshen"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		fmt.Fprintln(out, "one under way already")
		return nil
	}
	for done := ""; ; {
		to, err := target(root)
		if err != nil {
			return err
		}
		if to == done {
			return nil
		}
		for n := 1; n <= poolSize; n++ {
			fmt.Fprintf(out, "%d: %s\n", n, freshenSlot(root, n, to))
		}
		done = to
	}
}

// freshenSlot: slot n's idle worktree moved to commit to, what came of it
func freshenSlot(root string, n int, to string) string {
	repo := filepath.Base(root)
	slots := filepath.Join(slotsDir(), repo)
	wt := slotWorktree(root, repo, n)
	// Claimed under the slots' lock (no spawn takes it meanwhile, see
	// Worktree), its mark locked as long as its git runs
	mark, why := func() (*os.File, string) {
		lock, err := os.OpenFile(filepath.Join(slots, ".lock"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, err.Error()
		}
		defer lock.Close()
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		switch {
		case taken(filepath.Join(slots, strconv.Itoa(n))):
			return nil, "taken"
		case !worktreeOf(root, wt):
			return nil, "no worktree"
		}
		settleMove(wt) // (one interrupted: finished first)
		if head, _ := git(wt, "rev-parse", "HEAD"); head == to {
			return nil, "there"
		}
		if !unchanged(wt) {
			return nil, "changed by hand: left be"
		}
		path := moveMark(wt)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, err.Error()
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			f.Close()
			return nil, err.Error()
		}
		if _, err := f.WriteString(to + "\n"); err != nil {
			f.Close()
			_ = os.Remove(path)
			return nil, err.Error()
		}
		return f, ""
	}()
	if mark == nil {
		return why
	}
	defer mark.Close()
	cmd := exec.Command("git", "-C", wt, "checkout", "--quiet", "--detach", to)
	cmd.ExtraFiles = []*os.File{mark} // (the lock held by git too: freshen killed, git still at it, no one settles behind it)
	if err := cmd.Run(); err != nil {
		return "its checkout failed (finished by the next spawn)"
	}
	settle(wt)
	_ = os.Remove(mark.Name())
	return "moved to " + to[:min(12, len(to))]
}

// freshenBehind: agent-freshen on the repository at root, in a process of
// its own (deck or the sweep closing, it goes on)
func freshenBehind(root string) {
	if line := source.Command("agent-freshen", root); line != nil {
		setsid(line...)
	}
}
