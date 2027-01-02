package track

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"deck/work"
)

// No slot names it: idle, not looked into
func TestIdleAgentWorktree(t *testing.T) {
	clone := "/home/ada/dev/app"
	held := map[string]bool{"/home/ada/dev/app-agents/app-2": true}
	for wt, want := range map[string]bool{
		"/home/ada/dev/app-agents/app-1": true,
		"/tmp/app-agents/app-6":          true,
		"/home/ada/dev/app-agents/app-2": false,
		"/home/ada/dev/app-review":       false,
		"/home/ada/dev/other-agents/x-1": false,
	} {
		if got := idleAgentWorktree(clone, wt, func(wt string) bool { return held[wt] }); got != want {
			t.Errorf("%s: idle %v, want %v", wt, got, want)
		}
	}
}

// A worktree's changes: its files, their lines, its untracked ones' too
func TestCountChanges(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=x", "-c", "user.email=x@x"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	run("init", "-q")
	_ = os.WriteFile(filepath.Join(dir, "a"), []byte("one\ntwo\n"), 0o600)
	run("add", "a")
	run("commit", "-qm", "init")
	_ = os.WriteFile(filepath.Join(dir, "a"), []byte("one\ndeux\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "b"), []byte("new\nfile\n"), 0o600)
	into := map[string]*changes{}
	countChanges(context.Background(), []string{dir}, into, func(string) bool { return false })
	if c := into[dir]; c == nil || c.count != 2 || c.lines != (work.Changes{Added: 2, Changed: 1}) || c.at == 0 {
		t.Errorf("%+v", c)
	}
}

// localWorld: a clone of acme/api, main alone in it
type localWorld struct {
	*world
	clone, dir string
}

func newLocalWorld(t *testing.T) *localWorld {
	w := &localWorld{world: newWorld(t, `{"github": {"repos": ["acme/api", "acme/not-cloned"]}}`)}
	w.clone, w.dir = filepath.Join(w.home, "dev", "api"), w.state("github", "local-work")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "x")
		t.Setenv("GIT_"+who+"_EMAIL", "x@x")
	}
	w.fakeDeck("")
	origin := filepath.Join(w.home, "origin", "acme", "api.git")
	w.git(w.home, "init", "-q", "--bare", "-b", "main", origin)
	w.git(w.home, "init", "-q", "-b", "main", w.clone)
	w.git(w.clone, "remote", "add", "origin", origin)
	w.commit(w.clone, "readme", "hello\n")
	w.git(w.clone, "push", "-qu", "origin", "main")
	w.git(w.clone, "remote", "set-head", "origin", "main")
	return w
}

func (w *localWorld) git(dir string, args ...string) string {
	w.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		w.t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *localWorld) commit(dir, file, data string) string {
	w.t.Helper()
	write(w.t, filepath.Join(dir, file), data)
	w.git(dir, "add", file)
	w.git(dir, "commit", "-qm", file)
	return w.git(dir, "rev-parse", "HEAD")
}

// branch: off main, with a commit (a file of its name), main checked out again
func (w *localWorld) branch(name string, pushed bool) {
	w.t.Helper()
	w.git(w.clone, "checkout", "-qb", name)
	w.commit(w.clone, name, name+"\n")
	if pushed {
		w.git(w.clone, "push", "-qu", "origin", name)
	}
	w.git(w.clone, "checkout", "-q", "main")
}

func (w *localWorld) worktree(path string, args ...string) string {
	w.t.Helper()
	dir := filepath.Join(w.home, "dev", path)
	w.git(w.clone, append([]string{"worktree", "add", "-q", dir}, args...)...)
	return dir
}

func (w *localWorld) run(when string, told ...string) result {
	w.t.Helper()
	return w.fine(w.track("local-work"), when, told...)
}

func (w *localWorld) lists(when string, r result, names []string, want ...string) {
	w.t.Helper()
	got := r.columns(names...)
	slices.Sort(got)
	w.same(when, got, want...)
}

var branchState = []string{"branch", "upstream", "ahead"}

