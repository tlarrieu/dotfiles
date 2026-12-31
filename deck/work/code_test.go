package work

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// codeRepo: a clone on feat, off main, both pushed
type codeRepo struct {
	t   *testing.T
	dir string
}

func newCodeRepo(t *testing.T) codeRepo {
	t.Helper()
	h := t.TempDir()
	r := codeRepo{t, filepath.Join(h, "w")}
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", filepath.Join(h, "origin.git")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	_ = os.MkdirAll(r.dir, 0o755)
	r.git("init", "-q", "-b", "main")
	r.git("remote", "add", "origin", filepath.Join(h, "origin.git"))
	r.write("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n")
	r.write("b.txt", "b\n")
	r.commit("base")
	r.git("push", "-q", "origin", "main")
	r.git("remote", "set-head", "origin", "main")
	r.git("checkout", "-qb", "feat")
	return r
}

func (r codeRepo) git(args ...string) string { r.t.Helper(); return run(r.t, r.dir, args...) }

func (r codeRepo) write(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r codeRepo) commit(what string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-qm", what)
}

func (r codeRepo) code(head string, prs ...string) Code {
	r.t.Helper()
	c, err := CodeOf(context.Background(), r.dir, "", "", head, prs...)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r codeRepo) see(c Code) {
	r.t.Helper()
	if _, err := Mark(context.Background(), c.Dir, c.Mark, c.Tree, c.Base); err != nil {
		r.t.Fatal(err)
	}
}

func (r codeRepo) head() string { return strings.TrimSpace(r.git("rev-parse", "HEAD")) }

