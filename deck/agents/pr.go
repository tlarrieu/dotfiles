package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/settings"
	"deck/source"
	"deck/work"
)

// prJob: what an agent-pr task's texts depend on (see texts)
type prJob struct {
	task, repo, number string
	clone              string // where the user pushes from (theirs)
	own                bool   // --prompt: the user's own task
	onIt               bool   // given to the agent on it already
	inPlace            bool   // in a checkout of mine, its head branch's
	head               string // the commit fetched (a fresh worktree's)
	branch, base       string // its head and base branches ("": unknown)
	local              string // the branch its worktree is on, its head's
	unusable           string // why its worktree is on none
	bots, ignored      []string
	watch              string // how its harness waits on a CI job
}

// texts: the rules an agent-pr agent works by (its system prompt, or
// ahead of its task's prompt when given to the agent on it) and its
// task's prompt (--prompt: the user's own, as typed)
func (j prJob) texts(ownPrompt string) (rules, prompt string) {
	fresh := !j.onIt && !j.inPlace
	pullRef := "refs/remotes/pull/" + j.number
	vars := map[string]string{
		"repo": j.repo, "number": j.number, "url": "https://github.com/" + j.repo + "/pull/" + j.number,
		"pull_ref": pullRef, "watch": j.watch, "fence": "```",
		"push_from": "their clone, " + j.clone + " (your worktree goes once you stop; the branch stays, as worktrees share their clone's branches)",
	}
	if j.inPlace {
		vars["push_from"] = "this checkout of theirs"
	}
	if fresh {
		vars["head"] = j.head
		vars["about"] = prText("You work on pull request #$number of $repo ($url), at its latest commit.", vars)
	} else {
		vars["head"] = "<its latest commit: gh pr view --json headRefOid>"
		vars["about"] = prText(aboutMoved, vars)
	}
	vars["about"] += "\n\n" + unstamped

	if j.task == "fix" || j.task == "push" {
		vars["branch"] = orElse(j.branch, "<its head branch, see gh pr view>")
		vars["base"] = orElse(j.base, "<its base branch, see gh pr view>")
		vars["unusable"] = j.unusable
		vars["push"] = "git push origin <the branch you committed on>:$branch"
		switch {
		case !fresh && j.local != "":
			vars["where"], vars["push"] = whereOnBranch, "git push origin $branch"
		case !fresh:
			vars["where"] = whereNotOnBranch
		case j.local != "":
			vars["where"], vars["push"] = whereFastForwarded, "git push origin $branch"
		default:
			vars["where"] = whereDetached
		}
		vars["where"] = prText(vars["where"], vars)
		vars["push"] = prText(vars["push"], vars)
		if len(j.bots) > 0 {
			vars["bots"] = "; and these bots': " + strings.Join(j.bots, ", ")
		}
		if len(j.ignored) > 0 {
			quoted := make([]string, len(j.ignored))
			for i, c := range j.ignored {
				quoted[i] = shellQuoted(c)
			}
			vars["skipped"] = strings.Join(quoted, " ") + " (they have no say on merging), and "
		}
		rules, prompt = fixRules, fixPrompt
		if j.task == "push" {
			rules, prompt = pushRules, pushPrompt
		}
	} else {
		rules, prompt = reviewRules, reviewPrompt
	}
	if j.own {
		rules, prompt = ownRules, ownPrompt
		if j.task == "fix" {
			rules = ownFixRules
		}
	} else {
		prompt = unwrap(prText(prompt, vars))
	}
	return unwrap(prText(rules, vars)), prompt
}

// prText: text's $names (${names}) expanded from vars (none: empty), as
// the script's heredocs had them
func prText(text string, vars map[string]string) string {
	return os.Expand(text, func(name string) string { return vars[name] })
}

// shellQuoted: s single-quoted, as bash's ${s@Q} puts it
func shellQuoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var (
	blank = regexp.MustCompile(`^[[:space:]]*$`)
	item  = regexp.MustCompile(`^[[:space:]]*([0-9]+|[a-z])\. |^[[:space:]]*- `)
)