func TestLocalWorkBranches(t *testing.T) {
	w := newLocalWorld(t)
	w.lists("nothing", w.run("nothing"), branchState)

	w.branch("alone", false)
	w.branch("ahead", true)
	w.git(w.clone, "checkout", "-q", "ahead")
	w.commit(w.clone, "more", "more\n")
	w.git(w.clone, "checkout", "-q", "main")
	for _, b := range []string{"open", "merged", "squashed", "told", "gone", "goneMerged", "goneSquashed", "goneTold"} {
		w.branch(b, true)
	}
	w.git(w.clone, "branch", "-q", "empty")

	w.git(w.clone, "merge", "-q", "--no-ff", "--no-edit", "merged")
	w.git(w.clone, "merge", "-q", "--no-ff", "--no-edit", "goneMerged")
	w.commit(w.clone, "goneSquashed", "goneSquashed\n")
	w.commit(w.clone, "squashed", "squashed\n")
	w.git(w.clone, "push", "-q", "origin", "main", ":gone", ":goneMerged", ":goneSquashed", ":goneTold")
	w.git(w.clone, "fetch", "-q", "--prune")
	heads := w.state("github", "merge-queue", "merged-heads")
	write(t, heads, "acme/api\ttold\t"+w.git(w.clone, "rev-parse", "told")+"\nacme/api\tgoneTold\t"+w.git(w.clone, "rev-parse", "goneTold")+"\n")
	w.lists("branches", w.run("branches"), branchState, "ahead yes 1", "alone none 1", "gone gone 1", "open yes 0")

	write(t, heads, "acme/api\ttold\tanother\nacme/api\tgoneTold\t"+w.git(w.clone, "rev-parse", "goneTold")+"\n")
	w.lists("told merged at another commit", w.run("told"), branchState, "ahead yes 1", "alone none 1", "gone gone 1", "open yes 0", "told yes 0")
	w.commit(w.clone, "open", "open\n")
	w.git(w.clone, "push", "-q", "origin", "main")
	w.lists("one squashed since", w.run("squashed"), branchState, "ahead yes 1", "alone none 1", "gone gone 1", "told yes 0")
}

// A branch made to keep another's commits before it's rewritten: told whose
func TestLocalWorkSplit(t *testing.T) {
	w := newLocalWorld(t)
	split := []string{"branch", "of"}
	w.branch("feature", true)
	w.git(w.clone, "checkout", "-q", "feature")
	w.commit(w.clone, "wip", "x\n")
	w.git(w.clone, "branch", "-q", "backup")
	w.git(w.clone, "reset", "-q", "--hard", "origin/main")
	w.commit(w.clone, "redone", "x\n")
	w.git(w.clone, "push", "-qf", "origin", "feature")
	w.git(w.clone, "checkout", "-q", "main")
	w.branch("alone", false)
	w.lists("split", w.run("split"), split, "alone -", "backup feature", "feature -")

	w.git(w.clone, "checkout", "-q", "backup")
	w.commit(w.clone, "later", "x\n")
	w.git(w.clone, "checkout", "-q", "main")
	w.lists("committed to since", w.run("since"), split, "alone -", "backup feature", "feature -")
}

// A backup whose changes are on its branch again: one to delete
func TestLocalWorkRedone(t *testing.T) {
	w := newLocalWorld(t)
	redone := []string{"branch", "redone"}
	w.git(w.clone, "checkout", "-qb", "feature")
	w.commit(w.clone, "one", "1\n")
	w.commit(w.clone, "two", "2\n")
	w.git(w.clone, "branch", "-q", "backup")
	w.git(w.clone, "checkout", "-q", "main")
	w.commit(w.clone, "base", "x\n") // else the same commits again, to the hash
	w.git(w.clone, "push", "-q", "origin", "main")
	w.git(w.clone, "checkout", "-qB", "feature", "main")
	w.commit(w.clone, "one", "1\n")
	w.git(w.clone, "push", "-qu", "origin", "feature")
	w.lists("a part of it", w.run("part"), redone, "backup -", "feature -")

	w.commit(w.clone, "two", "2\n")
	w.lists("each commit", w.run("each"), redone, "backup yes", "feature -")

	w.git(w.clone, "reset", "-q", "--soft", "main")
	w.git(w.clone, "commit", "-qm", "squashed")
	w.git(w.clone, "push", "-qf", "origin", "feature")
	w.lists("squashed", w.run("squashed"), redone, "backup yes", "feature -")

	write(t, filepath.Join(w.clone, "two"), "3\n")
	w.git(w.clone, "commit", "-qa", "--amend", "--no-edit")
	w.git(w.clone, "push", "-qf", "origin", "feature")
	w.lists("amended since it was pushed", w.run("amended"), redone, "backup yes", "feature -")

	w.git(w.clone, "checkout", "-q", "backup")
	w.commit(w.clone, "three", "3\n")
	w.git(w.clone, "checkout", "-q", "main")
	w.lists("more in it since", w.run("more"), redone, "backup -", "feature -")
}

