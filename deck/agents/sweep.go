package agents

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/agentd/wire"
	"deck/source"
)

// slotsDir: the agents' worktree slots, a directory a repository (see
// agent-worktree)
func slotsDir() string { return filepath.Join(source.StateHome(), "agents", "slots") }

// git: git -C dir's output, trimmed of its last line break
func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

// ours: this process and its parents (what runs a sweep, a shell within a
// worktree, say: not its to stop)
func ours() map[int]bool {
	m := map[int]bool{}
	for p := os.Getpid(); p > 1; p = ppid(p) {
		m[p] = true
	}
	return m
}

// processes: those running within worktree dir (their cwd), but ours
func processes(dir string, mine map[int]bool) []int {
	cwds, _ := filepath.Glob("/proc/[0-9]*/cwd")
	var out []int
	for _, c := range cwds {
		target, err := os.Readlink(c)
		if err != nil || target != dir && !strings.HasPrefix(target, dir+"/") {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(c))); err == nil && !mine[pid] {
			out = append(out, pid)
		}
	}
	return out
}

// busyIn: whether an agent runs within worktree dir, whatever its harness
func busyIn(dir string, mine map[int]bool) bool {
	for _, p := range processes(dir, mine) {
		if aliveAs(strconv.Itoa(p), "") {
			return true
		}
	}
	return false
}

// toResume: whether an agent of the daemon's works in worktree dir, not
// running maybe: the daemon, restarted, resumes it
func toResume(dir string) bool {
	return slices.ContainsFunc(wire.AllKept(), func(k wire.Kept) bool { return k.Dir == dir || strings.HasPrefix(k.Dir, dir+"/") })
}

