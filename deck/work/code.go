package work

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Code: a checkout's code as deck's Code tab shows it, all of it read from one
// snapshot, a git tree: written to between two diffs, they'd disagree
type Code struct {
	Whole string // all since its branch forked, committed or not, pushed or not
	Fresh string // what changed since it was last marked seen (Mark)
	Seen  string // that mark's commit, or the one I last reviewed; "": never
	// What Mark keeps: where, under which name, the tree shown, what it
	// forked off
	Dir, Mark, Tree, Base string
	Pushed                map[string]FileHunks // from its base to what's pushed, by old path
	Local                 map[string]FileHunks // from what's pushed to the snapshot, by new path
	SameBase              bool                 // what's pushed forked there too: its old lines' numbers hold
	OnPR                  bool                 // what's pushed is on one of the pull requests' branches asked about
	Behind                bool                 // its pull request has commits it hasn't: the rest left out
}

// FileHunks: From: its old path
type FileHunks struct {
	From  string
	Hunks []Hunk
}

// Hunk: as in @@ -Old,OldN +New,NewN @@, no context: of 0 lines, after that one
type Hunk struct{ Old, OldN, New, NewN int }

// seenRefs: the marks, a commit each: its tree what was seen, its parent what
// that forked off. Refs, so that git's gc leaves them
const seenRefs = "refs/deck/seen"

const seenKept = 90 * 24 * time.Hour

func seenRef(mark string) string { return fmt.Sprintf("%s/%x", seenRefs, sha1.Sum([]byte(mark))) }

// trees: a diff between two trees, whatever my git's configured
var trees = []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/"}

// CodeOf: mark: "": its branch's. base: the branch it merges into; "": the
// default one. head: its pull request's commit on GitHub; "": none, or not
// known. prs: the branches OnPR is about
func CodeOf(ctx context.Context, dir, mark, base, head string, prs ...string) (Code, error) {
	top, err := git(ctx, 0, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Code{}, err
	}
	dir = strings.TrimRight(top, "\n")
	c := Code{Dir: dir, Mark: mark}
	branch, _ := git(ctx, 0, dir, "symbolic-ref", "-q", "--short", "HEAD")
	branch = strings.TrimSpace(branch)
	if c.Mark == "" {
		if c.Mark = "branch:" + branch; branch == "" {
			c.Mark = "dir:" + dir
		}
	}
	at := commit(ctx, dir, "HEAD")
	if at == "" { // no commit yet
		at = emptyTree(ctx, dir)
	} else {
		c.Base = at // no default branch known: what's uncommitted alone
		for _, b := range []string{base, "HEAD"} {
			if b == "" {
				continue
			}
			if out, err := git(ctx, 0, dir, "merge-base", "HEAD", "refs/remotes/origin/"+b); err == nil {
				c.Base = strings.TrimSpace(out)
				break
			}
		}
	}
	pushed, behind := pushedTo(ctx, dir, branch, at, head)
	if behind {
		c.Behind = true
		return c, nil
	}
	if len(prs) > 0 && c.Base != "" {
		args := []string{"for-each-ref", "--count=1", "--format=%(refname)", "--contains", pushed}
		for _, b := range prs {
			args = append(args, "refs/remotes/origin/"+b)
		}
		on, err := git(ctx, 0, dir, args...)
		c.OnPR = err == nil && strings.TrimSpace(on) != ""
	}
	tree, left, err := snapshot(ctx, dir)
	if err != nil {
		return c, err
	}
	c.Tree = tree
	from := c.Base
	if from == "" {
		from = at
	}
	if c.Whole, err = git(ctx, 0, dir, append(trees, from, tree)...); err != nil {
		return c, err
	}
	for _, f := range left {
		c.Whole += "diff --git a/" + f + " b/" + f + "\nnew file\nBinary files /dev/null and b/" + f + " differ\n"
	}
	if c.Local, err = hunks(ctx, dir, pushed, tree); err != nil {
		return c, err
	}
	for _, f := range left {
		c.Local[f] = FileHunks{From: f}
	}
	if c.Pushed, err = hunks(ctx, dir, from, pushed); err != nil {
		return c, err
	}
	if c.Base != "" {
		forked, _ := git(ctx, 0, dir, "merge-base", pushed, c.Base)
		c.SameBase = strings.TrimSpace(forked) == c.Base
	}
	seen, was := marked(ctx, dir, c.Mark)
	c.Seen, c.Fresh = fresh(ctx, dir, seen, was, tree, from)
	return c, nil
}

// OnOrigin: whether branch is one of origin's, as last fetched. "HEAD": its
// default one
func OnOrigin(ctx context.Context, dir, branch string) bool {
	return commit(ctx, dir, "refs/remotes/origin/"+branch) != ""
}