// Squashed after another change beside its own: its diff's context isn't the
// merge's. Looked for from where it was last, too
func TestLocalWorkSquashedLater(t *testing.T) {
	w := newLocalWorld(t)
	w.commit(w.clone, "list", "a\nb\nc\n")
	w.git(w.clone, "push", "-q", "origin", "main")
	w.git(w.clone, "checkout", "-qb", "beside")
	w.commit(w.clone, "list", "a\nb\nc\nmine\n")
	w.git(w.clone, "push", "-qu", "origin", "beside")
	w.git(w.clone, "checkout", "-q", "main")
	w.git(w.clone, "push", "-q", "origin", ":beside")
	w.git(w.clone, "fetch", "-q", "--prune")
	w.lists("not merged", w.run("not merged"), branchState, "beside gone 1")
	w.commit(w.clone, "list", "a\nB\nc\n")
	w.git(w.clone, "push", "-q", "origin", "main")
	w.lists("another change", w.run("another"), branchState, "beside gone 1")
	w.commit(w.clone, "list", "a\nB\nc\nmine\n")
	w.git(w.clone, "push", "-q", "origin", "main")
	w.lists("squashed", w.run("squashed"), branchState)
}

func TestLocalWorkWorktrees(t *testing.T) {
	w := newLocalWorld(t)
	changed := []string{"branch", "worktree", "ahead", "changes", "lines"}
	dirty := w.worktree("dirty", "-b", "dirty")
	clean := w.worktree("clean", "-b", "clean")
	stray := w.worktree("stray", "--detach")
	w.lists("clean ones", w.run("clean"), changed)

	write(t, filepath.Join(dirty, "readme"), "goodbye\n")
	write(t, filepath.Join(dirty, "new"), "a\nb\n")
	w.commit(stray, "stray", "x\n")
	write(t, filepath.Join(w.clone, "readme"), "on main\n") // not told: no work of a branch's
	w.lists("changed", w.run("changed"), changed, "- "+stray+" 1 0 -", "dirty "+dirty+" 0 2 2/1/0")

	w.commit(w.clone, "mine", "x\n")
	w.lists("commits on main: not told either", w.run("main"), []string{"branch"}, "-", "dirty")

	w.git(w.clone, "worktree", "remove", clean)
	w.git(w.clone, "branch", "-q", "saved", w.git(stray, "rev-parse", "HEAD"))
	w.lists("the stray commit on a branch since", w.run("saved"), []string{"branch", "worktree"}, "dirty "+dirty, "saved -")
}

func TestLocalWorkAgents(t *testing.T) {
	w := newLocalWorld(t)
	base := w.git(w.clone, "rev-parse", "main")
	at := func(n string) string { return w.worktree("api-agents/api-"+n, "--detach") }
	idle, working, kept, based := at("1"), at("2"), at("3"), at("4")
	slot := func(n, data string) { write(t, w.state("agents", "slots", "api", n), data) }
	slot("2", working+" "+base+"\n")
	slot("3", kept+" "+base+"\n")
	slot("3.kept", "")
	slot("4", based+" "+w.commit(based, "based", "x\n")+"\n") // on a commit of no branch's
	w.fakeDeck(`[ "$*" = "agent list" ] && printf '#session\tproject\tstate\ns1\tapi-2\tdone\n'`)
	write(t, filepath.Join(idle, "left"), "x\n")
	write(t, filepath.Join(working, "new"), "x\n")
	columns := []string{"worktree", "changes", "agent", "kept"}
	w.lists("agents", w.run("agents"), columns, working+" 1 s1 -", kept+" 0 - yes")

	w.commit(w.clone, "ahead", "x\n")
	w.git(w.clone, "push", "-q", "origin", "main")
	w.run("the idle one behind", "ran agent freshen "+w.clone)
	w.git(idle, "checkout", "-q", "origin/main")
	w.run("moved")
}

