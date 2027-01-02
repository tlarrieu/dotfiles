package agents

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/settings"
	"deck/source"
	"deck/work"
)

// prAsk: what agent-pr is asked
type prAsk struct {
	task, repo, number string
	own                bool // --prompt: the user's own task, as typed
	prompt             string
	send               bool   // to the agent on it, if any
	in                 string // the checkout to work in
}

// parsePR: false: bad usage
func parsePR(args []string) (a prAsk, ok bool) {
options:
	for len(args) > 0 {
		switch args[0] {
		case "--prompt":
			a.own = true
			if len(args) > 1 {
				a.prompt = args[1]
				args = args[1:]
			}
		case "--send":
			a.send = true
		case "--in":
			if len(args) > 1 {
				a.in = args[1]
				args = args[1:]
			}
		default:
			break options
		}
		args = args[1:]
	}
	if len(args) < 3 || args[1] == "" || args[2] == "" {
		return a, false
	}
	a.task, a.repo, a.number = args[0], args[1], args[2]
	switch a.task {
	case "fix", "review":
		return a, true
	case "push":
		a.send = true // to the agent on it only
		return a, !a.own
	}
	return a, false
}

// tells: an agent on it already is told, not only pointed at
func (a prAsk) tells() bool { return a.send || a.prompt != "" }

// commits: its agent may commit: on the pull request's branch, best
func (a prAsk) commits() bool { return a.task == "fix" || a.task == "push" }

// prRun: an agent-pr under way, what it finds out filled in as it goes
type prRun struct {
	prAsk
	pr, what string // what: to fix, on…: for what I'm told

	session, harness, root string // the agent on it, "": none
	clone                  string
	branch, base, headOid  string // as GitHub tells, "": unknown
	checkout               string // where a new agent goes, its branch there; "": a worktree of its own
	taken                  string // where its ticket's agent has its branch

	lock     *os.File
	spawning string // its mark: under way, until its agent is up
}

// PR: an agent on a pull request (deck agent pr): the one on it already told,
// else a new one
func PR(args []string, errs io.Writer) int {
	ask, ok := parsePR(args)
	if !ok {
		fmt.Fprintln(errs, "Usage: agent-pr [--prompt <prompt> | --send] [--in <dir>] <fix|review|push> <owner/repo> <number>")
		return 2
	}
	if _, err := os.Stat(ask.in); ask.in != "" && os.IsNotExist(err) {
		ask.in = "" // a stopped agent's, removed since deck read it: as if not given
	}
	if ask.in != "" {
		top, err := git(ask.in, "rev-parse", "--show-toplevel")
		if err != nil {
			fmt.Fprintln(errs, "agent-pr: not a checkout: "+ask.in)
			return 2
		}
		ask.in = top
	}
	spawnID()
	spawnMark("agent-pr")
	r := &prRun{prAsk: ask, pr: ask.repo + "#" + ask.number, what: "to " + ask.task}
	if r.own {
		r.what = "on"
	}

	if err := r.lockSpawns(); err != nil {
		return r.fail(err.Error())
	}
	defer r.unlock()
	if r.find() {
		return 0
	}
	if r.session != "" {
		r.unlock() // no spawn
		return r.tellAgent()
	}
	return r.start()
}

// lockSpawns: one agent-pr at a time looks for an agent, till its mark tells
// it starts one
func (r *prRun) lockSpawns() error {
	if err := os.MkdirAll(source.AgentsDir(), 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(source.AgentsDir(), ".spawning.lock"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	r.lock = lock
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	return nil
}

func (r *prRun) unlock() { _ = r.lock.Close() }

func (r *prRun) fail(why string) int {
	if r.spawning != "" {
		_ = os.Remove(r.spawning)
	}
	if r.session != "" {
		notify(r.session, r.harness, "critical", brand(r.harness, "label"),
			"Prompt not sent to the agent on "+r.pr+": "+why)
	} else {
		spawnNotify("failed", "Agent "+r.what+" "+r.pr+" not started: "+why)
		unspawned(r.pr, why)
	}
	return 1
}

// find: the agent on it already, or working where its branch is checked out:
// that one, rather than another (--in: the one working there only). Else
// where a new one goes. over: it's there, or starting: told, nothing to do
func (r *prRun) find() (over bool) {
	there := func() bool {
		if r.session == "" || r.tells() {
			return false
		}
		notifyAgents("An agent is on " + r.pr + " already: see the panel, or deck")
		return true
	}
	if r.in != "" && worktreeAgent(r.in) == "" && !hold(r.in) {
		r.in = ""
	}
	if r.in == "" {
		r.session, _ = PRAgent(r.pr)
	}
	if there() {
		return true
	}
	if r.session == "" && SpawningNow(r.pr) {
		notifyAgents("An agent " + r.what + " " + r.pr + " is starting already: it shows in the panel once up")
		return true
	}

	r.clone, _ = work.Clone(context.Background(), r.repo)
	if r.clone != "" {
		r.view()
	}
	r.place()
	if r.session == "" && r.checkout != "" {
		r.session = worktreeAgent(r.checkout)
		return there()
	}
	return false
}

// view: its branches and latest commit, as GitHub tells
func (r *prRun) view() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "gh", "pr", "view", r.number, "-R", r.repo,
		"--json", "headRefName,baseRefName,headRefOid", "--jq", "[.headRefName, .baseRefName, .headRefOid] | @tsv").Output()
	spawnMark("gh-pr-view")
	line, _, _ := strings.Cut(string(out), "\n")
	if fields := strings.Split(line, "\t"); len(fields) == 3 {
		r.branch, r.base, r.headOid = fields[0], fields[1], fields[2]
	}
}

