package track

import (
	"cmp"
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
	l := &localRun{t: t, ctx: t.Ctx(), squashes: loadSquashes(t.File("squashed")), counted: map[string]*changes{}, untold: Lines(t.File("untold"))}
	l.readAgents()
	l.readSlots(filepath.Join(state, "agents", "slots"))
	l.readMergedHeads(filepath.Join(state, "github", "merge-queue", "merged-heads"))
	for _, repo := range settings.Load().GitHub.Repos {
		l.clone(repo)
	}
	if l.ctx.Err() == nil {
		tellDeleted(l.ctx, l.untold)
		_ = os.Remove(t.File("untold"))
	}

	// sort -t '\t' -k1,1nr: ties by the whole line, as sort's locale has it.
	sorted := sortLines(l.rows, "-t", "\t", "-k1,1nr")
	out := []string{localHeader}
	for _, r := range sorted {
		_, rest, _ := strings.Cut(r, "\t")
		out = append(out, rest)
	}
	_ = t.WriteCache(out)
	l.squashes.save()
	t.PrintCache()
	t.Emit(EmitAsync, "local-work::changed")
	return 0
}

// localRun: what a run knows of every clone, and the rows it makes
type localRun struct {
	t   *T
	ctx context.Context
	// by the project it runs in (a worktree's directory name): an agent's
	// session, its state
	agentIn, agentStateIn map[string]string
	// by worktree: its slot's base commit ("": not told), for an agent's;
	// those kept once their agent stopped
	baseOf map[string]string
	kept   map[string]bool
	// my pull requests merged lately: their branches' last commit then, by
	// <repo>\t<branch>
	mergedHead map[string]string
	squashes   *squashes
	counted    map[string]*changes // by worktree
	untold     []string            // branches deleted, not told yet: <repo>\t<clone>\t<branch>
	rows       []string
}

func (l *localRun) readAgents() {
	l.agentIn, l.agentStateIn = map[string]string{}, map[string]string{}
	if out, err := agentList(); err == nil || len(out) > 0 {
		for _, r := range source.Parse(out) {
			l.agentIn[r["project"]], l.agentStateIn[r["project"]] = r["session"], r["state"]
		}
	}
}

func (l *localRun) readSlots(dir string) {
	l.baseOf, l.kept = map[string]string{}, map[string]bool{}
	first := func(file string) []string {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil
		}
		line, _, _ := strings.Cut(string(b), "\n")
		return strings.Fields(line)
	}
	slots, _ := filepath.Glob(filepath.Join(dir, "*", "[0-9]*"))
	for _, slot := range slots {
		if info, err := os.Stat(slot); err != nil || !info.Mode().IsRegular() {
			continue
		}
		of, kept := strings.CutSuffix(slot, ".kept")
		switch w := first(of); {
		case len(w) == 0:
		case kept:
			l.kept[w[0]] = true
		case len(w) > 1:
			l.baseOf[w[0]] = w[1]
		default:
			l.baseOf[w[0]] = ""
		}
	}
}

// ofAgent: whether a worktree is an agent's: a slot names it
func (l *localRun) ofAgent(where string) bool { _, ok := l.baseOf[where]; return ok }

// readMergedHeads: as GitHub told merge-queue
func (l *localRun) readMergedHeads(file string) {
	l.mergedHead = map[string]string{}
	for _, line := range Lines(file) {
		if f := strings.SplitN(line, "\t", 3); len(f) == 3 && f[2] != "" {
			l.mergedHead[f[0]+"\t"+f[1]] = f[2]
		}
	}
}

func (l *localRun) changesOf(where string) int {
	if c := l.counted[where]; c != nil {
		return c.count
	}
	return 0
}

// localRow: branch, where: "-", none. split: what splitFrom tells
type localRow struct {
	repo, clone, branch, where, upstream, ahead string
	count                                       int
	at                                          string
	split                                       []string
}

func (l *localRun) add(r localRow) {
	agent, lines := "-", "-"
	if r.where != "-" {
		if c := l.counted[r.where]; c != nil {
			if n, _ := strconv.ParseInt(r.at, 10, 64); c.at > max(n, 0) {
				r.at = strconv.FormatInt(c.at, 10)
			}
			if c.count > 0 {
				lines = fmt.Sprintf("%d/%d/%d", c.lines.Added, c.lines.Changed, c.lines.Removed)
			}
		}
		agent = cmp.Or(l.agentIn[filepath.Base(r.where)], "-")
	}
	if r.split == nil {
		r.split = []string{"-", "-", "-"}
	}
	at := cmp.Or(r.at, "-")
	l.rows = append(l.rows, strings.Join(append([]string{at, r.repo, r.clone, r.branch, r.where, r.upstream, r.ahead, strconv.Itoa(r.count),
		agent, yesDash(l.kept[r.where]), at, lines}, r.split...), "\t"))
}

