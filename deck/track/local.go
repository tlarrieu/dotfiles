package track

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"deck/settings"
	"deck/source"
	"deck/work"
)

func init() { Trackers["local-work"] = localWork }

// localHeader: local-work's records' fields (see deck help local-work)
const localHeader = "#repo\tclone\tbranch\tworktree\tupstream\tahead\tchanges\tagent\tkept\ttime\tlines"

// localWork: work lying on this machine, in the clones of the repositories
// watched and their worktrees (agents' included): branches holding commits
// not pushed, worktrees holding uncommitted changes, detached ones holding
// commits on no branch, the kept worktrees of stopped agents; branches
// pushed as they are, but for those merged. Most recent first
//
// Its usage: deck help local-work (help/text/local-work.txt)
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

	// Squash verdicts: <tip> merged, or <tip> <default's tip> no (see
	// squashed), this run's only kept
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
		if verdict != "merged" && verdict != to+" no" {
			verdict = to + " no"
			if base, err := gitOut(ctx, clone, "merge-base", to, tip); err == nil {
				diff, _ := gitRaw(ctx, clone, nil, "diff", base, tip)
				mine := patchIDs(ctx, diff)
				if len(mine) > 0 && mine[0] != "" {
					log, _ := gitRaw(ctx, clone, nil, "log", "-p", "--format=commit %H", base+".."+to)
					if slices.Contains(patchIDs(ctx, log), mine[0]) {
						verdict = "merged"
					}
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

	type row struct{ time, line string }
	var rows []row
	counted := map[string]*changes{}
	add := func(repo, clone, branch, where, upstream, ahead string, count int, at string) {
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
		rows = append(rows, row{at, strings.Join([]string{at, repo, clone, branch, where, upstream, ahead, strconv.Itoa(count), agent, k, at, lines}, "\t")})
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

		// Where each branch is checked out; the detached worktrees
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
				} else if tip != "" && head != tip && filepath.Dir(filepath.Dir(wt)) == filepath.Dir(clone) { // (the pool's, beside it)
					behind = true
				}
			}
		}
		// Idle agent worktrees behind origin's default branch: moved there
		// behind (see agent-freshen)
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

		refs, _ := gitOut(ctx, clone, "for-each-ref", "refs/heads", "--format=%(refname:lstrip=2)%1f%(upstream)%1f%(upstream:track)")
		for _, l := range strings.Split(refs, "\n") {
			if l == "" {
				continue
			}
			f := strings.SplitN(l, "\x1f", 3)
			for len(f) < 3 {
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
			switch state {
			case "yes":
				ahead, _ = gitOut(ctx, clone, "rev-list", "--count", upstream+"..refs/heads/"+branch)
			case "gone":
				ahead = "0" // (merged, squashed: its commits on no remote branch, likely)
			default:
				ahead, _ = gitOut(ctx, clone, "rev-list", "--count", "refs/heads/"+branch, "--not", "--remotes")
			}
			count := 0
			if where != "-" {
				count = changesOf(where)
			}
			pushedUnmerged := func() bool {
				if state != "yes" {
					return false
				}
				if tip, _ := gitOut(ctx, clone, "rev-parse", "refs/heads/"+branch); mergedHead[repo+"\t"+branch] == tip {
					return false
				}
				if _, err := gitOut(ctx, clone, "merge-base", "--is-ancestor", "refs/heads/"+branch, "refs/remotes/origin/"+def); err == nil {
					return false
				}
				return !squashed(clone, "refs/heads/"+branch, "refs/remotes/origin/"+def)
			}
			if n, _ := strconv.Atoi(ahead); n <= 0 && count <= 0 && !kept[where] && !pushedUnmerged() {
				continue
			}
			at, _ := gitOut(ctx, clone, "log", "-1", "--format=%ct", "refs/heads/"+branch, "--not", "refs/remotes/origin/"+def)
			add(repo, clone, branch, where, state, ahead, count, at)
		}

		// (not counting an agent's base commit: not the agent's, and on a
		// remote branch, likely, just not one we track)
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

	var lines []string
	for _, r := range rows {
		lines = append(lines, r.line)
	}
	// (sort -t '\t' -k1,1nr, as the script did: ties by the whole line, as
	// sort's locale has it)
	sorted := sortLines(lines, "-t", "\t", "-k1,1nr")
	out := []string{localHeader}
	for _, l := range sorted {
		_, rest, _ := strings.Cut(l, "\t")
		out = append(out, rest)
	}
	_ = t.WriteCache(out)
	var verdicts strings.Builder
	for tip, v := range used {
		verdicts.WriteString(tip + " " + v + "\n")
	}
	_ = Replace(verdictsFile, verdicts.String())
	t.PrintCache()
	EmitAsync("local-work::changed")
	return 0
}

// changes: a worktree's uncommitted changes: how many files, the newest
// modification time among them (0: none, deleted ones having none), their
// lines
type changes struct {
	count int
	at    int64
	lines work.Changes
}

// idleAgentWorktree: whether wt is an agent worktree of clone no agent
// holds (no slot names it: idle, left clean by the sweep, see agent-sweep),
// in <repo>-agents beside it or in the temporary directory. Nothing of
// anyone's lies there: not looked into (a status, a second of git on a
// large repository, a refresh, for each)
func idleAgentWorktree(clone, wt string, held map[string]bool) bool {
	return !held[wt] && filepath.Base(filepath.Dir(wt)) == filepath.Base(clone)+"-agents"
}

// countChanges: the changes of worktrees, counted side by side. No
// optional locks (an agent may be committing there), but where writable
// says (an agent's worktree, its agent done or idle: nobody there), the
// status writing back the index it refreshed (see deck help local-work)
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
					skip = true // (a rename's, a copy's old path: next, on its own)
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

// gitOut: git -C dir's output, trimmed of its last line break
func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitRaw(ctx, dir, nil, args...)
	return strings.TrimSuffix(out, "\n"), err
}

// gitRaw: git -C dir's output, given input
func gitRaw(ctx context.Context, dir string, in []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
	out, err := cmd.Output()
	return string(out), err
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
// collation, as the scripts had it)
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

// sortRows: rows sorted as sort sorts their lines (each line once: the
// rows' own)
func sortRows[R any](rows []R, line func(R) string, opts ...string) []R {
	by := map[string][]R{}
	var lines []string
	for _, r := range rows {
		by[line(r)] = append(by[line(r)], r)
		lines = append(lines, line(r))
	}
	var out []R
	for _, l := range sortLines(lines, opts...) {
		out = append(out, by[l][0])
		by[l] = by[l][1:]
	}
	return out
}

// agentList: what agent-list prints (it failing: what it printed still)
func agentList() ([]byte, error) {
	line := source.Command("agent-list")
	if line == nil {
		return nil, errors.New("no deck to run agent-list")
	}
	return exec.Command(line[0], line[1:]...).Output()
}
