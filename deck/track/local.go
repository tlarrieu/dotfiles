package track

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/settings"
	"deck/source"
	"deck/work"
)

// mergedKept: how old a merged branch's last commit is before it's deleted
const mergedKept = 24 * time.Hour

func init() { Trackers["local-work"] = localWork }

const localHeader = "#repo\tclone\tbranch\tworktree\tupstream\tahead\tchanges\tagent\tkept\ttime\tlines\tof\ttip\tredone"

// localWork: work lying on this machine, in the watched repositories' clones
// and worktrees: branches with commits not pushed, worktrees with
// uncommitted changes, detached ones with commits on no branch, stopped
// agents' kept worktrees, branches pushed as they are (but merged ones)
func localWork(t *T, args []string) int {
	state := source.StateHome()
	t.Dir = filepath.Join(state, "github", "local-work")
	t.Cache = t.File("work.tsv")
	verdictsFile := t.File("squashed")
	_ = os.MkdirAll(t.Dir, 0o755)
	if _, ok := t.Repos("local-work", "Local work not watched"); !ok {
		return 2
	}
	if _, err := os.Stat(t.Cache); err == nil && len(args) > 0 && args[0] == "--cached" {
		t.PrintCache()
		return 0
	}
	lock, ok := flock(t.File(".lock"), 30e9)
	if !ok {
		t.PrintCache()
		return 0
	}
	defer lock.Close()
	ctx := t.Ctx()

	// Agents by the project they run in: a worktree's directory name
	agentIn, agentStateIn := map[string]string{}, map[string]string{}
	if out, err := agentList(); err == nil || len(out) > 0 {
		for _, r := range source.Parse(out) {
			agentIn[r["project"]], agentStateIn[r["project"]] = r["session"], r["state"]
		}
	}

	// Agent worktrees' base commits, from their slot; the kept ones
	baseOf, kept, agentWorktree := map[string]string{}, map[string]bool{}, map[string]bool{}
	slots, _ := filepath.Glob(filepath.Join(state, "agents", "slots", "*", "[0-9]*"))
	for _, slot := range slots {
		if info, err := os.Stat(slot); err != nil || !info.Mode().IsRegular() {
			continue
		}
		first := func(f string) []string {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil
			}
			line, _, _ := strings.Cut(string(b), "\n")
			return strings.Fields(line)
		}
		if strings.HasSuffix(slot, ".kept") {
			if w := first(strings.TrimSuffix(slot, ".kept")); len(w) > 0 {
				kept[w[0]] = true
			}
		} else if w := first(slot); len(w) > 0 {
			baseOf[w[0]] = ""
			if len(w) > 1 {
				baseOf[w[0]] = w[1]
			}
			agentWorktree[w[0]] = true
		}
	}

	// Squash verdicts: <tip> merged, or <tip> <default's tip> not (looked for
	// up to there); this run's only kept. Diffs without context (-U0): it
	// changes with what's merged before.
	known, used := map[string]string{}, map[string]string{}
	for _, l := range Lines(verdictsFile) {
		if tip, verdict, _ := strings.Cut(strings.TrimLeft(l, " \t"), " "); tip != "" {
			known[tip] = strings.TrimSpace(verdict)
		}
	}
	squashed := func(clone, ref, onto string) bool {
		tip, _ := gitOut(ctx, clone, "rev-parse", ref)
		to, _ := gitOut(ctx, clone, "rev-parse", onto)
		verdict := known[tip]
		if verdict != "merged" && verdict != to+" not" {
			was := verdict
			verdict = to + " not"
			if base, err := gitOut(ctx, clone, "merge-base", to, tip); err == nil {
				from := base
				if seen, ok := strings.CutSuffix(was, " not"); ok {
					if _, err := gitOut(ctx, clone, "merge-base", "--is-ancestor", seen, to); err == nil {
						from = seen
					}
				}
				diff, failed := gitRaw(ctx, clone, nil, "diff", "-U0", base, tip)
				mine := patchIDs(ctx, diff)
				if len(mine) > 0 && mine[0] != "" {
					var log string
					log, failed = gitRaw(ctx, clone, nil, "log", "-p", "-U0", "--format=commit %H", from+".."+to)
					if slices.Contains(patchIDs(ctx, log), mine[0]) {
						verdict = "merged"
					}
				}
				if failed != nil || ctx.Err() != nil { // not looked at whole: again next time
					used[tip] = was
					return false
				}
			}
			known[tip] = verdict
		}
		used[tip] = verdict
		return verdict == "merged"
	}

	// The head branches of my pull requests merged lately, as GitHub told
	// merge-queue: <repo>\t<branch>, its last commit then
	mergedHead := map[string]string{}
	for _, l := range Lines(filepath.Join(state, "github", "merge-queue", "merged-heads")) {
		if f := strings.SplitN(l, "\t", 3); len(f) == 3 && f[2] != "" {
			mergedHead[f[0]+"\t"+f[1]] = f[2]
		}
	}

	var rows []string
	// Deleted, not told yet: kept in a file, a run killed told by the next
	untoldFile := t.File("untold")
	untold := Lines(untoldFile) // <repo>\t<clone>\t<branch>
	deleteMerged := func(repo, clone, branch, tip string) {
		was := untold
		untold = append(slices.Clone(was), strings.Join([]string{repo, clone, branch}, "\t"))
		if Replace(untoldFile, strings.Join(untold, "\n")+"\n") != nil || work.DeleteBranch(ctx, clone, branch, tip) != nil {
			untold = was
		}
	}
	counted := map[string]*changes{}
	add := func(repo, clone, branch, where, upstream, ahead string, count int, at string, split ...string) {
		if c := counted[where]; where != "-" && c != nil && c.at > 0 {
			if n, _ := strconv.ParseInt(at, 10, 64); c.at > n {
				at = strconv.FormatInt(c.at, 10)
			}
		}
		if at == "" {
			at = "-"
		}
		agent := "-"
		if a := agentIn[filepath.Base(where)]; where != "-" && a != "" {
			agent = a
		}
		k := "-"
		if kept[where] {
			k = "yes"
		}
		lines := "-"
		if c := counted[where]; where != "-" && c != nil && c.count > 0 {
			lines = fmt.Sprintf("%d/%d/%d", c.lines.Added, c.lines.Changed, c.lines.Removed)
		}
		if split == nil {
			split = []string{"-", "-", "-"}
		}
		rows = append(rows, strings.Join(append([]string{at, repo, clone, branch, where, upstream, ahead, strconv.Itoa(count), agent, k, at, lines}, split...), "\t"))
	}
	changesOf := func(where string) int {
		if c := counted[where]; c != nil {
			return c.count
		}
		return 0
	}

	for _, repo := range settings.Load().GitHub.Repos {
		clone, err := work.Clone(ctx, repo)
		if err != nil {
			continue
		}
		def, _ := gitOut(ctx, clone, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
		def = strings.TrimPrefix(def, "origin/")
		if def == "" {
			def = "master"
		}

		checkedOut := map[string]string{}
		var detached []string
		list, _ := gitOut(ctx, clone, "worktree", "list", "--porcelain")
		wt, head, behind := "", "", false
		tip, _ := gitOut(ctx, clone, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/HEAD^{commit}")
		for _, l := range strings.Split(list, "\n") {
			key, value, _ := strings.Cut(strings.TrimLeft(l, " \t"), " ")
			value = strings.TrimLeft(value, " \t")
			switch key {
			case "worktree":
				wt = value
			case "HEAD":
				head = value
			case "branch":
				checkedOut[strings.TrimPrefix(value, "refs/heads/")] = wt
			case "detached":
				if !idleAgentWorktree(clone, wt, agentWorktree) {
					detached = append(detached, wt)
				} else if tip != "" && head != tip && filepath.Dir(filepath.Dir(wt)) == filepath.Dir(clone) {
					behind = true
				}
			}
		}
		// Idle agent worktrees behind origin's default branch: moved there
		// behind
		if line := source.Command("agent-freshen", clone); behind && line != nil {
			_ = exec.Command("setsid", append([]string{"-f"}, line...)...).Run()
		}
		wanted := slices.Clone(detached)
		for b, w := range checkedOut {
			if b != def {
				wanted = append(wanted, w)
			}
		}
		countChanges(ctx, wanted, counted, func(where string) bool {
			s := agentStateIn[filepath.Base(where)]
			return agentWorktree[where] && (s == "done" || s == "idle")
		})

		var tips map[string][]string
		refs, _ := gitOut(ctx, clone, "for-each-ref", "refs/heads", "--format=%(refname:lstrip=2)%1f%(upstream)%1f%(upstream:track)%1f%(objectname)%1f%(committerdate:unix)")
		for _, l := range strings.Split(refs, "\n") {
			if l == "" {
				continue
			}
			f := strings.SplitN(l, "\x1f", 5)
			for len(f) < 5 {
				f = append(f, "")
			}
			branch, upstream, track := f[0], f[1], f[2]
			if branch == def {
				continue
			}
			where := "-"
			if w, ok := checkedOut[branch]; ok && w != "" {
				where = w
			}
			state := "yes"
			switch {
			case upstream == "":
				state = "none"
			case track == "[gone]":
				state = "gone"
			}
			var ahead string
			var uncounted error
			switch state {
			case "yes":
				ahead, uncounted = gitOut(ctx, clone, "rev-list", "--count", upstream+"..refs/heads/"+branch)
			default: // gone: its commits may be on this machine alone, unless merged
				ahead, uncounted = gitOut(ctx, clone, "rev-list", "--count", "refs/heads/"+branch, "--not", "--remotes")
			}
			count := 0
			if where != "-" {
				count = changesOf(where)
			}
			onDefault := func() bool {
				_, err := gitOut(ctx, clone, "merge-base", "--is-ancestor", "refs/heads/"+branch, "refs/remotes/origin/"+def)
				return err == nil
			}
			// A commit of the default branch's own line: nothing was merged
			// (or fast-forwarded: not told apart)
			empty := func() bool {
				since, err := gitOut(ctx, clone, "rev-list", "--first-parent", f[3]+"..refs/remotes/origin/"+def)
				if err != nil || since == "" {
					return true
				}
				first := since[strings.LastIndex(since, "\n")+1:]
				parent, err := gitOut(ctx, clone, "rev-parse", first+"^1")
				return err != nil || parent == f[3]
			}
			unmerged := func() bool {
				if mergedHead[repo+"\t"+branch] == f[3] {
					return false
				}
				return !onDefault() && !squashed(clone, "refs/heads/"+branch, "refs/remotes/origin/"+def)
			}
			n, _ := strconv.Atoi(ahead)
			merged := state == "gone" && n > 0 && !unmerged()
			if merged {
				n, ahead = 0, "0"
			}
			if n <= 0 && count <= 0 && !kept[where] && (state != "yes" || !unmerged()) {
				done := uncounted == nil && (merged || state == "yes" || onDefault()) && !(onDefault() && empty())
				if at, _ := strconv.ParseInt(f[4], 10, 64); done && where == "-" && at > 0 && time.Since(time.Unix(at, 0)) > mergedKept && ctx.Err() == nil {
					deleteMerged(repo, clone, branch, f[3])
				}
				continue
			}
			at, _ := gitOut(ctx, clone, "log", "-1", "--format=%ct", "refs/heads/"+branch, "--not", "refs/remotes/origin/"+def)
			var split []string
			if state == "none" && n > 0 {
				if tips == nil {
					tips = pastTips(ctx, clone)
				}
				split = splitFrom(ctx, clone, branch, "refs/remotes/origin/"+def, tips)
			}
			add(repo, clone, branch, where, state, ahead, count, at, split...)
		}

		// Not counting an agent's base commit: not the agent's, and on a
		// remote branch, likely, just not one we track.
		for _, where := range detached {
			not := []string{"--not", "--branches", "--remotes"}
			if b := baseOf[where]; b != "" {
				not = append(not, b)
			}
			stray, _ := gitOut(ctx, where, append([]string{"rev-list", "--count", "HEAD"}, not...)...)
			count := changesOf(where)
			if n, _ := strconv.Atoi(stray); n <= 0 && count <= 0 && !kept[where] {
				continue
			}
			at, _ := gitOut(ctx, where, append([]string{"log", "-1", "--format=%ct", "HEAD"}, not...)...)
			add(repo, clone, "-", where, "none", stray, count, at)
		}
	}

	if ctx.Err() == nil {
		tellDeleted(ctx, untold)
		_ = os.Remove(untoldFile)
	}

	// sort -t '\t' -k1,1nr: ties by the whole line, as sort's locale has it.
	sorted := sortLines(rows, "-t", "\t", "-k1,1nr")
	out := []string{localHeader}
	for _, l := range sorted {
		_, rest, _ := strings.Cut(l, "\t")
		out = append(out, rest)
	}
	_ = t.WriteCache(out)
	var verdicts strings.Builder
	for _, tip := range slices.Sorted(maps.Keys(used)) { // in order: the same ones aren't written again
		verdicts.WriteString(tip + " " + used[tip] + "\n")
	}
	_ = Replace(verdictsFile, verdicts.String())
	t.PrintCache()
	t.Emit(EmitAsync, "local-work::changed")
	return 0
}

// tellDeleted: a notification a clone, of untold's branches: but those still
// there, the run killed before it deleted them
func tellDeleted(ctx context.Context, untold []string) {
	deleted := map[string][]string{}
	for _, l := range untold {
		f := strings.Split(l, "\t")
		if len(f) != 3 {
			continue
		}
		if _, err := gitOut(ctx, f[1], "rev-parse", "--verify", "--quiet", "refs/heads/"+f[2]); err != nil {
			in := f[0] + "\t" + f[1]
			deleted[in] = append(deleted[in], f[2])
		}
	}
	for _, in := range slices.Sorted(maps.Keys(deleted)) {
		repo, clone, _ := strings.Cut(in, "\t")
		names := deleted[in]
		n, title := len(names), "1 merged branch deleted"
		if n > 1 {
			title = fmt.Sprintf("%d merged branches deleted", n)
		}
		if n > 5 {
			names = append(slices.Clone(names[:5]), fmt.Sprintf("and %d more", n-5))
		}
		Notify("local-work", "normal", title, filepath.Base(clone)+": "+strings.Join(names, ", "), "https://github.com/"+repo+"/branches", "", 0)
	}
}

// changes: how many files, the newest modification time among them (0: none,
// deleted ones having none), their lines
type changes struct {
	count int
	at    int64
	lines work.Changes
}

// idleAgentWorktree: whether wt is an agent worktree of clone no agent holds
// (no slot names it), in <repo>-agents beside it or in the temporary
// directory. Nothing of anyone's lies there, so not looked into (a status
// costs a second of git on a large repository, for each).
func idleAgentWorktree(clone, wt string, held map[string]bool) bool {
	return !held[wt] && filepath.Base(filepath.Dir(wt)) == filepath.Base(clone)+"-agents"
}

// countChanges: the changes of worktrees, counted side by side. No optional
// locks (an agent may be committing there), but where writable says (an
// agent's worktree, its agent done or idle: nobody there), the status
// writing back the index it refreshed
func countChanges(ctx context.Context, worktrees []string, into map[string]*changes, writable func(string) bool) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, where := range worktrees {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := []string{"--no-optional-locks", "-C", where, "status", "--porcelain", "-z"}
			if writable(where) {
				args = args[1:]
			}
			out, _ := exec.CommandContext(ctx, "git", args...).Output()
			var paths []string
			entries := strings.Split(strings.ReplaceAll(string(out), "\n", "\x00"), "\x00")
			if len(entries) > 0 && entries[len(entries)-1] == "" {
				entries = entries[:len(entries)-1]
			}
			skip := false
			for _, e := range entries {
				if skip {
					skip = false
					continue
				}
				if len(e) >= 2 && strings.ContainsAny(e[:2], "RC") {
					skip = true // a rename's, a copy's old path: next, on its own
				}
				p := ""
				if len(e) > 3 {
					p = e[3:]
				}
				paths = append(paths, p)
			}
			c := &changes{count: len(paths)}
			for _, p := range paths {
				if info, err := os.Lstat(filepath.Join(where, p)); err == nil && p != "" {
					c.at = max(c.at, info.ModTime().Unix())
				}
			}
			if len(paths) > 0 {
				c.lines, _ = work.Lines(ctx, where, strings.Contains("\x00"+string(out), "\x00?? "))
			}
			mu.Lock()
			into[where] = c
			mu.Unlock()
		}()
	}
	wg.Wait()
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitRaw(ctx, dir, nil, args...)
	return strings.TrimSuffix(out, "\n"), err
}