// place: where its head branch is checked out here already, if anywhere: its
// agent works right there
func (r *prRun) place() {
	if r.in != "" {
		r.checkout = r.in
		return
	}
	if r.branch != "" {
		r.checkout = checkedOut(r.clone, r.branch)
	}
	if r.checkout == "" {
		return
	}
	// Its ticket's agent there: this one in a worktree of its own. Git has a
	// branch checked out once at most: off it, unless that agent steps aside
	if r.session == "" && r.task != "push" && forTicket(worktreeAgent(r.checkout)) {
		r.taken, r.checkout = r.checkout, ""
		return
	}
	// A stopped agent's worktree: its slot held a minute, unless a sweep
	// freed it since. A pool's stays, detached; its branch checked out
	// nowhere then
	if _, held := holdSlot(r.checkout); !held || checkedOut(r.clone, r.branch) != r.checkout {
		r.checkout = ""
	}
}

// clean: dir holds nothing to push: told
func (r *prRun) clean(dir string) bool {
	if r.task != "push" || !nothingToPush(dir) {
		return false
	}
	notifyAgents(r.pr + ": nothing to push")
	return true
}

// nothingToFix: by merge-queue's cache; not in it: no telling
func nothingToFix(repo, number string) bool {
	out, _ := source.Run("merge-queue", "--cached")
	zero := func(v string) bool { // - for none: 0
		if rest, ok := strings.CutPrefix(v, "-"); ok {
			v = "0" + rest
		}
		n, err := strconv.Atoi(v)
		return err == nil && n == 0
	}
	for _, r := range source.Parse(out) {
		if r["repo"] == repo && r["number"] == number {
			return zero(r["threads"]) && zero(r["comments"]) && r["ci"] != "FAILURE" && r["review"] != "CONFLICT"
		}
	}
	return false
}

// fixed: nothing to fix: told
func (r *prRun) fixed() bool {
	if r.task != "fix" || r.own || !nothingToFix(r.repo, r.number) {
		return false
	}
	_ = exec.Command("notify-send", "--app-name=github", "GitHub",
		"Nothing to fix on "+r.pr+": no conflict, no unresolved review thread, no open comment, no failing CI (refresh with r in deck if that just changed)").Run()
	unspawned(r.pr, "Nothing to fix: no conflict, no unresolved review thread, no open comment, no failing CI (r refreshes, if that just changed)")
	return true
}

// tellAgent: the agent on it: my prompt as typed, as it has its rules
// already; else the rules, as it may have been spawned on another task, then
// the task
func (r *prRun) tellAgent() int {
	a, _ := readFile(file(r.session))
	r.harness, r.root = a["harness"], a["root"]
	if r.clean(r.root) {
		return 0
	}
	if busy, err := Free(r.session); err != nil {
		told := "its prompt " + r.what + " " + r.pr
		if r.own {
			told = "your prompt on " + r.pr
		}
		notify(r.session, r.harness, "normal", brand(r.harness, "label"),
			"The agent is "+cmp.Or(busy, "gone")+": "+told+" not sent to it (click to jump to it)")
		return 0
	}
	text := r.prompt
	if !r.own {
		if r.fixed() {
			return 0
		}
		if r.clone == "" {
			return r.fail(r.noClone())
		}
		job := r.job()
		job.onIt = true
		if r.commits() {
			job.local = r.branchIn(r.root)
		}
		rules, prompt := job.texts("")
		text = rules + "\n\n" + prompt
		_ = PromptTold(text, r.label())
	}
	if err := Send(r.session, text); err != nil {
		return r.fail("its agent wasn't told: " + err.Error())
	}
	return 0
}

func (r *prRun) noClone() string { return "no clone of " + r.repo + " in ~/dev or ~/git" }

// label: what deck shows its prompt as
func (r *prRun) label() string {
	if r.task == "push" {
		return "agent-pr: push & resolve #" + r.number
	}
	return "agent-pr: " + r.task + " #" + r.number
}

