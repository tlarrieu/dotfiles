// Package work: deck's helpers about clones and the work in them (their
// names in each comment, as native.go calls them), running git
package work

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PRRefs: where a pull request's head is kept, fetched (see Prefetch):
// deck's T making a worktree at it, agent-pr's having its commit already
const PRRefs = "refs/deck/pull"

// oldPRRefs: where merge refs were kept, for neovim's :Review (gone): all
// of them pruned (see PrunePRRefs)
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

// clones: the clones there may be: ~/dev/*/, ~/git/*/ (as the shell's
// glob: sorted, directories alone)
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

// origin: a clone's origin, its .git and trailing / left out
func origin(ctx context.Context, dir string) (string, bool) {
	out, err := git(ctx, 0, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", false
	}
	o := strings.TrimSuffix(strings.TrimRight(out, "\n"), ".git")
	return strings.TrimSuffix(o, "/"), true
}

// Clone: the clone of owner/repo, the one whose origin it is (any remote
// URL form): github_clone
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

// Prefetch: pull request repo#number's head fetched into dir (where it's
// checked out; "": its clone), as PRRefs/<number>: a worktree at it then
// made without a fetch: github_prefetch_pr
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

// PrunePRRefs: the pull requests' refs (PRRefs) of every clone deleted,
// but for those kept (<owner/repo>#<number>, the ones I'm asked to
// review), their objects left to git's gc; the old merge refs
// (oldPRRefs), all of them. The refs deleted: github_prune_pr_refs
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
		i := strings.Index(o, "github.com")
		if i < 0 || len(o) <= i+len("github.com") || !strings.ContainsRune(":/", rune(o[i+len("github.com")])) ||
			!strings.Contains(o[i+len("github.com")+1:], "/") {
			continue
		}
		repo := o[i+len("github.com")+1:]
		var deletes []string
		for _, ref := range strings.Split(strings.TrimRight(refs, "\n"), "\n") {
			number, _, _ := strings.Cut(strings.TrimPrefix(ref, PRRefs+"/"), "/")
			if !strings.HasPrefix(ref, oldPRRefs+"/") && kept[strings.ToLower(repo)+"#"+number] {
				continue
			}
			deletes = append(deletes, "delete "+ref)
			deleted = append(deleted, ref)
		}
		if len(deletes) > 0 {
			cmd := exec.CommandContext(ctx, "git", "-C", dir, "update-ref", "--stdin")
			cmd.Stdin = strings.NewReader(strings.Join(deletes, "\n") + "\n") // (each line ended: git drops an unended one)
			_ = cmd.Run()
		}
	}
	return deleted
}

// diff: git diff's arguments, deck's way (no color, no external tool)
var diff = []string{"--no-optional-locks", "diff", "--no-color", "--no-ext-diff"}

// Diff: the work in dir: its branch against its base (where it forked off
// origin's default branch) and what's uncommitted, as one unified diff
// (untracked files aside); no default branch known: what's uncommitted
// alone: work_diff
func Diff(ctx context.Context, dir string) (string, error) {
	base := forked(ctx, dir)
	if base == "" {
		base = "HEAD"
	}
	return git(ctx, 0, dir, append(diff, base)...)
}

// forked: the commit dir's branch forked off origin's default branch at
// ("": that one not known)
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
// "# base whole": work_pending
func Pending(ctx context.Context, dir string) (string, error) {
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
			parent, _ = git(ctx, 0, dir, "hash-object", "-t", "tree", "/dev/null")
		}
		base = strings.TrimSpace(parent)
	}
	if kind == "pushed" {
		at, _ := git(ctx, 0, dir, "rev-parse", "-q", "--verify", base)
		if fork := forked(ctx, dir); fork == "" || fork == strings.TrimSpace(at) {
			kind = "whole"
		}
	}
	var out strings.Builder
	out.WriteString("# base " + kind + "\n")
	d, err := git(ctx, 0, dir, append(diff, base)...)
	out.WriteString(d)
	if err != nil {
		return out.String(), err
	}
	untracked, _ := git(ctx, 0, dir, "ls-files", "--others", "--exclude-standard", "-z")
	for _, f := range strings.Split(untracked, "\x00") {
		if f == "" {
			continue
		}
		d, _ := git(ctx, 0, dir, append(diff, "--no-index", "--", "/dev/null", f)...) // (differing: exit 1)
		out.WriteString(d)
	}
	return out.String(), nil
}

// Changes: what a checkout has uncommitted: files, as git status lists them
// (a directory untracked: one), and lines, told as gitsigns tells them (my
// nvim's statusline), but against the last commit, staged ones too (its:
// against the index): of a hunk, those replaced changed, the rest added or
// removed; an untracked file's, added
type Changes struct{ Files, Added, Changed, Removed int }

// hunkHead: a hunk's header: how many lines it removes, adds (none told: 1)
var hunkHead = regexp.MustCompile(`(?m)^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

// untrackedMost: an untracked file's size past which its lines aren't
// counted; untrackedAll: how many of them are
const (
	untrackedMost = 1 << 20
	untrackedAll  = 200
)

// Uncommitted: dir's checkout's changes against its last commit, staged or
// not: work_uncommitted
func Uncommitted(ctx context.Context, dir string) (c Changes, err error) {
	status, err := git(ctx, 0, dir, "--no-optional-locks", "status", "--porcelain")
	files := strings.Count(status, "\n")
	if err != nil || files == 0 {
		return c, err
	}
	c, err = Lines(ctx, dir, strings.Contains("\n"+status, "\n?? "))
	c.Files = files
	return c, err
}

// Lines: the lines dir's checkout has uncommitted (its files not counted:
// a status tells them), its untracked files' too
func Lines(ctx context.Context, dir string, withUntracked bool) (c Changes, err error) {
	base := "HEAD"
	if _, err := git(ctx, 0, dir, "rev-parse", "-q", "--verify", "HEAD"); err != nil { // (no commit yet)
		base, _ = git(ctx, 0, dir, "hash-object", "-t", "tree", "/dev/null")
		base = strings.TrimSpace(base)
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
		if bytes.IndexByte(b, 0) >= 0 { // (binary)
			continue
		}
		c.Added += bytes.Count(b, []byte("\n"))
		if len(b) > 0 && b[len(b)-1] != '\n' {
			c.Added++
		}
	}
	return c, err
}

// FreshDefault: the commit new work starts from: clone's default branch,
// as on origin now (fetched first, that branch alone; a minute at most):
// git_fresh_default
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