func gitRaw(ctx context.Context, dir string, in []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
	out, err := cmd.Output()
	return string(out), err
}

// pastTips: by commit, the branches that were at it once, as clone's reflogs
// tell (git drops those entries after 30 days, by default)
func pastTips(ctx context.Context, clone string) map[string][]string {
	tips := map[string][]string{}
	log, _ := gitOut(ctx, clone, "log", "-g", "--branches", "--format=%H %gD")
	for _, l := range strings.Split(log, "\n") {
		commit, at, _ := strings.Cut(l, " ")
		i := strings.LastIndex(at, "@{")
		if i < 0 {
			continue
		}
		b := strings.TrimPrefix(strings.TrimPrefix(at[:i], "refs/"), "heads/")
		if !slices.Contains(tips[commit], b) {
			tips[commit] = append(tips[commit], b)
		}
	}
	return tips
}

// splitFrom: the branches that were once at a commit branch alone holds now,
// its newest such: a backup's, made before a rebase, an amend; its tip; yes
// when its commits were redone on one of those. nil: none
func splitFrom(ctx context.Context, clone, branch, def string, tips map[string][]string) []string {
	list, _ := gitOut(ctx, clone, "rev-list", "refs/heads/"+branch, "--not", "--remotes")
	own := strings.Split(list, "\n")
	for _, commit := range own {
		others := slices.DeleteFunc(slices.Clone(tips[commit]), func(b string) bool { return b == branch })
		if len(others) == 0 {
			continue
		}
		verdict := "-"
		if slices.ContainsFunc(others, func(b string) bool { return redone(ctx, clone, own, b, def) }) {
			verdict = "yes"
		}
		return []string{strings.Join(others, " "), own[0], verdict}
	}
	return nil
}