func commit(ctx context.Context, dir, rev string) string {
	out, _ := git(ctx, 0, dir, "rev-parse", "-q", "--verify", rev+"^{commit}")
	return strings.TrimSpace(out)
}

func isAncestor(ctx context.Context, dir, a, b string) bool {
	_, err := git(ctx, 0, dir, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// pushedTo: the commit what's local is told from. behind: head has commits
// at hasn't, none the other way; or isn't here at all
func pushedTo(ctx context.Context, dir, branch, at, head string) (pushed string, behind bool) {
	if head != "" {
		if commit(ctx, dir, head) == "" {
			return "", true
		}
		return head, head != at && isAncestor(ctx, dir, at, head)
	}
	if branch != "" {
		if on := commit(ctx, dir, "refs/remotes/origin/"+branch); on != "" {
			if isAncestor(ctx, dir, at, on) { // behind it: nothing local but what's uncommitted
				return at, false
			}
			return on, false
		}
	}
	list, _ := git(ctx, 0, dir, "rev-list", "--reverse", at, "--not", "--remotes")
	first, _, _ := strings.Cut(list, "\n")
	if first == "" {
		return at, false
	}
	if p := commit(ctx, dir, first+"^"); p != "" {
		return p, false
	}
	return emptyTree(ctx, dir), false
}

// snapshotMost: untracked files bigger, or past so many, are left out of the
// snapshot: git would keep a copy of each
const (
	snapshotMost = 1 << 20
	snapshotAll  = 2000
)

// snapshot: dir's files, as a tree, through an index of its own: the
// checkout's is left alone. left: untracked files not in it
func snapshot(ctx context.Context, dir string) (tree string, left []string, err error) {
	index, err := git(ctx, 0, dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", nil, err
	}
	tmp, err := os.MkdirTemp("", "deck-index-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(tmp)
	own := filepath.Join(tmp, "index")
	if err := copyIndex(strings.TrimRight(index, "\n"), own); err != nil {
		return "", nil, err
	}
	run := func(in string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.safecrlf=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_INDEX_FILE="+own)
		cmd.Stdin = strings.NewReader(in)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			if why := strings.TrimSpace(stderr.String()); why != "" {
				return "", errors.New(why)
			}
			return "", err
		}
		return out.String(), nil
	}
	if _, err := run("", "add", "-u"); err != nil {
		return "", nil, err
	}
	others, err := run("", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", nil, err
	}
	var add strings.Builder
	n := 0
	for f := range strings.SplitSeq(others, "\x00") {
		if f == "" || strings.HasSuffix(f, "/") { // another repository
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, f))
		if err != nil || info.Mode()&(os.ModeNamedPipe|os.ModeSocket|os.ModeDevice) != 0 {
			continue
		}
		if n++; n > snapshotAll || info.Size() > snapshotMost {
			left = append(left, f)
			continue
		}
		add.WriteString(f + "\x00")
	}
	if add.Len() > 0 { // --remove: gone meanwhile, not an error
		if _, err := run(add.String(), "update-index", "--add", "--remove", "-z", "--stdin"); err != nil {
			return "", nil, err
		}
	}
	tree, err = run("", "write-tree")
	return strings.TrimSpace(tree), left, err
}

// copyIndex: its time too: git reads again the files changed since then
func copyIndex(from, to string) error {
	src, err := os.Open(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err := errors.Join(err, dst.Close()); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

func hunks(ctx context.Context, dir, from, to string) (map[string]FileHunks, error) {
	out, err := git(ctx, 0, dir, append(trees, "-U0", from, to)...)
	if err != nil {
		return nil, err
	}
	files := map[string]FileHunks{}
	var f FileHunks
	path, skip := "", 0
	keep := func() {
		if path != "" {
			files[path] = f
		}
	}
	for l := range strings.SplitSeq(out, "\n") {
		switch {
		case strings.HasPrefix(l, `\`):
		case skip > 0: // code: a line of it may read as a header
			skip--
		case strings.HasPrefix(l, "diff --git "):
			keep()
			path = DiffPath(l)
			f = FileHunks{From: path}
		case strings.HasPrefix(l, "rename from "):
			f.From = Unquoted(strings.TrimPrefix(l, "rename from "))
		case strings.HasPrefix(l, "rename to "):
			path = Unquoted(strings.TrimPrefix(l, "rename to "))
		case strings.HasPrefix(l, "@@ "):
			var h Hunk
			at := strings.Fields(l)
			if len(at) < 3 {
				continue
			}
			h.Old, h.OldN = hunkSide(at[1])
			h.New, h.NewN = hunkSide(at[2])
			f.Hunks = append(f.Hunks, h)
			skip = h.OldN + h.NewN
		}
	}
	keep()
	return files, nil
}

// DiffPath: the new path a "diff --git a/… b/…" line tells. Renamed: its
// "rename to" tells better, a " b/" in either being ambiguous here
func DiffPath(line string) string {
	both := strings.TrimPrefix(line, "diff --git ")
	if strings.HasSuffix(both, `"`) {
		if i := strings.LastIndex(both, ` "b/`); i >= 0 {
			return strings.TrimPrefix(Unquoted(both[i+1:]), "b/")
		}
	}
	if n := len(both) - len("a/ b/"); n > 0 && n%2 == 0 { // the same one twice
		if path := both[len(both)-n/2:]; both == "a/"+path+" b/"+path {
			return path
		}
	}
	_, path, _ := strings.Cut(both, " b/")
	return path
}

// Unquoted: a path as git quotes those with a quote, a backslash, a control
// character, or (GitHub's) any but ASCII. One with a control character: its
// escapes left, as it's shown too
func Unquoted(path string) string {
	if len(path) < 2 || path[0] != '"' || path[len(path)-1] != '"' {
		return path
	}
	plain, err := strconv.Unquote(path)
	if err != nil || strings.ContainsFunc(plain, unicode.IsControl) || !utf8.ValidString(plain) {
		return path[1 : len(path)-1]
	}
	return plain
}

func hunkSide(s string) (at, n int) {
	from, count, ok := strings.Cut(s[1:], ",")
	at, _ = strconv.Atoi(from)
	if n = 1; ok {
		n, _ = strconv.Atoi(count)
	}
	return at, n
}

// marked: mark's commit and what it forked off; "": never
func marked(ctx context.Context, dir, mark string) (seen, was string) {
	if seen = commit(ctx, dir, seenRef(mark)); seen != "" {
		was = commit(ctx, dir, seen+"^")
	}
	return seen, was
}

// fresh: what tree has since seen, forked off was. That one had another base: put
// on this one first, so what the base brought isn't told as new. The files
// that conflicts in are whole again
func fresh(ctx context.Context, dir, seen, was, tree, base string) (at, diff string) {
	if seen == "" {
		return "", ""
	}
	from := seen
	var clash []string
	if was != "" && was != base && commit(ctx, dir, base) != "" {
		out, err := git(ctx, 0, dir, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", "--merge-base="+was, base, seen)
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return "", "" // git older than 2.40, say: as never seen
		}
		parts := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
		if from = parts[0]; err != nil {
			clash = parts[1:]
		}
	}
	args := append(append([]string{"--literal-pathspecs"}, trees...), from, tree)
	if len(clash) == 0 {
		diff, err := git(ctx, 0, dir, args...)
		if err != nil {
			return "", ""
		}
		return seen, diff
	}
	args = append(append([]string{}, trees...), from, tree, "--", ".")
	for _, f := range clash {
		args = append(args, ":(top,exclude,literal)"+f)
	}
	diff, err := git(ctx, 0, dir, args...)
	args = append(append([]string{"--literal-pathspecs"}, trees...), base, tree, "--")
	whole, err2 := git(ctx, 0, dir, append(args, clash...)...)
	if err != nil || err2 != nil {
		return "", ""
	}
	return seen, diff + whole
}

// PRCode: a pull request checked out nowhere: what's new on it alone, its
// diff being GitHub's. From its clone, what it lacks fetched. reviewed: the
// commit I last reviewed ("": none), asked when it was never marked seen: new
// since then
func PRCode(ctx context.Context, repo, number, mark, base, head string, reviewed func() (string, error)) (Code, error) {
	dir, err := Clone(ctx, repo)
	if err != nil {
		return Code{}, err
	}
	if commit(ctx, dir, head) == "" {
		if err := Prefetch(ctx, dir, repo, number); err != nil {
			return Code{}, err
		}
		if commit(ctx, dir, head) == "" {
			return Code{}, errors.New("its commit isn't there: pushed to since, maybe")
		}
	}
	if base == "" {
		def, _ := git(ctx, 0, dir, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD")
		if base = strings.TrimPrefix(strings.TrimSpace(def), "origin/"); base == "" {
			return Code{}, errors.New("its clone's default branch isn't known")
		}
	}
	// A ref of deck's own, for a moment: my origin/<base> is left as it is
	// (--refmap=: git would move it all the same)
	ref := "refs/deck/base/" + number
	if _, err := git(ctx, 120*time.Second, dir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", "+refs/heads/"+base+":"+ref); err != nil {
		return Code{}, err
	}
	onto := commit(ctx, dir, ref)
	forked, err := git(ctx, 0, dir, "merge-base", head, onto)
	_, _ = git(ctx, 0, dir, "update-ref", "-d", ref)
	if err != nil {
		return Code{}, err
	}
	tree, err := git(ctx, 0, dir, "rev-parse", head+"^{tree}")
	if err != nil {
		return Code{}, err
	}
	c := Code{Dir: dir, Mark: mark, Tree: strings.TrimSpace(tree), Base: strings.TrimSpace(forked)}
	seen, was := marked(ctx, dir, mark)
	if seen == "" && reviewed != nil {
		at, err := reviewed()
		if err != nil {
			return Code{}, err
		}
		if seen, was = reviewedAt(ctx, dir, at, onto); seen == "" {
			return c, nil
		}
	}
	c.Seen, c.Fresh = fresh(ctx, dir, seen, was, c.Tree, c.Base)
	return c, nil
}

// reviewedAt: at, fetched when it isn't there (force-pushed away, say), and
// what it forked off; "": gone
func reviewedAt(ctx context.Context, dir, at, onto string) (seen, was string) {
	if at == "" {
		return "", ""
	}
	if commit(ctx, dir, at) == "" {
		_, _ = git(ctx, 120*time.Second, dir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", at)
	}
	if seen = commit(ctx, dir, at); seen == "" {
		return "", ""
	}
	forked, err := git(ctx, 0, dir, "merge-base", seen, onto)
	if err != nil {
		return "", ""
	}
	return seen, strings.TrimSpace(forked)
}

// Mark: tree seen, forked off base ("": nothing): the commit it's kept as.
// The marks left for long go
func Mark(ctx context.Context, dir, mark, tree, base string) (string, error) {
	args := []string{"-c", "user.name=deck", "-c", "user.email=deck@localhost", "-c", "commit.gpgSign=false", "commit-tree", tree, "-m", "seen in deck: " + mark}
	if base != "" {
		args = append(args, "-p", base)
	}
	out, err := git(ctx, 0, dir, args...)
	if err != nil {
		return "", err
	}
	at := strings.TrimSpace(out)
	if _, err := git(ctx, 0, dir, "update-ref", seenRef(mark), at); err != nil {
		return "", err
	}
	refs, _ := git(ctx, 0, dir, "for-each-ref", "--format=%(refname) %(committerdate:unix)", seenRefs+"/")
	for l := range strings.Lines(refs) {
		ref, when, _ := strings.Cut(strings.TrimSpace(l), " ")
		if t, err := strconv.ParseInt(when, 10, 64); err == nil && time.Since(time.Unix(t, 0)) > seenKept {
			_, _ = git(ctx, 0, dir, "update-ref", "-d", ref)
		}
	}
	return at, nil
}

// Tree: dir's files as they are, uncommitted and untracked too, as a git tree
func Tree(ctx context.Context, dir string) (string, error) {
	tree, _, err := snapshot(ctx, dir)
	return tree, err
}

// Repo: the GitHub repository dir's origin is (owner/repo); "": none
func Repo(ctx context.Context, dir string) string {
	o, _ := origin(ctx, dir)
	if m := githubRepo.FindStringSubmatch(o); m != nil {
		return m[1]
	}
	return ""
}

// Messages: the commits' since base, the oldest first
func Messages(ctx context.Context, dir, base string) string {
	out, _ := git(ctx, 0, dir, "log", "--reverse", "--no-merges", "--format=%B", base+"..HEAD")
	return strings.TrimSpace(out)
}

// Added: a file's new lines from one tree to another, those removed left out
type Added struct {
	Path  string
	Hunks []AddedLines
}

// AddedLines: From: the first one's number
type AddedLines struct {
	From  int
	Lines []string
}

// AddedTo: a file only cut from has no hunk
func AddedTo(ctx context.Context, dir, from, to string) ([]Added, error) {
	out, err := git(ctx, 0, dir, append(trees, "-U0", from, to)...)
	if err != nil {
		return nil, err
	}
	var files []Added
	olds, news := 0, 0 // lines left in the hunk: one may read as a header
	for l := range strings.SplitSeq(out, "\n") {
		n := len(files) - 1
		switch {
		case strings.HasPrefix(l, `\`):
		case olds > 0 && strings.HasPrefix(l, "-"):
			olds--
		case news > 0 && strings.HasPrefix(l, "+"):
			news--
			h := &files[n].Hunks[len(files[n].Hunks)-1]
			h.Lines = append(h.Lines, l[1:])
		case strings.HasPrefix(l, "diff --git "):
			files = append(files, Added{Path: DiffPath(l)})
		case strings.HasPrefix(l, "rename to "):
			files[n].Path = Unquoted(strings.TrimPrefix(l, "rename to "))
		case strings.HasPrefix(l, "@@ "):
			at := strings.Fields(l)
			if len(at) < 3 {
				continue
			}
			_, olds = hunkSide(at[1])
			var start int
			if start, news = hunkSide(at[2]); news > 0 {
				files[n].Hunks = append(files[n].Hunks, AddedLines{From: start})
			}
		}
	}
	return files, nil
}
