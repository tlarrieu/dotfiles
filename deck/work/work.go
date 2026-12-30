// Package work: deck's helpers about clones and the work in them, running
// git
package work

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/source"
)

// PRRefs: where a pull request's head is kept, fetched: deck's T making a
// worktree at it, agent-pr's having its commit already
const PRRefs = "refs/deck/pull"

// oldPRRefs: where merge refs were kept, for neovim's :Review (gone): all of
// them pruned
const oldPRRefs = "refs/codediff/pull-requests/origin"

// git: git run in dir (limit: at most; 0, none), never prompting; its
// output, stderr the error's when it fails
func git(ctx context.Context, limit time.Duration, dir string, args ...string) (string, error) {
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	if err != nil && strings.TrimSpace(stderr.String()) != "" {
		err = errors.New(strings.TrimSpace(stderr.String()))
	}
	return out.String(), err
}

// clones: ~/dev/*/, ~/git/*
func clones() []string {
	home, _ := os.UserHomeDir()
	var out []string
	for _, root := range []string{"dev", "git"} {
		matches, _ := filepath.Glob(filepath.Join(home, root, "*"))
		sort.Strings(matches)
		for _, m := range matches {
			if info, err := os.Stat(m); err == nil && info.IsDir() {
				out = append(out, m)
			}
		}
	}
	return out
}

// origin: its .git and trailing / left out
func origin(ctx context.Context, dir string) (string, bool) {
	out, err := git(ctx, 0, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", false
	}
	o := strings.TrimSuffix(strings.TrimRight(out, "\n"), ".git")
	return strings.TrimSuffix(o, "/"), true
}

// Clone: the one whose origin is owner/repo, in any remote URL form
func Clone(ctx context.Context, repo string) (string, error) {
	repo = strings.ToLower(repo)
	for _, dir := range clones() {
		if o, ok := origin(ctx, dir); ok {
			o = strings.ToLower(o)
			if strings.HasSuffix(o, "/"+repo) || strings.HasSuffix(o, ":"+repo) {
				return dir, nil
			}
		}
	}
	return "", errors.New("no clone of " + repo + " in ~/dev or ~/git")
}

// Prefetch: into dir, else its clone, so that a worktree at it is then made
// without a fetch
func Prefetch(ctx context.Context, dir, repo, number string) error {
	if info, err := os.Stat(dir); dir == "" || err != nil || !info.IsDir() {
		if dir, err = Clone(ctx, repo); err != nil {
			return err
		}
	}
	_, err := git(ctx, 120*time.Second, dir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "origin",
		"+refs/pull/"+number+"/head:"+PRRefs+"/"+number)
	return err
}

var githubRepo = regexp.MustCompile(`github\.com[:/](.*/.*)$`)

// PrunePRRefs: but for those kept (<owner/repo>#<number>, the ones I'm asked
// to review), their objects left to git's gc. The refs deleted
func PrunePRRefs(ctx context.Context, keep []string) []string {
	kept := map[string]bool{}
	for _, k := range keep {
		kept[strings.ToLower(k)] = true
	}
	var deleted []string
	for _, dir := range clones() {
		refs, err := git(ctx, 0, dir, "for-each-ref", "--format=%(refname)", PRRefs+"/", oldPRRefs+"/")
		if err != nil || strings.TrimSpace(refs) == "" {
			continue
		}
		o, ok := origin(ctx, dir)
		if !ok {
			continue
		}
		m := githubRepo.FindStringSubmatch(o)
		if m == nil {
			continue
		}
		var deletes []string
		for _, ref := range strings.Split(strings.TrimRight(refs, "\n"), "\n") {
			number, _, _ := strings.Cut(strings.TrimPrefix(ref, PRRefs+"/"), "/")
			if !strings.HasPrefix(ref, oldPRRefs+"/") && kept[strings.ToLower(m[1])+"#"+number] {
				continue
			}
			deletes = append(deletes, "delete "+ref)
			deleted = append(deleted, ref)
		}
		if len(deletes) > 0 {
			cmd := exec.CommandContext(ctx, "git", "-C", dir, "update-ref", "--stdin")
			cmd.Stdin = strings.NewReader(strings.Join(deletes, "\n") + "\n") // each line ended: git drops an unended one
			_ = cmd.Run()
		}
	}
	return deleted
}