// unwrap: a text wrapped to be read in the code, a paragraph a line (its
// agent's terminal wraps them to its width): a paragraph ends at a blank
// line; an item (1., a., -) starts a line of its own (as indented), the
// lines under it joining it
func unwrap(text string) string {
	var out []string
	line := ""
	flush := func() {
		if line != "" {
			out = append(out, line)
		}
		line = ""
	}
	for _, l := range strings.Split(text, "\n") {
		switch {
		case blank.MatchString(l):
			flush()
			out = append(out, "")
		case item.MatchString(l):
			flush()
			line = l
		case line == "":
			line = l
		default:
			line += " " + strings.TrimLeft(l, " \t\n\v\f\r")
		}
	}
	flush()
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// worktreeAgent: the session of the live agent working in the checkout at
// dir (the one wanting me the most of them); "" when none
func worktreeAgent(dir string) string {
	wanted, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	wanted, _ = filepath.Abs(wanted)
	all, _ := listed()
	best, rank := "", 0
	for _, a := range all {
		r, _ := readFile(file(a.Get("session")))
		root := r["root"]
		if root == "" || root == "-" {
			continue
		}
		if real, err := filepath.EvalSymlinks(root); err == nil && real == wanted && wants[a.Get("state")] > rank {
			best, rank = a.Get("session"), wants[a.Get("state")]
		}
	}
	return best
}

// nothingToPush: whether a checkout has nothing to commit nor push (none:
// nothing either)
func nothingToPush(dir string) bool {
	if dir == "" {
		return true
	}
	status, _ := git(dir, "status", "--porcelain")
	ahead, _ := git(dir, "rev-list", "-1", "HEAD", "--not", "--remotes")
	return status == "" && ahead == ""
}

// checkedOut: where clone's worktrees have branch checked out ("": nowhere)
func checkedOut(clone, branch string) string {
	list, _ := git(clone, "worktree", "list", "--porcelain")
	at := ""
	for _, l := range strings.Split(list, "\n") {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			at = p
		}
		if l == "branch refs/heads/"+branch {
			return at
		}
	}
	return ""
}