// Merged ones deleted, once a day old: but those checked out, or with nothing
// merged
func TestLocalWorkMerged(t *testing.T) {
	for _, c := range []struct{ date, left, told string }{
		{"", "backup checkedOut elsewhere empty feature goneMerged goneSquashed main merged open pushedEmpty squashed", ""},
		{"2020-01-01T00:00:00Z", "backup checkedOut elsewhere empty feature main open pushedEmpty",
			"normal|4 merged branches deleted|api: goneMerged, goneSquashed, merged, squashed|https://github.com/acme/api/branches|-|-"},
	} {
		if c.date != "" {
			t.Setenv("GIT_AUTHOR_DATE", c.date)
			t.Setenv("GIT_COMMITTER_DATE", c.date)
		}
		w := newLocalWorld(t)
		for _, b := range []string{"merged", "squashed", "goneMerged", "goneSquashed", "open", "checkedOut"} {
			w.branch(b, true)
		}
		w.git(w.clone, "branch", "-q", "empty")
		w.git(w.clone, "branch", "-q", "pushedEmpty")
		w.git(w.clone, "push", "-qu", "origin", "pushedEmpty")
		w.git(w.clone, "branch", "-q", "--no-track", "elsewhere", "open")
		for _, b := range []string{"merged", "goneMerged", "checkedOut"} {
			w.git(w.clone, "merge", "-q", "--no-ff", "--no-edit", b)
		}
		w.commit(w.clone, "squashed", "squashed\n")
		w.commit(w.clone, "goneSquashed", "goneSquashed\n")
		w.git(w.clone, "push", "-q", "origin", "main", ":goneSquashed", ":goneMerged")
		w.git(w.clone, "fetch", "-q", "--prune")
		w.worktree("held", "checkedOut")
		w.git(w.clone, "checkout", "-qb", "feature", "main")
		w.commit(w.clone, "one", "1\n")
		w.git(w.clone, "branch", "-q", "backup")
		w.git(w.clone, "commit", "-q", "--amend", "-m", "reworded")
		w.git(w.clone, "push", "-qu", "origin", "feature")
		w.git(w.clone, "checkout", "-q", "main")
		tip := w.git(w.clone, "rev-parse", "squashed")

		var told []string
		if c.told != "" {
			told = []string{c.told}
		}
		w.run("merged "+c.date, told...)
		if left := strings.Join(strings.Fields(w.git(w.clone, "branch", "--format=%(refname:short)")), " "); left != c.left {
			t.Errorf("%s: left %s", c.date, left)
		}
		if w.git(w.clone, "ls-remote", "origin", "refs/heads/merged") == "" {
			t.Error("deleted on origin")
		}
		w.run("again")
		if c.told == "" {
			continue
		}
		if log, _ := os.ReadFile(work.DeletedFile()); !strings.Contains(string(log), w.clone+"\tsquashed\t"+tip+"\n") {
			t.Errorf("logged: %s", log)
		}

		// A run killed before it told: one deleted, the next about to be
		write(t, filepath.Join(w.dir, "untold"), "acme/api\t"+w.clone+"\tgone\nacme/api\t"+w.clone+"\topen\n")
		w.run("killed before", "normal|1 merged branch deleted|api: gone|https://github.com/acme/api/branches|-|-")
		w.run("told once")
	}
}

// The same again: nothing written, or deck would read it all again
func TestLocalWorkSame(t *testing.T) {
	w := newLocalWorld(t)
	for _, b := range []string{"a", "b", "c", "d", "e", "f"} {
		w.branch(b, true)
	}
	w.run("the first run")
	was, _ := os.ReadFile(filepath.Join(w.dir, "squashed"))
	if n := strings.Count(string(was), " not\n"); n != 6 {
		t.Fatalf("%d verdicts: %s", n, was)
	}
	for range 5 {
		w.run("the same")
		if now, _ := os.ReadFile(filepath.Join(w.dir, "squashed")); string(now) != string(was) {
			t.Fatalf("the same verdicts, written again:\n%s\n%s", was, now)
		}
	}
	w.git(w.clone, "branch", "-qD", "a")
	if r := w.fine(w.track("local-work", "--cached"), "--cached"); len(r.rows) != 6 {
		t.Errorf("--cached: %q", r.rows)
	}
}

func TestLocalWorkUnconfigured(t *testing.T) {
	w := newWorld(t, `{}`)
	for i, want := range [][]string{{"notify-send"}, nil} {
		r := w.track("local-work")
		if r.code != 2 {
			t.Errorf("run %d: exit %d", i, r.code)
		}
		w.same("told", r.told, want...)
	}
}