// stopIn: what else runs within worktree dir stopped (killed if still
// there after 2 seconds)
func stopIn(dir string, mine map[int]bool) {
	pids := processes(dir, mine)
	if len(pids) == 0 {
		return
	}
	for _, p := range pids {
		_ = syscall.Kill(p, syscall.SIGTERM)
	}
	for range 4 {
		if len(processes(dir, mine)) == 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	for _, p := range processes(dir, mine) {
		_ = syscall.Kill(p, syscall.SIGKILL)
	}
}

// fresh: whether a slot file was written within the last minute: its
// agent may not run in the worktree yet
func fresh(slot string) bool {
	info, err := os.Stat(slot)
	return err == nil && time.Since(info.ModTime()) < time.Minute
}

// settingUp: whether worktree dir is being set up for its agent, or about
// to (see Setup: it holds this lock the while)
func settingUp(dir string) bool {
	gitDir, _ := git(dir, "rev-parse", "--absolute-git-dir")
	if info, err := os.Stat(gitDir + "/agent-setup.pending"); err == nil && time.Since(info.ModTime()) < setupPendingFor {
		return true
	}
	lock := gitDir + "/agent-setup.lock"
	if _, err := os.Stat(lock); err != nil {
		return false
	}
	f, err := os.Open(lock)
	if err != nil {
		return true
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return true
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

// prOf: the pull request agent-pr spawned the agent of worktree dir on
// ("": none)
func prOf(dir string) string {
	gitDir, err := git(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(gitDir + "/agent-pr")
	return strings.TrimRight(string(b), "\n")
}

// onPR: whether a worktree of clone works on pull request pr
func onPR(clone, pr string) bool {
	list, _ := git(clone, "worktree", "list", "--porcelain")
	for _, l := range strings.Split(list, "\n") {
		if dir, ok := strings.CutPrefix(l, "worktree "); ok && prOf(dir) == pr {
			return true
		}
	}
	return false
}

var slotName = regexp.MustCompile(`^[0-9]+$`)

// Sweep: agent-sweep, the slots of stopped agents freed (whatever else
// runs in their worktrees stopped with them): a pool worktree kept for the
// next agent, overflow's removed (see free). Those holding uncommitted changes,
// or commits on no branch, kept (told once); so are the branches the agent
// committed on, those there before it. A pull request's head ref goes with
// the last worktree on it. wait: how long processes get to exit; a
// worktree skipped as just set up, swept again once its minute is over
//
// Its usage: deck help agent-sweep (help/text/agent-sweep.txt)
func Sweep(wait time.Duration) {
	deadline := time.Now().Add(wait)
	mine := ours()
	again := false
	repos, _ := filepath.Glob(filepath.Join(slotsDir(), "*"))
	sort.Strings(repos)
	for _, repo := range repos {
		if info, err := os.Stat(repo); err != nil || !info.IsDir() || strings.HasPrefix(filepath.Base(repo), ".") {
			continue
		}
		slots, _ := filepath.Glob(filepath.Join(repo, "[0-9]*"))
		sort.Strings(slots)
		for _, slot := range slots {
			if !slotName.MatchString(filepath.Base(slot)) {
				continue // (not the .kept markers)
			}
			worktree, base := slotLine(slot)
			if info, err := os.Stat(worktree); worktree == "" || err != nil || !info.IsDir() {
				_ = os.Remove(slot)
				_ = os.Remove(slot + ".kept")
				_ = os.Remove(slot + ".held")
				continue
			}
			if fresh(slot) {
				again = true
				continue
			}
			if settingUp(worktree) || held(slot) || toResume(worktree) { // (neovim in it, t's: see Hold)
				continue
			}
			idle := true
			for busyIn(worktree, mine) {
				if !time.Now().Before(deadline) {
					idle = false
					break
				}
				time.Sleep(500 * time.Millisecond)
			}
			if !idle {
				continue
			}
			freeKept(slot, worktree, base, mine, false)
		}
	}
	// Closed within a minute of its spawn: swept once no longer fresh,
	// unless an agent runs there by then
	if again && wait != 0 {
		time.Sleep(61 * time.Second)
		Sweep(0)
	}
}

// freeKept: slot freed (see free), unless its worktree holds uncommitted
// changes or commits on no branch: kept then, told once. release: neovim
// over in it (see Hold), its slot freed at once, however fresh
func freeKept(slot, worktree, base string, mine map[int]bool, release bool) {
	common, _ := git(worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	primary := filepath.Dir(common)
	kept := ""
	if status, err := git(worktree, "status", "--porcelain"); err != nil {
		return // (not told: not taken for clean; the next sweep's)
	} else if status != "" {
		kept = "uncommitted changes"
	} else if branch, _ := git(worktree, "branch", "--show-current"); branch == "" {
		if n, _ := git(worktree, "rev-list", "--count", "HEAD", "^"+base, "--not", "--branches"); n != "0" {
			kept = "commits on no branch"
		}
	}
	if kept != "" {
		if _, err := os.Stat(slot + ".kept"); err != nil {
			whose := "of a stopped agent"
			if _, err := os.Stat(slot + ".held"); err == nil {
				whose = "t opened neovim in"
			}
			notifyAgents("Kept the worktree " + whose + ", as it holds " + kept + ": " + worktree)
			touch(slot + ".kept")
		}
		return
	}
	// Spawns must not grab the slot while we free it
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(slot), ".lock"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	defer lock.Close()
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	free(slot, worktree, base, primary, mine, release)
}

// free: a stopped agent's slot freed (under the slots' lock): a pool
// worktree kept, idle, on a detached HEAD; overflow's removed. release:
// however fresh (see freeKept)
func free(slot, worktree, base, primary string, mine map[int]bool, release bool) {
	if fresh(slot) && !release || settingUp(worktree) || busyIn(worktree, mine) || held(slot) || toResume(worktree) {
		return // (taken again while we waited)
	}
	branch, _ := git(worktree, "branch", "--show-current")
	pr := prOf(worktree)
	stopIn(worktree, mine)
	n, _ := strconv.Atoi(filepath.Base(slot))
	if pooled(n) {
		// Kept for the next agent: its branch let go (free to check out
		// elsewhere, deleted below if empty), its pull request forgotten
		if branch != "" {
			if _, err := git(worktree, "checkout", "--quiet", "--detach"); err != nil {
				return
			}
		}
		if gitDir, err := git(worktree, "rev-parse", "--absolute-git-dir"); err == nil {
			_ = os.Remove(gitDir + "/agent-pr")
		}
	} else {
		remove := exec.Command("git", "-C", primary, "worktree", "remove", worktree)
		remove.Stderr = os.Stderr
		if remove.Run() != nil {
			return
		}
	}
	// Its pull request's head, fetched for it, unless another worktree
	// still works on it
	if pr != "" && !onPR(primary, pr) {
		_, _ = git(primary, "update-ref", "-d", "refs/remotes/pull/"+pr[strings.LastIndex(pr, "#")+1:])
	}
	// Its own branch (made after its slot), left with nothing on it. Not
	// one there before it: its slot lists them (slots older than that
	// list tell none: kept)
	before := slotBranches(slot)
	if branch != "" && before != nil && !slices.Contains(before, branch) {
		if n, _ := git(primary, "rev-list", "--count", base+".."+branch); n == "0" {
			_, _ = git(primary, "branch", "--quiet", "-D", branch)
		}
	}
	_ = os.Remove(slot)
	_ = os.Remove(slot + ".kept")
	_ = os.Remove(slot + ".held")
	if pooled(n) {
		freshenBehind(primary) // (idle: moved to the target behind, for the next agent)
	}
	// What it held is gone: local work's cache too
	if line := source.Command("local-work"); line != nil {
		setsid(line...)
	}
}

// slotOf: whether dir is the worktree a slot names (an agent worktree)
func slotOf(dir string) bool {
	if dir == "" || dir == "-" {
		return false
	}
	slots, _ := filepath.Glob(filepath.Join(slotsDir(), "*", "[0-9]*"))
	for _, slot := range slots {
		if wt, _ := slotLine(slot); slotName.MatchString(filepath.Base(slot)) && wt == dir {
			return true
		}
	}
	return false
}

// slotLine: a slot file's worktree and base commit (its first line)
func slotLine(slot string) (worktree, base string) {
	f, err := os.Open(slot)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if sc.Scan() {
		w := strings.Fields(sc.Text())
		for len(w) < 2 {
			w = append(w, "")
		}
		return w[0], w[1]
	}
	return "", ""
}

// slotBranches: the repository's branches as its slot was taken (nil: an
// older slot, telling none)
func slotBranches(slot string) []string {
	b, err := os.ReadFile(slot)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) < 2 {
		return nil
	}
	return lines[1:]
}

// notifyAgents: a notification about agents in general (no session's),
// under the default harness's branding
func notifyAgents(body string) {
	h := Harness()
	args := []string{"--app-name=agents"}
	if icon := brand(h, "icon"); icon != "" {
		args = append(args, "--icon="+icon)
	}
	_ = exec.Command("notify-send", append(args, brand(h, "label"), body)...).Run()
}
