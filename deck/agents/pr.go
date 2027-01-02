package agents

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"deck/agentd/wire"
	"deck/source"
	"deck/work"
)

type prJob struct {
	task, repo, number string
	clone              string // where the user pushes from
	own                bool   // --prompt: the user's own task
	onIt               bool   // given to the agent on it already
	inPlace            bool   // in a checkout of mine, its head branch's
	head               string // the commit fetched (a fresh worktree's)
	branch, base       string // its head and base branches ("": unknown)
	local              string // the branch its worktree is on, its head's
	unusable           string // why its worktree is on none
	bots, ignored      []string
	watch              string
}

// texts: the rules an agent-pr agent works by (its system prompt, or ahead
// of the task's prompt when it's given to the agent on it), and the task's
// prompt (--prompt: the user's own, as typed)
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
		vars["branch"] = cmp.Or(j.branch, "<its head branch, see gh pr view>")
		vars["base"] = cmp.Or(j.base, "<its base branch, see gh pr view>")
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

// prText: text's ${names} expanded from vars; one missing from vars is empty
func prText(text string, vars map[string]string) string {
	return os.Expand(text, func(name string) string { return vars[name] })
}

func shellQuoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var (
	blank = regexp.MustCompile(`^[[:space:]]*$`)
	item  = regexp.MustCompile(`^[[:space:]]*([0-9]+|[a-z])\. |^[[:space:]]*- `)
)

// unwrap: a paragraph becomes a line, as the terminal wraps it to its width;
// a blank line ends one. An item (1., a., -) starts a line of its own, the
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

// worktreeAgent: the one wanting me most of those in the checkout at dir;
// "": none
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

// onLinear: a ticket's or a project's key, not a pull request's
func onLinear(row string) bool {
	return strings.HasPrefix(row, "linear:") || strings.HasPrefix(row, "project:")
}

// forTicket: whether session was started for a ticket or a project: on it, not on the pull
// request whose branch it has checked out
func forTicket(session string) bool {
	a, _ := readFile(file(session))
	return onLinear(a["pr"])
}

// stepAside: dir's worktree taken off branch, for pr's agent to be on it, by a
// command its agent is told of, with no turn for it. Only between turns, all
// committed and pushed: else false, and it's left as it is
func stepAside(session, dir, branch, pr string) bool {
	between := func() bool {
		all, err := listed()
		return err == nil && slices.ContainsFunc(all, func(a source.Record) bool {
			return a.Get("session") == session && (a.Get("state") == "done" || a.Get("state") == "idle")
		})
	}
	status, err := git(dir, "status", "--porcelain")
	ahead, aheadErr := git(dir, "rev-list", "-1", "HEAD", "--not", "--remotes")
	if err != nil || aheadErr != nil || status != "" || ahead != "" || !InDaemon(session) || !between() {
		return false
	}
	why := "Another agent now works on " + pr + ", on its branch " + branch + ": this worktree is off it, its files unchanged. " +
		"Do not commit on this detached HEAD, nor switch back to that branch while the other agent has it: " +
		"for more work, fetch, then create a branch of its own (git switch -c <name> <start>)."
	if wire.Do(wire.Request{Do: "shell", Agent: session, Prompt: "git switch --detach && echo " + shellQuoted(why)}) != nil {
		return false
	}
	for range 50 { // it answers once started, not done
		if current, err := git(dir, "branch", "--show-current"); err == nil && current == "" {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// nothingToPush: nothing to commit nor push; none: nothing either
func nothingToPush(dir string) bool {
	if dir == "" {
		return true
	}
	status, _ := git(dir, "status", "--porcelain")
	ahead, _ := git(dir, "rev-list", "-1", "HEAD", "--not", "--remotes")
	return status == "" && ahead == ""
}

func checkedOut(clone, branch string) string {
	for _, w := range work.Worktrees(context.Background(), clone) {
		if branch != "" && w.Branch == branch {
			return w.Dir
		}
	}
	return ""
}

var oid = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func hasCommit(clone, id string) bool {
	return oid.MatchString(id) && exec.Command("git", "-C", clone, "cat-file", "-e", id+"^{commit}").Run() == nil
}

// fetchTraces: where a failed fetch keeps its traces (git's, ssh's), a week
// at most
func fetchTraces() string { return filepath.Join(source.StateHome(), "deck", "fetch-traces") }

// fetchPull: pr's latest commit fetched from origin into ref, a minute at
// most. "": fetched; else why not, with the traces kept: git's timings, its
// packets, ssh's debug log (how far it got)
func fetchPull(clone, pr, number, ref string) string {
	dir := fetchTraces()
	_ = os.MkdirAll(dir, 0o700)
	if old, _ := os.ReadDir(dir); len(old) > 0 { // those of a week ago: gone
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
	if os.Getenv("GIT_SSH") == "" { // an ssh program of mine, not a command: as is
		// My ssh command (the clone's, the environment's), else ssh, its
		// connection given 15 seconds, its debug log kept to show how far it
		// got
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
