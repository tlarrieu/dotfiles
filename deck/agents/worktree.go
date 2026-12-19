package agents

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Worktree: agent-worktree, an isolated git worktree for an agent, on a
// detached HEAD at commit (the repository's HEAD: ""), else checking out
// branch (at commit, checked out nowhere else); a slot reserved for it
// (the TEST_ENV_NUMBER its specs run with), taken as long as the worktree
// exists. Its slot and the worktree (<parent>/<repo>-agents/<repo>-<slot>).
// Slot files: "<worktree> <base commit> [<branch>]", then the repository's
// branches at that time, one a line
//
// Its usage: deck help agent-worktree (help/text/agent-worktree.txt)
func Worktree(repository, commit, branch string) (int, string, error) {
	first, last := 1, 5 // (5 at most, Redis's 16 databases clear: AGENT_SLOTS overrides it, 1-5 say)
	if s := os.Getenv("AGENT_SLOTS"); s != "" {
		a, b, _ := strings.Cut(s, "-")
		first, _ = strconv.Atoi(a)
		last, _ = strconv.Atoi(b)
	}
	root, err := git(repository, "rev-parse", "--show-toplevel")
	if err != nil {
		return 0, "", errors.New("not a git repository: " + repository)
	}
	repo := filepath.Base(root)
	agentsDir := filepath.Join(filepath.Dir(root), repo+"-agents")
	slots := filepath.Join(slotsDir(), repo)
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		return 0, "", err
	}
	if err := os.MkdirAll(slots, 0o755); err != nil {
		return 0, "", err
	}
	// The slots of agents stopped without us noticing freed
	Sweep(0)

	// Spawns serialized: two can't grab the same slot
	lock, err := os.OpenFile(filepath.Join(slots, ".lock"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, "", err
	}
	defer lock.Close()
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)

	slot := 0
	for n := first; n <= last; n++ {
		taken, _ := slotLine(filepath.Join(slots, strconv.Itoa(n)))
		if info, err := os.Stat(taken); taken == "" || err != nil || !info.IsDir() {
			slot = n
			break
		}
	}
	if slot == 0 {
		return 0, "", fmt.Errorf("All %s agent slots are taken (remove some worktrees in %s)", repo, agentsDir)
	}
	worktree := filepath.Join(agentsDir, repo+"-"+strconv.Itoa(slot))
	_, _ = git(root, "worktree", "prune")
	base, err := git(root, "rev-parse", "--verify", orElse(commit, "HEAD")+"^{commit}")
	if err != nil {
		return 0, "", errors.New("no commit " + orElse(commit, "HEAD") + " in " + root)
	}
	add := []string{"-C", root, "worktree", "add", "--quiet", "--detach", worktree, base}
	if branch != "" {
		if at, _ := git(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); at != base {
			return 0, "", fmt.Errorf("Branch %s is not at %s", branch, base)
		}
		add = []string{"-C", root, "worktree", "add", "--quiet", worktree, branch}
	}
	cmd := exec.Command("git", add...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return 0, "", errors.New("git worktree add failed")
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
		return 0, "", err
	}
	return slot, worktree, nil
}