func (r *prRun) job() prJob {
	s := settings.Load()
	job := prJob{task: r.task, repo: r.repo, number: r.number, clone: r.clone, own: r.own, branch: r.branch, base: r.base,
		bots: s.GitHub.Bots, ignored: s.GitHub.IgnoredChecks, watch: "in the background, not by sleeping in the foreground"}
	if w, ok := do(Harness(), "watch"); ok {
		job.watch = w
	}
	return job
}

// branchIn: its head branch if dir is on it, else ""
func (r *prRun) branchIn(dir string) string {
	if current, _ := git(dir, "branch", "--show-current"); current == r.branch {
		return r.branch
	}
	return ""
}

// start: a new agent
func (r *prRun) start() int {
	if r.fixed() {
		return 0
	}
	if r.clean(r.checkout) {
		return 0
	}
	r.spawning = spawningMark(r.pr)
	_ = os.WriteFile(r.spawning, nil, 0o644)
	_ = source.DismissUnspawned(r.pr)
	r.unlock() // the rest is slow
	spawnNotify("started", "Starting an agent "+r.what+" "+r.pr+"…")

	if r.clone == "" {
		return r.fail(r.noClone())
	}
	head := ""
	if r.checkout == "" {
		var why string
		if head, why = r.fetchHead(); why != "" {
			return r.fail("could not fetch " + r.pr + " (" + why + ")")
		}
	}
	job := r.job()
	job.inPlace, job.head = r.checkout != "", head
	switch {
	case r.commits() && job.inPlace:
		job.local = r.branchIn(r.checkout)
	case r.commits():
		job.local, job.unusable = r.ownBranch(head)
	}
	rules, prompt := job.texts(r.prompt)

	// For deck to show while it starts
	if !r.own {
		_ = PromptTold(prompt, r.label())
	}
	_ = os.WriteFile(r.spawning, []byte(prompt+"\n"), 0o644)
	os.Setenv("AGENT_CONTEXT", rules)
	os.Setenv("AGENT_PR", r.pr)
	if job.inPlace {
		os.Setenv("AGENT_DIR", r.checkout)
		os.Setenv("AGENT_IN_PLACE", "yes")
	} else {
		os.Setenv("AGENT_DIR", r.clone)
		os.Setenv("AGENT_AT", head)
		os.Setenv("AGENT_BRANCH", job.local)
	}
	return Spawn(prompt)
}

// fetchHead: its latest commit, whichever fork its branch lives in, kept as a
// remote-tracking ref. A commit it lacks reads as mine, not pushed yet: here
// already (prefetched for a review, my own branch), as is; else fetched. why:
// it couldn't be
func (r *prRun) fetchHead() (head, why string) {
	ref := "refs/remotes/pull/" + r.number
	if !hasCommit(r.clone, r.headOid) || exec.Command("git", "-C", r.clone, "update-ref", ref, r.headOid).Run() != nil {
		if why := fetchPull(r.clone, r.pr, r.number, ref); why != "" {
			return "", why
		}
		spawnMark("fetched")
	}
	head, _ = git(r.clone, "rev-parse", ref)
	return head, ""
}

// ownBranch: my local copy of its head branch, for its worktree to check out:
// fast-forwarded to head (created when missing), not when it holds commits
// the pull request doesn't. unusable: why there's none
func (r *prRun) ownBranch(head string) (local, unusable string) {
	has := func(ref string) bool {
		_, err := git(r.clone, "show-ref", "--verify", "--quiet", ref)
		return err == nil
	}
	moved := func(args ...string) bool {
		_, err := git(r.clone, append([]string{"branch", "--quiet"}, args...)...)
		return err == nil
	}
	if r.taken != "" && !stepAside(worktreeAgent(r.taken), r.taken, r.branch, r.pr) {
		return "", "its ticket's agent has " + r.branch + " checked out, in " + r.taken + ", at work or with changes not pushed"
	}
	if r.branch == "" {
		return "", "its head branch is unknown (gh pr view failed)"
	}
	// A worktree removed by hand holds its branch till then
	_, _ = git(r.clone, "worktree", "prune")
	ok := false
	if has("refs/heads/" + r.branch) {
		if _, err := git(r.clone, "merge-base", "--is-ancestor", "refs/heads/"+r.branch, head); err != nil {
			return "", "the local " + r.branch + " holds commits the pull request doesn't"
		}
		ok = moved("--force", r.branch, head)
	} else {
		ok = moved(r.branch, head)
		if has("refs/remotes/origin/" + r.branch) {
			moved("--set-upstream-to=origin/"+r.branch, r.branch)
		}
	}
	if !ok {
		return "", r.branch + " could not be moved to its latest commit"
	}
	return r.branch, ""
}