// redone: whether onto, as it is or as pushed once, has the changes of own
// (newest first) in other commits: each one's, or all of them squashed
func redone(ctx context.Context, clone string, own []string, onto, def string) bool {
	args := []string{"log", "-p", "-U0", "--max-count=200", "--format=commit %H", "refs/heads/" + onto}
	pushed, _ := gitOut(ctx, clone, "log", "-g", "--max-count=20", "--format=%H", "refs/remotes/origin/"+onto, "--")
	args = append(args, strings.Fields(pushed)...)
	log, err := gitRaw(ctx, clone, nil, append(args, "--not", def, "--")...)
	if err != nil {
		return false
	}
	has := map[string]bool{}
	for commit, id := range patches(ctx, log) {
		if !slices.Contains(own, commit) {
			has[id] = true
		}
	}
	mine, err := gitRaw(ctx, clone, nil, append([]string{"log", "-p", "-U0", "--no-walk", "--format=commit %H"}, own...)...)
	if err != nil {
		return false
	}
	ids := patches(ctx, mine)
	if !slices.ContainsFunc(own, func(c string) bool { return !has[ids[c]] }) { // one without a patch (a merge): not told redone
		return true
	}
	whole, err := gitRaw(ctx, clone, nil, "diff", "-U0", own[len(own)-1]+"^", own[0])
	return err == nil && has[patchIDs(ctx, whole)[0]]
}