// deleteMerged: told once the run is over; kept in a file till then, a run
// killed told by the next
func (l *localRun) deleteMerged(repo, clone, branch, tip string) {
	was := l.untold
	l.untold = append(slices.Clone(was), strings.Join([]string{repo, clone, branch}, "\t"))
	if Replace(l.t.File("untold"), strings.Join(l.untold, "\n")+"\n") != nil || work.DeleteBranch(l.ctx, clone, branch, tip) != nil {
		l.untold = was
	}
}

// localClone: a repository's clone. onto: origin's default branch, whose
// name is def
type localClone struct {
	*localRun
	repo, dir, def, onto string
	checkedOut           map[string]string // where, by branch
	detached             []string
	tips                 map[string][]string // pastTips', once asked for
}

func (l *localRun) clone(repo string) {
	dir, err := work.Clone(l.ctx, repo)
	if err != nil {
		return
	}
	def, _ := work.Git(l.ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	def = cmp.Or(strings.TrimPrefix(def, "origin/"), "master")
	c := &localClone{localRun: l, repo: repo, dir: dir, def: def, onto: "refs/remotes/origin/" + def, checkedOut: map[string]string{}}
	c.readWorktrees()
	for _, b := range c.branches() {
		c.branch(b)
	}
	for _, where := range c.detached {
		c.stray(where)
	}
}

// readWorktrees: what's checked out where, its changes counted. Idle agent
// worktrees behind origin's default branch: moved there, in the background
func (c *localClone) readWorktrees() {
	behind := false
	tip, _ := work.Git(c.ctx, c.dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/HEAD^{commit}")
	for _, w := range work.Worktrees(c.ctx, c.dir) {
		switch {
		case w.Branch != "":
			c.checkedOut[w.Branch] = w.Dir
		case !w.Detached: // bare
		case !idleAgentWorktree(c.dir, w.Dir, c.ofAgent):
			c.detached = append(c.detached, w.Dir)
		case tip != "" && w.Head != tip && filepath.Dir(filepath.Dir(w.Dir)) == filepath.Dir(c.dir):
			behind = true
		}
	}
	if line := source.Command("agent-freshen", c.dir); behind && line != nil {
		_ = exec.Command("setsid", append([]string{"-f"}, line...)...).Run()
	}
	wanted := slices.Clone(c.detached)
	for b, w := range c.checkedOut {
		if b != c.def {
			wanted = append(wanted, w)
		}
	}
	countChanges(c.ctx, wanted, c.counted, func(where string) bool {
		s := c.agentStateIn[filepath.Base(where)]
		return c.ofAgent(where) && (s == "done" || s == "idle")
	})
}

// localBranch: at: its last commit's time. state: its upstream: yes, none,
// gone. where: its worktree, "-": none
type localBranch struct {
	name, upstream, tip, at, state, where string
}

func (b localBranch) ref() string { return "refs/heads/" + b.name }

// branches: but the default one
func (c *localClone) branches() []localBranch {
	var out []localBranch
	refs, _ := work.Git(c.ctx, c.dir, "for-each-ref", "refs/heads", "--format=%(refname:lstrip=2)%1f%(upstream)%1f%(upstream:track)%1f%(objectname)%1f%(committerdate:unix)")
	for _, l := range strings.Split(refs, "\n") {
		f := strings.SplitN(l, "\x1f", 5)
		if len(f) < 5 || f[0] == c.def {
			continue
		}
		b := localBranch{name: f[0], upstream: f[1], tip: f[3], at: f[4], state: "yes", where: cmp.Or(c.checkedOut[f[0]], "-")}
		switch {
		case b.upstream == "":
			b.state = "none"
		case f[2] == "[gone]":
			b.state = "gone"
		}
		out = append(out, b)
	}
	return out
}

// branch: listed, or deleted once merged and left alone a while
func (c *localClone) branch(b localBranch) {
	which := []string{b.ref(), "--not", "--remotes"} // gone: its commits may be on this machine alone, unless merged
	if b.state == "yes" {
		which = []string{b.upstream + ".." + b.ref()}
	}
	ahead, uncounted := work.Git(c.ctx, c.dir, append([]string{"rev-list", "--count"}, which...)...)
	count := 0
	if b.where != "-" {
		count = c.changesOf(b.where)
	}
	n, _ := strconv.Atoi(ahead)
	merged := b.state == "gone" && n > 0 && !c.unmerged(b)
	if merged {
		n, ahead = 0, "0"
	}
	if n <= 0 && count <= 0 && !c.kept[b.where] && (b.state != "yes" || !c.unmerged(b)) {
		done := uncounted == nil && (merged || b.state == "yes" || c.onDefault(b)) && !(c.onDefault(b) && c.empty(b))
		if at, _ := strconv.ParseInt(b.at, 10, 64); done && b.where == "-" && at > 0 && time.Since(time.Unix(at, 0)) > mergedKept && c.ctx.Err() == nil {
			c.deleteMerged(c.repo, c.dir, b.name, b.tip)
		}
		return
	}
	at, _ := work.Git(c.ctx, c.dir, "log", "-1", "--format=%ct", b.ref(), "--not", c.onto)
	var split []string
	if b.state == "none" && n > 0 {
		if c.tips == nil {
			c.tips = pastTips(c.ctx, c.dir)
		}
		split = splitFrom(c.ctx, c.dir, b.name, c.onto, c.tips)
	}
	c.add(localRow{c.repo, c.dir, b.name, b.where, b.state, ahead, count, at, split})
}

func (c *localClone) onDefault(b localBranch) bool {
	_, err := work.Git(c.ctx, c.dir, "merge-base", "--is-ancestor", b.ref(), c.onto)
	return err == nil
}

// empty: at a commit of the default branch's own line: nothing was merged (or
// fast-forwarded: not told apart)
func (c *localClone) empty(b localBranch) bool {
	since, err := work.Git(c.ctx, c.dir, "rev-list", "--first-parent", b.tip+".."+c.onto)
	if err != nil || since == "" {
		return true
	}
	first := since[strings.LastIndex(since, "\n")+1:]
	parent, err := work.Git(c.ctx, c.dir, "rev-parse", first+"^1")
	return err != nil || parent == b.tip
}

func (c *localClone) unmerged(b localBranch) bool {
	if c.mergedHead[c.repo+"\t"+b.name] == b.tip {
		return false
	}
	return !c.onDefault(b) && !c.squashes.merged(c.ctx, c.dir, b.ref(), c.onto)
}

// stray: a detached worktree, listed for its changes or its commits on no
// branch. Its agent's base commit not counted: not the agent's, and on a
// remote branch, likely, just not one we track.
func (c *localClone) stray(where string) {
	not := []string{"--not", "--branches", "--remotes"}
	if b := c.baseOf[where]; b != "" {
		not = append(not, b)
	}
	ahead, _ := work.Git(c.ctx, where, append([]string{"rev-list", "--count", "HEAD"}, not...)...)
	count := c.changesOf(where)
	if n, _ := strconv.Atoi(ahead); n <= 0 && count <= 0 && !c.kept[where] {
		return
	}
	at, _ := work.Git(c.ctx, where, append([]string{"log", "-1", "--format=%ct", "HEAD"}, not...)...)
	c.add(localRow{c.repo, c.dir, "-", where, "none", ahead, count, at, nil})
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
		if _, err := work.Git(ctx, f[1], "rev-parse", "--verify", "--quiet", "refs/heads/"+f[2]); err != nil {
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
func idleAgentWorktree(clone, wt string, held func(string) bool) bool {
	return !held(wt) && filepath.Base(filepath.Dir(wt)) == filepath.Base(clone)+"-agents"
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

// pastTips: by commit, the branches that were at it once, as clone's reflogs
// tell (git drops those entries after 30 days, by default)
func pastTips(ctx context.Context, clone string) map[string][]string {
	tips := map[string][]string{}
	log, _ := work.Git(ctx, clone, "log", "-g", "--branches", "--format=%H %gD")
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
	list, _ := work.Git(ctx, clone, "rev-list", "refs/heads/"+branch, "--not", "--remotes")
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
	pushed, _ := work.Git(ctx, clone, "log", "-g", "--max-count=20", "--format=%H", "refs/remotes/origin/"+onto, "--")
	args = append(args, strings.Fields(pushed)...)
	log, err := work.Git(ctx, clone, append(args, "--not", def, "--")...)
	if err != nil {
		return false
	}
	has := map[string]bool{}
	for commit, id := range patches(ctx, log) {
		if !slices.Contains(own, commit) {
			has[id] = true
		}
	}
	mine, err := work.Git(ctx, clone, append([]string{"log", "-p", "-U0", "--no-walk", "--format=commit %H"}, own...)...)
	if err != nil {
		return false
	}
	ids := patches(ctx, mine)
	if !slices.ContainsFunc(own, func(c string) bool { return !has[ids[c]] }) { // one without a patch (a merge): not told redone
		return true
	}
	whole, err := work.Git(ctx, clone, "diff", "-U0", own[len(own)-1]+"^", own[0])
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