// changed: a diff's added and removed lines
func changed(diff string) string {
	var out []string
	for l := range strings.SplitSeq(diff, "\n") {
		if (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-")) && !strings.HasPrefix(l, "+++ ") && !strings.HasPrefix(l, "--- ") {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

func TestCodeWhole(t *testing.T) {
	r := newCodeRepo(t)
	r.write("a.txt", "1\npushed\n3\n4\n5\n6\n7\n8\n9\n")
	r.commit("pushed")
	r.git("push", "-qu", "origin", "feat")
	r.write("a.txt", "1\npushed\n3\n4\nunpushed\n5\n6\n7\n8\n9\n")
	r.commit("unpushed")
	r.write("a.txt", "1\npushed\n3\n4\nunpushed\n5\n6\n7\n9\n")
	r.write("new é.txt", "new\n")
	r.write("big.bin", strings.Repeat("x", snapshotMost+1))
	r.git("add", "-N", "new é.txt")
	before, index := r.git("status", "--porcelain"), r.git("ls-files", "-s")
	c := r.code("")
	if got := changed(c.Whole); got != "-2 +pushed +unpushed -8 +new" {
		t.Errorf("whole: %s\n%s", got, c.Whole)
	}
	if !strings.Contains(c.Whole, " b/new é.txt\n") || !strings.Contains(c.Whole, "Binary files /dev/null and b/big.bin differ") {
		t.Errorf("its new files:\n%s", c.Whole)
	}
	if got, want := c.Local["a.txt"].Hunks, []Hunk{{4, 0, 5, 1}, {8, 1, 8, 0}}; !reflect.DeepEqual(got, want) {
		t.Errorf("local: %v, want %v", got, want)
	}
	if got := c.Local["new é.txt"].Hunks; !reflect.DeepEqual(got, []Hunk{{0, 0, 1, 1}}) {
		t.Errorf("a new file, local: %v", got)
	}
	if _, ok := c.Local["big.bin"]; !ok || !c.SameBase || c.Behind || c.Seen != "" || c.Fresh != "" {
		t.Errorf("%+v", c)
	}
	if got := c.Pushed["a.txt"].Hunks; !reflect.DeepEqual(got, []Hunk{{2, 1, 2, 1}}) {
		t.Errorf("pushed: %v", got)
	}
	if after := r.git("status", "--porcelain"); after != before || r.git("ls-files", "-s") != index {
		t.Errorf("the checkout touched: %s, was %s", after, before)
	}
	// Never pushed: all of it local
	r.git("checkout", "-qf", "-b", "fresh", "origin/main")
	r.write("b.txt", "bb\n")
	r.commit("one")
	if c := r.code(""); !reflect.DeepEqual(c.Local["b.txt"].Hunks, []Hunk{{1, 1, 1, 1}}) {
		t.Errorf("never pushed: %+v", c.Local)
	}
}

func TestCodeOfPR(t *testing.T) {
	r := newCodeRepo(t)
	r.write("b.txt", "bb\n")
	r.commit("pushed")
	r.git("push", "-qu", "origin", "feat")
	head := r.head()
	if c := r.code(head, "feat"); c.Behind || !c.OnPR || len(c.Local) != 0 {
		t.Errorf("as on GitHub: %+v", c)
	}
	r.git("reset", "-q", "--hard", "HEAD^")
	if c := r.code(head); !c.Behind {
		t.Errorf("behind it: %+v", c)
	}
	if c := r.code(strings.Repeat("1", 40)); !c.Behind {
		t.Errorf("its commit not here: %+v", c)
	}
	// Rebased, not pushed: the base's changes aren't local work's
	r.git("checkout", "-q", "main")
	r.write("a.txt", "base\n1\n2\n3\n4\n5\n6\n7\n8\n9\n")
	r.commit("base moves")
	r.git("push", "-q", "origin", "main")
	r.git("checkout", "-q", "feat")
	r.git("reset", "-q", "--hard", head)
	r.git("rebase", "-q", "main")
	c := r.code(head)
	if c.Behind || changed(c.Whole) != "-b +bb" || len(c.Local["b.txt"].Hunks) != 0 || c.SameBase {
		t.Errorf("rebased: %+v", c)
	}
}

func TestCodeFresh(t *testing.T) {
	r := newCodeRepo(t)
	r.write("b.txt", "seen\n")
	r.see(r.code(""))
	if c := r.code(""); c.Seen == "" || c.Fresh != "" {
		t.Fatalf("just seen: %+v", c)
	}
	// Committed, pushed: nothing new
	r.commit("one")
	r.git("push", "-qu", "origin", "feat")
	if c := r.code(""); c.Fresh != "" {
		t.Errorf("pushed: new:\n%s", c.Fresh)
	}
	r.write("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\nnew\n")
	r.write("c.txt", "c\n")
	if got := changed(r.code("").Fresh); got != "+new +c" {
		t.Errorf("since: %s", got)
	}
	r.commit("two")
	if got := changed(r.code("").Fresh); got != "+new +c" {
		t.Errorf("committed: %s", got)
	}
	// The base moves, the branch on it: what it brings isn't new
	r.git("checkout", "-q", "main")
	r.write("a.txt", "base\n1\n2\n3\n4\n5\n6\n7\n8\n9\n")
	r.commit("base moves")
	r.git("push", "-q", "origin", "main")
	r.git("checkout", "-q", "feat")
	r.git("rebase", "-q", "main")
	if got := changed(r.code("").Fresh); got != "+new +c" {
		t.Errorf("rebased: %s", got)
	}
	// Another branch: its own mark
	r.git("checkout", "-qb", "other")
	if c := r.code(""); c.Seen != "" {
		t.Errorf("another branch: %+v", c)
	}
}

// The base changes the lines I saw changed: that file whole again, no
// conflict marks; the others as ever
func TestCodeFreshClash(t *testing.T) {
	r := newCodeRepo(t)
	r.write("b.txt", "mine\n")
	r.write("a.txt", "1\nmine\n3\n4\n5\n6\n7\n8\n9\n")
	r.commit("mine")
	r.see(r.code(""))
	r.git("checkout", "-q", "main")
	r.write("b.txt", "theirs\n")
	r.commit("theirs")
	r.git("push", "-q", "origin", "main")
	r.git("checkout", "-q", "feat")
	_ = exec.Command("git", "-C", r.dir, "rebase", "-q", "main").Run()
	r.write("b.txt", "both\n")
	r.git("add", "b.txt")
	r.git("-c", "core.editor=true", "rebase", "--continue")
	r.write("a.txt", "1\nmine\n3\n4\n5\n6\n7\n8\n9\nnew\n")
	c := r.code("")
	if got := changed(c.Fresh); got != "+new -theirs +both" {
		t.Errorf("%s\n%s", got, c.Fresh)
	}
}

// Lines of code that read as a diff's headers
func TestHunksOfDiffs(t *testing.T) {
	r := newCodeRepo(t)
	r.write("q.sql", "-- one\n++ two\n")
	r.commit("sql")
	r.write("q.sql", "x\n")
	r.write("b.txt", "bb\n")
	got, err := hunks(context.Background(), r.dir, "HEAD", r.code("").Tree)
	want := map[string]FileHunks{"q.sql": {"q.sql", []Hunk{{1, 2, 1, 1}}}, "b.txt": {"b.txt", []Hunk{{1, 1, 1, 1}}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v %v", got, err)
	}
	r.git("mv", "a.txt", "moved.txt")
	if f, ok := r.code("").Local["moved.txt"]; !ok || f.From != "a.txt" {
		t.Errorf("renamed: %+v", f)
	}
}

func TestCodeNoCommit(t *testing.T) {
	r := codeRepo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("a.txt", "a\n")
	c := r.code("")
	if changed(c.Whole) != "+a" {
		t.Errorf("%+v", c)
	}
	r.see(c)
	r.write("a.txt", "a\nb\n")
	if got := changed(r.code("").Fresh); got != "+b" {
		t.Errorf("since: %s", got)
	}
}

// Someone else's pull request, from my clone: pushed to since, rebased too
func TestPRCode(t *testing.T) {
	h := home(t)
	r := codeRepo{t, h + "/dev/repo"}
	up := filepath.Join(h, "github.com", "acme", "api.git")
	_ = os.MkdirAll(filepath.Dir(up), 0o755)
	run(t, h, "init", "-q", "--bare", "-b", "main", up)
	r.git("remote", "set-url", "origin", up)
	r.git("push", "-q", "origin", "HEAD:refs/heads/main")
	r.git("fetch", "-q", "origin")
	r.git("remote", "set-head", "origin", "main")
	them := codeRepo{t, filepath.Join(h, "them")}
	run(t, h, "clone", "-q", up, them.dir)
	push := func() string {
		them.git("push", "-qf", "origin", "HEAD:refs/pull/7/head")
		return them.head()
	}
	last := ""
	reviewed := func() (string, error) { return last, nil }
	code := func(head string) Code {
		t.Helper()
		c, err := PRCode(context.Background(), "acme/api", "7", "pull:acme/api#7", "", head, reviewed)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	them.git("checkout", "-qb", "theirs")
	them.write("n.txt", "one\n")
	them.commit("one")
	c := code(push())
	if c.Seen != "" || c.Fresh != "" {
		t.Fatalf("never seen: %+v", c)
	}

	// Never marked, reviewed: new since then; rebased since, from a commit
	// no longer on it; one that's gone: never seen
	last = them.head()
	if c := code(them.head()); c.Seen != last || c.Fresh != "" {
		t.Errorf("reviewed as it is: %+v", c)
	}
	them.write("r.txt", "since\n")
	them.commit("since")
	if c := code(push()); c.Seen != last || changed(c.Fresh) != "+since" {
		t.Errorf("since my review: %+v", c)
	}
	them.git("checkout", "-q", "main")
	them.write("early.txt", "early\n")
	them.commit("base moves early")
	them.git("push", "-q", "origin", "main")
	them.git("checkout", "-q", "theirs")
	them.git("rebase", "-q", "main")
	if c := code(push()); c.Seen != last || changed(c.Fresh) != "+since" {
		t.Errorf("rebased since my review: %+v", c)
	}
	run(t, up, "config", "uploadpack.allowAnySHA1InWant", "true") // as GitHub
	them.write("r.txt", "since\nread\n")
	them.commit("read")
	last = push()
	them.write("r.txt", "since\nread\nafter\n")
	them.git("commit", "-qa", "--amend", "-m", "after")
	head := push()
	if commit(context.Background(), r.dir, last) != "" {
		t.Fatal("already in my clone")
	}
	if c := code(head); c.Seen != last || changed(c.Fresh) != "+after" {
		t.Errorf("reviewed, not in my clone: %+v", c)
	}
	last = strings.Repeat("1", 40)
	if c := code(them.head()); c.Seen != "" || c.Fresh != "" || c.Tree == "" {
		t.Errorf("reviewed, gone: %+v", c)
	}
	them.git("reset", "-q", "--hard", "HEAD~1")
	last = push() // on a mark, never asked about
	r.see(code(last))
	reviewed = func() (string, error) { t.Error("asked, though marked"); return "", nil }
	them.write("n.txt", "one\ntwo\n")
	them.commit("two")
	if got := changed(code(push()).Fresh); got != "+two" {
		t.Errorf("pushed to since: %s", got)
	}
	was := r.git("rev-parse", "refs/remotes/origin/main")
	them.git("checkout", "-q", "main")
	them.write("base.txt", "base\n")
	them.commit("base moves")
	them.git("push", "-q", "origin", "main")
	them.git("checkout", "-q", "theirs")
	them.git("rebase", "-q", "main")
	if got := changed(code(push()).Fresh); got != "+two" {
		t.Errorf("rebased: %s", got)
	}
	if r.git("rev-parse", "refs/remotes/origin/main") != was || strings.Contains(r.git("for-each-ref"), "refs/deck/base") {
		t.Error("my clone's refs touched, or deck's left there")
	}
	if _, err := PRCode(context.Background(), "acme/none", "7", "x", "", "x", nil); err == nil {
		t.Error("no clone, no error")
	}
}

func TestDiffPath(t *testing.T) {
	for line, want := range map[string]string{
		`a/app/x.rb b/app/x.rb`:                       "app/x.rb",
		`a/my b/x.go b/my b/x.go`:                     "my b/x.go",
		`a/old.go b/new.go`:                           "new.go",
		`"a/a\"b.go" "b/a\"b.go"`:                     `a"b.go`,
		`"a/\303\251t\303\251" "b/\303\251t\303\251"`: "été",
		`a/plain "b/back\\slash"`:                     `back\slash`,
		`"a/tab\tin" "b/tab\tin"`:                     `tab\tin`,
		`"a/quo\"te" b/plain`:                         "plain",
	} {
		if got := DiffPath("diff --git " + line); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

// Lines reading as a diff's headers are lines; renamed, cut from, new
func TestAddedTo(t *testing.T) {
	r := newCodeRepo(t)
	from := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	r.git("mv", "b.txt", "c.txt")
	r.write("a.txt", "1\n++ b/x\n-- y\n4\n5\n6\n7\n8\n")
	r.write("new.txt", "@@ -1 +1 @@\ndiff --git a/x b/x\n")
	tree, err := Tree(t.Context(), r.dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := AddedTo(t.Context(), r.dir, from, tree)
	want := []Added{{Path: "a.txt", Hunks: []AddedLines{{From: 2, Lines: []string{"++ b/x", "-- y"}}}}, {Path: "c.txt"},
		{Path: "new.txt", Hunks: []AddedLines{{From: 1, Lines: []string{"@@ -1 +1 @@", "diff --git a/x b/x"}}}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}