// nothingToFix: whether one of mine has nothing to fix, by merge-queue's
// cache (not in it: no telling)
func nothingToFix(repo, number string) bool {
	out, _ := source.Run("merge-queue", "--cached")
	zero := func(v string) bool { // (- for none: 0)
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

// PR: agent-pr, an agent on a pull request
//
// Its usage: deck help agent-pr (help/text/agent-pr.txt)
func PR(args []string, errs io.Writer) int {
	own, ownPrompt, send, at := false, "", false, ""
	for len(args) > 0 {
		switch args[0] {
		case "--prompt":
			own = true
			if len(args) > 1 {
				ownPrompt = args[1]
				args = args[1:]
			}
			args = args[1:]
			continue
		case "--send":
			send = true
			args = args[1:]
			continue
		case "--in":
			if len(args) > 1 {
				at = args[1]
				args = args[1:]
			}
			args = args[1:]
			continue
		}
		break
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	task, repo, number := arg(0), arg(1), arg(2)
	switch task {
	case "fix", "review", "push":
	default:
		task = ""
	}
	if task == "push" && own {
		task = "" // (its prompt its own)
	}
	if task == "push" {
		send = true // (to the agent on it only)
	}
	if task == "" || repo == "" || number == "" {
		fmt.Fprintln(errs, "Usage: agent-pr [--prompt <prompt> | --send] [--in <dir>] <fix|review|push> <owner/repo> <number>")
		return 2
	}
	if _, err := os.Stat(at); at != "" && os.IsNotExist(err) {
		at = "" // (a stopped agent's, removed since deck read it: as if not given)
	}
	if at != "" {
		top, err := git(at, "rev-parse", "--show-toplevel")
		if err != nil {
			fmt.Fprintln(errs, "agent-pr: not a checkout: "+at)
			return 2
		}
		at = top
	}
	pr := repo + "#" + number
	spawnID()
	spawnMark("agent-pr")
	what := "to " + task
	if own {
		what = "on"
	}

	spawning, session, agentHarness := "", "", ""
	fail := func(why string) int {
		if spawning != "" {
			_ = os.Remove(spawning)
		}
		if session != "" {
			notify(session, agentHarness, "critical", brand(agentHarness, "label"),
				"Prompt not sent to the agent on "+pr+": "+why)
		} else {
			spawnNotify("failed", "Agent "+what+" "+pr+" not started: "+why)
			unspawned(pr, why)
		}
		return 1
	}

	// One spawn on it at a time: from telling whether an agent is on it to
	// marking this one under way (see spawningMark)
	if err := os.MkdirAll(source.AgentsDir(), 0o755); err != nil {
		return fail(err.Error())
	}
	lock, err := os.OpenFile(filepath.Join(source.AgentsDir(), ".spawning.lock"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fail(err.Error())
	}
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
	unlock := func() { _ = lock.Close() }
	defer unlock()

	// An agent on it already, or working where its branch is checked out:
	// it, rather than another one (--in: the one working there only; freed
	// since deck read it: as if not given)
	if at != "" && worktreeAgent(at) == "" && !hold(at) {
		at = ""
	}
	if at == "" {
		session, _ = PRAgent(pr)
	}
	there := func() int {
		notifyAgents("An agent is on " + pr + " already: see the panel, or deck")
		return 0
	}
	if session != "" && !send && ownPrompt == "" {
		return there()
	}
	if session == "" && SpawningNow(pr) {
		notifyAgents("An agent " + what + " " + pr + " is starting already: it shows in the panel once up")
		return 0
	}

	// Where its head branch is checked out here already, if anywhere: its
	// agent works right there
	clone, _ := work.Clone(context.Background(), repo)
	branch, base, headOid, checkout := "", "", "", ""
	if clone != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		out, _ := exec.CommandContext(ctx, "gh", "pr", "view", number, "-R", repo,
			"--json", "headRefName,baseRefName,headRefOid", "--jq", "[.headRefName, .baseRefName, .headRefOid] | @tsv").Output()
		cancel()
		spawnMark("gh-pr-view")
		line, _, _ := strings.Cut(string(out), "\n")
		if fields := strings.Split(line, "\t"); len(fields) == 3 {
			branch, base, headOid = fields[0], fields[1], fields[2]
		}
		if branch != "" {
			checkout = checkedOut(clone, branch)
		}
	}
	if at != "" {
		checkout = at
	} else if checkout != "" {
		// A stopped agent's worktree: its slot held a minute, unless a sweep
		// freed it since (a pool's stays, detached: see free), its branch
		// checked out nowhere then
		if _, held := holdSlot(checkout); !held || checkedOut(clone, branch) != checkout {
			checkout = ""
		}
	}
	if session == "" && checkout != "" {
		session = worktreeAgent(checkout)
		if session != "" && !send && ownPrompt == "" {
			return there()
		}
	}

	clean := func() int {
		if spawning != "" {
			_ = os.Remove(spawning)
		}
		notifyAgents(pr + ": nothing to push")
		return 0
	}

	root := ""
	if session != "" {
		unlock() // (no spawn)
		a, _ := readFile(file(session))
		agentHarness, root = a["harness"], a["root"]
		if task == "push" && nothingToPush(root) {
			return clean()
		}
		if busy, err := Free(session); err != nil {
			told := "its prompt " + what + " " + pr
			if own {
				told = "your prompt on " + pr
			}
			notify(session, agentHarness, "normal", brand(agentHarness, "label"),
				"The agent is "+orElse(busy, "gone")+": "+told+" not sent to it (click to jump to it)")
			return 0
		}
		// Mine: as typed (it has its rules already)
		if own {
			if err := Send(session, ownPrompt); err != nil {
				return fail("its agent wasn't told: " + err.Error())
			}
			return 0
		}
	}

	// Nothing to fix on one of mine, by merge-queue's cache
	if task == "fix" && !own && nothingToFix(repo, number) {
		_ = exec.Command("notify-send", "--app-name=github", "GitHub",
			"Nothing to fix on "+pr+": no conflict, no unresolved review thread, no open comment, no failing CI (refresh with r in deck if that just changed)").Run()
		unspawned(pr, "Nothing to fix: no conflict, no unresolved review thread, no open comment, no failing CI (r refreshes, if that just changed)")
		return 0
	}

	// Its head branch checked out somewhere, no agent there: its agent goes
	// there
	inPlace := ""
	if session == "" {
		inPlace = checkout
	}
	if task == "push" && session == "" && nothingToPush(inPlace) {
		unlock()
		return clean()
	}

	if session == "" {
		// Going ahead: under way, until its agent is up
		spawning = spawningMark(pr)
		_ = os.WriteFile(spawning, nil, 0o644)
		_ = os.Remove(filepath.Join(source.AgentsDir(), ".unspawned."+strings.Replace(pr, "/", ":", 1)))
		unlock()
		spawnNotify("started", "Starting an agent "+what+" "+pr+"…")
	}

	if clone == "" {
		return fail("no clone of " + repo + " in ~/dev or ~/git")
	}
	pullRef := "refs/remotes/pull/" + number
	head := ""
	if session == "" && inPlace == "" {
		// The pull request's latest commit, whichever fork its branch lives
		// in, kept as a remote-tracking ref (a commit it lacks reads as
		// mine, not pushed yet): here already (prefetched for a review, my
		// own branch), as is; else fetched (see fetchPull)
		if !hasCommit(clone, headOid) || exec.Command("git", "-C", clone, "update-ref", pullRef, headOid).Run() != nil {
			if why := fetchPull(clone, pr, number, pullRef); why != "" {
				return fail("could not fetch " + pr + " (" + why + ")")
			}
			spawnMark("fetched")
		}
		head, _ = git(clone, "rev-parse", pullRef)
	}

	job := prJob{task: task, repo: repo, number: number, clone: clone, own: own, onIt: session != "", inPlace: inPlace != "",
		head: head, branch: branch, base: base, watch: "in the background, not by sleeping in the foreground"}
	if w, ok := do(Harness(), "watch"); ok {
		job.watch = w
	}
	s := settings.Load()
	job.bots, job.ignored = s.GitHub.Bots, s.GitHub.IgnoredChecks

	if task == "fix" || task == "push" {
		// Its worktree checks out my local copy of its head branch,
		// fast-forwarded to its latest commit (created when missing): not
		// when it holds commits the pull request doesn't
		onBranch := func(dir string) {
			if current, _ := git(dir, "branch", "--show-current"); branch != "" && current == branch {
				job.local = branch
			}
		}
		has := func(ref string) bool { _, err := git(clone, "show-ref", "--verify", "--quiet", ref); return err == nil }
		switch {
		case inPlace != "":
			onBranch(inPlace)
		case session != "":
			onBranch(root)
		case branch == "":
			job.unusable = "its head branch is unknown (gh pr view failed)"
		case !has("refs/heads/" + branch):
			if _, err := git(clone, "branch", "--quiet", branch, head); err == nil {
				job.local = branch
			}
			if has("refs/remotes/origin/" + branch) {
				_, _ = git(clone, "branch", "--quiet", "--set-upstream-to=origin/"+branch, branch)
			}
		default:
			if _, err := git(clone, "merge-base", "--is-ancestor", "refs/heads/"+branch, head); err == nil {
				if _, err := git(clone, "branch", "--quiet", "--force", branch, head); err == nil {
					job.local = branch
				}
			} else {
				job.unusable = "the local " + branch + " holds commits the pull request doesn't"
			}
		}
		if job.local == "" && session == "" && inPlace == "" && job.unusable == "" {
			job.unusable = branch + " could not be moved to its latest commit"
		}
	}
	rules, prompt := job.texts(ownPrompt)

	// What deck tells of the task's prompt: the task, the pull request
	label := "agent-pr: " + task + " #" + number
	if task == "push" {
		label = "agent-pr: push & resolve #" + number
	}

	// The agent on it (--send): the rules first, as it may have been
	// spawned on another task, then the task
	if session != "" {
		if !own {
			_ = PromptTold(rules+"\n\n"+prompt, label)
		}
		if err := Send(session, rules+"\n\n"+prompt); err != nil {
			return fail("its agent wasn't told: " + err.Error())
		}
		return 0
	}

	// Its first prompt in its mark, for deck to show while it starts
	if !own {
		_ = PromptTold(prompt, label)
	}
	if spawning != "" {
		_ = os.WriteFile(spawning, []byte(prompt+"\n"), 0o644)
	}
	os.Setenv("AGENT_CONTEXT", rules)
	os.Setenv("AGENT_PR", pr)
	if inPlace != "" {
		os.Setenv("AGENT_DIR", inPlace)
		os.Setenv("AGENT_IN_PLACE", "yes")
	} else {
		os.Setenv("AGENT_DIR", clone)
		os.Setenv("AGENT_AT", head)
		os.Setenv("AGENT_BRANCH", job.local)
	}
	return Spawn(prompt, errs)
}

// oid: a full commit id
var oid = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// hasCommit: whether clone has commit id (a full one) already
func hasCommit(clone, id string) bool {
	return oid.MatchString(id) && exec.Command("git", "-C", clone, "cat-file", "-e", id+"^{commit}").Run() == nil
}

// fetchTraces: where a pull request's fetch keeps its traces (git's,
// ssh's) when it fails, a week at most: what it waited on, told
func fetchTraces() string { return filepath.Join(source.StateHome(), "deck", "fetch-traces") }

// fetchPull: pull request pr's latest commit (number's head) fetched from
// origin into ref, a minute at most (its SSH connection: 15 seconds, my
// own ssh command's options kept); "" fetched, else why not: git's error,
// or its timeout, the traces kept said where (see fetchTraces): git's
// timings, its packets (timed), ssh's debug log (where it got to:
// connected, authenticated through the agent, answered)
func fetchPull(clone, pr, number, ref string) string {
	dir := fetchTraces()
	_ = os.MkdirAll(dir, 0o700)
	if old, _ := os.ReadDir(dir); len(old) > 0 { // (those of a week ago: gone)
		for _, e := range old {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 7*24*time.Hour {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	stem := filepath.Join(dir, strings.NewReplacer("/", "_", "#", "_").Replace(pr)+"-"+time.Now().Format("20060102-150405"))
	traces := []string{stem + ".git", stem + ".packets", stem + ".ssh"}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", clone, "fetch", "--quiet", "--no-tags", "origin", "+refs/pull/"+number+"/head:"+ref)
	cmd.Env = append(os.Environ(), "GIT_TRACE2_PERF="+traces[0], "GIT_TRACE_PACKET="+traces[1])
	if os.Getenv("GIT_SSH") == "" { // (an ssh program of mine, not a command: as is)
		// My ssh command (the clone's, the environment's), else ssh, its
		// connection given 15 seconds, its debug log kept (where it got to)
		ssh := cmp.Or(os.Getenv("GIT_SSH_COMMAND"), "ssh")
		if own, _ := git(clone, "config", "core.sshCommand"); own != "" && os.Getenv("GIT_SSH_COMMAND") == "" {
			ssh = own
		}
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND="+ssh+" -o ConnectTimeout=15 -v -E "+traces[2])
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		for _, f := range traces {
			_ = os.Remove(f)
		}
		return ""
	}
	where := "; traces: " + stem + ".{git,packets,ssh}"
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timed out after 60s" + where
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	why := lines[len(lines)-1]
	for _, l := range lines {
		if strings.HasPrefix(l, "fatal: ") || strings.HasPrefix(l, "error: ") {
			why = l
			break
		}
	}
	return strings.TrimSpace(why + where)
}