// patches: patch-id --stable's id of each commit of a log -p
func patches(ctx context.Context, log string) map[string]string {
	cmd := exec.CommandContext(ctx, "git", "patch-id", "--stable")
	cmd.Stdin = strings.NewReader(log)
	out, _ := cmd.Output()
	ids := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if id, commit, ok := strings.Cut(l, " "); ok {
			ids[commit] = id
		}
	}
	return ids
}

// patchIDs: git patch-id --stable's ids of a diff, a log -p (their first
// fields)
func patchIDs(ctx context.Context, patch string) []string {
	cmd := exec.CommandContext(ctx, "git", "patch-id", "--stable")
	cmd.Stdin = strings.NewReader(patch)
	out, _ := cmd.Output()
	var ids []string
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		id, _, _ := strings.Cut(l, " ")
		ids = append(ids, id)
	}
	return ids
}

// sortLines: lines as sort sorts them, given its options (its locale's
// collation).
func sortLines(lines []string, opts ...string) []string {
	if len(lines) == 0 {
		return nil
	}
	cmd := exec.Command("sort", opts...)
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sort:", err)
		return lines
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

func agentList() ([]byte, error) {
	line := source.Command("agent-list")
	if line == nil {
		return nil, errors.New("no deck to run agent-list")
	}
	return exec.Command(line[0], line[1:]...).Output()
}