var diff = []string{"--no-optional-locks", "diff", "--no-color", "--no-ext-diff"}

// Diff: from where its branch forked off origin's default one, with what's
// uncommitted, untracked files aside. No default branch known: what's
// uncommitted alone
func Diff(ctx context.Context, dir string) (string, error) {
	base := forked(ctx, dir)
	if base == "" {
		base = "HEAD"
	}
	return git(ctx, 0, dir, append(diff, base)...)
}

// forked: "": the default branch not known
func forked(ctx context.Context, dir string) string {
	base, err := git(ctx, 0, dir, "merge-base", "HEAD", "origin/HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(base)
}

// Pending: the work in dir not on origin yet: its commits no remote branch
// has (from the first of them on), what's uncommitted, files untracked (as
// added), as one unified diff, after a line telling whether its branch was
// pushed ever ("# base pushed": an upstream, or origin's branch of its
// name; else "# base unpushed"), or, pushed, that it's all its work, none
// of its own on origin (Diff's no more: the default branch, always):
// "# base whole": work_pending. So too when what's pushed is on one of prs,
// pull requests' branches: theirs to show. Then, when some of it is
// uncommitted: "# all uncommitted", no commit in it, else "# uncommitted" and
// that alone, as another diff
func Pending(ctx context.Context, dir string, prs ...string) (string, error) {
	kind := "unpushed"
	branch, _ := git(ctx, 0, dir, "symbolic-ref", "-q", "--short", "HEAD")
	branch = strings.TrimSpace(branch)
	if _, err := git(ctx, 0, dir, "rev-parse", "-q", "--verify", "@{upstream}"); err == nil {
		kind = "pushed"
	} else if branch != "" {
		if _, err := git(ctx, 0, dir, "rev-parse", "-q", "--verify", "refs/remotes/origin/"+branch); err == nil {
			kind = "pushed"
		}
	}
	base := "HEAD"
	list, _ := git(ctx, 0, dir, "rev-list", "--reverse", "HEAD", "--not", "--remotes")
	if first, _, _ := strings.Cut(list, "\n"); first != "" {
		parent, err := git(ctx, 0, dir, "rev-parse", "-q", "--verify", first+"^")
		if err != nil {
			parent = emptyTree(ctx, dir)
		}
		base = strings.TrimSpace(parent)
	}
	if kind == "pushed" {
		at, _ := git(ctx, 0, dir, "rev-parse", "-q", "--verify", base)
		if fork := forked(ctx, dir); fork == "" || fork == strings.TrimSpace(at) {
			kind = "whole"
		}
	}
	if len(prs) > 0 {
		args := []string{"for-each-ref", "--count=1", "--format=%(refname)", "--contains", base}
		for _, b := range prs {
			args = append(args, "refs/remotes/origin/"+b)
		}
		if on, err := git(ctx, 0, dir, args...); err == nil && strings.TrimSpace(on) != "" {
			kind = "whole"
		}
	}
	all, err := git(ctx, 0, dir, append(diff, base)...)
	out := "# base " + kind + "\n" + all
	if err != nil {
		return out, err
	}
	added := untracked(ctx, dir)
	out += added
	if base == "HEAD" {
		if all+added != "" {
			out += "# all uncommitted\n"
		}
		return out, nil
	}
	latest, err := git(ctx, 0, dir, append(diff, "HEAD")...)
	if latest += added; latest != "" {
		out += "# uncommitted\n" + latest
	}
	return out, err
}

// deletedKept: how long a deleted branch stays logged: git drops its commits
// after two weeks or more
const deletedKept = 30 * 24 * time.Hour

// DeletedFile: the branches deleted lately, to bring one back
func DeletedFile() string {
	return filepath.Join(source.StateHome(), "github", "local-work", "deleted.tsv")
}

// DeleteBranch: refused when it's no longer at tip, checked out somewhere, or
// if it can't be logged
func DeleteBranch(ctx context.Context, dir, branch, tip string) error {
	at, err := git(ctx, 0, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return errors.New("no such branch")
	}
	if at = strings.TrimSpace(at); at != tip {
		return errors.New("it moved since, to " + at[:12])
	}
	_ = os.MkdirAll(filepath.Dir(DeletedFile()), 0o755)
	log, err := os.OpenFile(DeletedFile(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	if err := syscall.Flock(int(log.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	was, err := io.ReadAll(log)
	if err != nil {
		return err
	}
	var lately strings.Builder
	for l := range strings.Lines(string(was)) {
		when, _, _ := strings.Cut(l, "\t")
		if t, err := time.ParseInLocation(time.DateTime, when, time.Local); err != nil || time.Since(t) < deletedKept {
			lately.WriteString(l)
		}
	}
	// Written over, then cut: killed in between, no entry is lost
	write := func(text string) error {
		if _, err := log.WriteAt([]byte(text), 0); err != nil {
			return err
		}
		return log.Truncate(int64(len(text)))
	}
	// Before it's deleted: killed in between, it's logged all the same
	if err := write(lately.String() + strings.Join([]string{time.Now().Format(time.DateTime), dir, branch, tip}, "\t") + "\n"); err != nil {
		return err
	}
	if _, err = git(ctx, 0, dir, "branch", "--quiet", "-D", "--", branch); err != nil {
		_ = write(lately.String())
	}
	return err
}

// Checkout: Default: its default branch, "" none known (or no repository).
// Changed: files, untracked ones too. Origin: whether it has one
type Checkout struct {
	Branch, Default string
	Changed         int
	Origin          bool
}

func CheckoutOf(ctx context.Context, dir string) (c Checkout) {
	branch, err := git(ctx, 0, dir, "branch", "--show-current")
	if err != nil {
		return c
	}
	c.Branch = strings.TrimSpace(branch)
	_, c.Origin = origin(ctx, dir)
	if head, err := git(ctx, 0, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		c.Default = strings.TrimPrefix(strings.TrimSpace(head), "origin/")
	} else {
		for _, b := range []string{"master", "main"} {
			if _, err := git(ctx, 0, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
				c.Default = b
				break
			}
		}
	}
	status, _ := git(ctx, 0, dir, "--no-optional-locks", "status", "--porcelain")
	c.Changed = strings.Count(status, "\n")
	return c
}

// ToDefault: dir switched to its default branch, then moved up to origin's as
// last fetched, when nothing's in the way; else behind: why it's left behind
func ToDefault(ctx context.Context, dir string) (behind string, err error) {
	c := CheckoutOf(ctx, dir)
	if c.Default == "" {
		return "", nil
	}
	if c.Branch != c.Default {
		if c.Changed > 0 {
			return "", errors.New("uncommitted changes on " + cmp.Or(c.Branch, "a detached HEAD"))
		}
		if _, err := git(ctx, 0, dir, "switch", "--quiet", c.Default); err != nil {
			return "", err
		}
	}
	to := "refs/remotes/origin/" + c.Default
	count, err := git(ctx, 0, dir, "rev-list", "--left-right", "--count", "HEAD..."+to)
	f := strings.Fields(count)
	if err != nil || len(f) != 2 || f[1] == "0" { // origin's not known, or nothing new there
		return "", nil
	}
	switch {
	case f[0] != "0":
		return "commits not pushed", nil
	case c.Changed > 0:
		return "uncommitted changes", nil
	}
	if _, err := git(ctx, 0, dir, "merge", "--quiet", "--ff-only", to); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// untracked: dir's files untracked, as added, one unified diff
func untracked(ctx context.Context, dir string) string {
	var out strings.Builder
	list, _ := git(ctx, 0, dir, "ls-files", "--others", "--exclude-standard", "-z")
	for _, f := range strings.Split(list, "\x00") {
		if f == "" {
			continue
		}
		d, _ := git(ctx, 0, dir, append(diff, "--no-index", "--", "/dev/null", f)...) // differing: exit 1
		out.WriteString(d)
	}
	return out.String()
}

// emptyTree: what a checkout without a commit is compared to
func emptyTree(ctx context.Context, dir string) string {
	id, _ := git(ctx, 0, dir, "hash-object", "-t", "tree", "/dev/null")
	return strings.TrimSpace(id)
}

// Changes: what a checkout has uncommitted: files, as git status lists them
// (a directory untracked: one), and lines, told as gitsigns tells them (my
// nvim's statusline), but against the last commit, staged ones too (its:
// against the index): of a hunk, those replaced changed, the rest added or
// removed; an untracked file's, added. Ahead: its commits not on its upstream
type Changes struct{ Files, Added, Changed, Removed, Ahead int }

// hunkHead: a hunk's header: how many lines it removes, adds (none told: 1)
var hunkHead = regexp.MustCompile(`(?m)^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

// untrackedMost: an untracked file's size past which its lines aren't
// counted; untrackedAll: how many of them are
const (
	untrackedMost = 1 << 20
	untrackedAll  = 200
)

// Uncommitted: staged or not. Ahead: 0 without an upstream
func Uncommitted(ctx context.Context, dir string) (c Changes, err error) {
	status, err := git(ctx, 0, dir, "--no-optional-locks", "status", "--porcelain")
	if err != nil {
		return c, err
	}
	ahead := 0
	if out, err := git(ctx, 0, dir, "rev-list", "--count", "@{upstream}..HEAD"); err == nil {
		ahead, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	files := strings.Count(status, "\n")
	if files > 0 {
		c, err = Lines(ctx, dir, strings.Contains("\n"+status, "\n?? "))
	}
	c.Files, c.Ahead = files, ahead
	return c, err
}

// Lines: Files not counted: a status tells them
func Lines(ctx context.Context, dir string, withUntracked bool) (c Changes, err error) {
	base := "HEAD"
	if _, err := git(ctx, 0, dir, "rev-parse", "-q", "--verify", "HEAD"); err != nil { // no commit yet
		base = emptyTree(ctx, dir)
	}
	out, err := git(ctx, 0, dir, append(diff, "-U0", base)...)
	if err != nil {
		return c, err
	}
	for _, h := range hunkHead.FindAllStringSubmatch(out, -1) {
		count := func(s string) int {
			if s == "" {
				return 1
			}
			n, _ := strconv.Atoi(s)
			return n
		}
		removed, added := count(h[1]), count(h[2])
		both := min(removed, added)
		c.Changed, c.Added, c.Removed = c.Changed+both, c.Added+added-both, c.Removed+removed-both
	}
	if !withUntracked {
		return c, nil
	}
	root, err := git(ctx, 0, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return c, err
	}
	root = strings.TrimSpace(root)
	untracked, err := git(ctx, 0, root, "ls-files", "--others", "--exclude-standard", "-z")
	for i, f := range strings.Split(strings.TrimRight(untracked, "\x00"), "\x00") {
		path := filepath.Join(root, f)
		if info, err := os.Lstat(path); i >= untrackedAll || err != nil || !info.Mode().IsRegular() || info.Size() > untrackedMost {
			continue
		}
		b, _ := os.ReadFile(path)
		if bytes.IndexByte(b, 0) >= 0 { // binary
			continue
		}
		c.Added += bytes.Count(b, []byte("\n"))
		if len(b) > 0 && b[len(b)-1] != '\n' {
			c.Added++
		}
	}
	return c, err
}

// FreshDefault: clone's default branch as on origin now, fetched first (a
// minute at most)
func FreshDefault(ctx context.Context, clone string) (string, error) {
	head, err := git(ctx, 0, clone, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		_, _ = git(ctx, 60*time.Second, clone, "remote", "set-head", "origin", "--auto")
		if head, err = git(ctx, 0, clone, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err != nil {
			return "", err
		}
	}
	head = strings.TrimSpace(head)
	if _, err := git(ctx, 60*time.Second, clone, "fetch", "--quiet", "origin", strings.TrimPrefix(head, "origin/")); err != nil {
		return "", err
	}
	return git(ctx, 0, clone, "rev-parse", "--verify", "--quiet", "refs/remotes/"+head+"^{commit}")
}
