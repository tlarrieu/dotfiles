package main

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// reviewing: deck's model, the programs it'd give the terminal to kept
// (not run), their end told by done
func reviewing(t *testing.T) (*model, *stubs, *[]*exec.Cmd, *tea.ExecCallback) {
	t.Helper()
	m, s := demoModel(t)
	var ran []*exec.Cmd
	var done tea.ExecCallback
	m.reviewable = func(string, bool) string { return "" }
	m.exec = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		ran, done = append(ran, c), fn
		return nil
	}
	return m, s, &ran, &done
}

// dd: neovim where the row's checked out, on its uncommitted work; db: on
// its branch against its base; d then another key: nothing
func TestReview(t *testing.T) {
	m, _, ran, _ := reviewing(t)
	dir := t.TempDir()
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir = dir
	press(m, "d", "d")
	press(m, "d", "b")
	press(m, "d", "j")
	if len(*ran) != 2 || m.chord != "" {
		t.Fatalf("dd, db, d j: ran %d, chord %q", len(*ran), m.chord)
	}
	for i, want := range []string{"+Review", "+Review base"} {
		c := (*ran)[i]
		if c.Stdin != os.Stdin || c.Stdout != os.Stdout || c.Stderr != os.Stderr {
			t.Errorf("review %d: not given the terminal itself", i)
		}
		if !strings.HasSuffix(c.Path, "nvim") || c.Dir != dir || !slices.Equal(c.Args[1:], []string{"--cmd", "let g:review_only = 1", want}) {
			t.Errorf("review %d: %s %q in %s", i, c.Path, c.Args, c.Dir)
		}
	}
}

// Nowhere checked out (or no longer), nothing run: why, told
func TestReviewNowhere(t *testing.T) {
	m, _, ran, _ := reviewing(t)
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir = t.TempDir() + "/gone"
	press(m, "d", "d")
	if len(*ran) != 0 || m.note != "Checked out nowhere here" {
		t.Errorf("gone: ran %d, said %q", len(*ran), m.note)
	}
	pick(t, m, "API-3D9")
	press(m, "d", "b")
	if len(*ran) != 0 || m.note != "Nothing checked out to review there" {
		t.Errorf("an issue: ran %d, said %q", len(*ran), m.note)
	}
}

// A pull request checked out nowhere: db in its repository's clone, as
// GitHub has it, a diff alone (CodeDiff pr); dd: nothing to review, told;
// no clone: told
func TestReviewOnGitHub(t *testing.T) {
	m, s, ran, done := reviewing(t)
	clone := t.TempDir()
	s.replies["github_clone"] = clone
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "d", "d")
	if len(*ran) != 0 || m.note != "Not checked out: db reviews it as on GitHub" {
		t.Errorf("dd: ran %d, said %q", len(*ran), m.note)
	}
	press(m, "d", "b")
	if len(*ran) != 1 || (*ran)[0].Dir != clone || !slices.Equal((*ran)[0].Args[1:], []string{"--cmd", "let g:review_only = 1", "+CodeDiff pr 4127"}) ||
		s.last(s.called) != "github_clone acme/api" {
		t.Fatalf("db: ran %d, called %q", len(*ran), s.called)
	}
	drain(m, func() tea.Msg { return (*done)(nil) })
	if s.last(s.reran) != "local-work" {
		t.Errorf("quit: reran %q", s.reran)
	}
	s.replies["github_clone"] = "!none"
	press(m, "d", "b")
	if len(*ran) != 1 || m.note != "No clone of acme/api here (in ~/dev or ~/git)" {
		t.Errorf("no clone: ran %d, said %q", len(*ran), m.note)
	}
}

// r: a pull request I'm asked to review, its review (:Review <repo>#<n>, comments
// on its code), in its repository's clone; its details fetched again once
// neovim quits, the review queue too. Mine (or not a pull request): told,
// nothing run
func TestPRReview(t *testing.T) {
	m, s, ran, done := reviewing(t)
	clone := t.TempDir()
	s.replies["github_clone"] = clone
	s.replies["github_pr_details"] = prDetails
	pickKey(t, m, "pr:acme/api#4127") // (mine)
	press(m, "r")
	if len(*ran) != 0 || m.note != "r reviews the pull requests I'm asked to: db for this one" {
		t.Fatalf("mine: ran %d, said %q", len(*ran), m.note)
	}
	delete(m.details, "pr:acme/api#4120") // (the demo's: never fetched)
	pickKey(t, m, "pr:acme/api#4120")
	showTab(m, tabChecks) // fetched
	press(m, "r")
	if len(*ran) != 1 || (*ran)[0].Dir != clone || !slices.Equal((*ran)[0].Args[1:], []string{"--cmd", "let g:review_only = 1", "+Review acme/api#4120"}) {
		t.Fatalf("r: ran %d, called %q", len(*ran), s.called)
	}
	before := strings.Count(strings.Join(s.called, "|"), "github_pr_details acme/api 4120")
	drain(m, func() tea.Msg { return (*done)(nil) })
	if got := strings.Count(strings.Join(s.called, "|"), "github_pr_details acme/api 4120"); got != before+1 ||
		s.last(s.reran) != "local-work review-queue" {
		t.Errorf("quit: details fetched %d times (before: %d), reran %q", got, before, s.reran)
	}
}

// Nothing to review there: told, neovim not started (see review)
func TestReviewNothing(t *testing.T) {
	m, _, ran, _ := reviewing(t)
	var asked []string
	m.reviewable = func(dir string, base bool) string {
		asked = append(asked, fmt.Sprint(dir != "", base))
		return "Nothing uncommitted"
	}
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir = t.TempDir()
	press(m, "d", "d")
	if len(*ran) != 0 || m.note != "Nothing uncommitted" || !slices.Equal(asked, []string{"true false"}) {
		t.Errorf("ran %d, said %q, asked %q", len(*ran), m.note, asked)
	}
}

// gitReviewable: nothing uncommitted, on the default branch, told; else
// nothing (neovim tells)
func TestGitReviewable(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "master")
	git("commit", "-q", "--allow-empty", "-m", "first")
	git("update-ref", "refs/remotes/origin/master", "HEAD")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
	check := func(what string, base bool, want string) {
		t.Helper()
		if got := gitReviewable(dir, base); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	check("clean", false, "Nothing uncommitted")
	check("on master", true, "On the default branch: no base to review against")
	git("checkout", "-q", "-b", "work")
	check("on a branch", true, "")
	if err := os.WriteFile(dir+"/new", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	check("a new file", false, "")
	if got := gitReviewable(t.TempDir(), false); got != "" {
		t.Errorf("not a repository: %q", got)
	}
}

// Neovim quit: its status told (nothing to review: why), the local work
// reloaded
func TestReviewed(t *testing.T) {
	m, s, _, done := reviewing(t)
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir = t.TempDir()
	press(m, "d", "b")
	status := func(code string) error { return exec.Command("sh", "-c", "exit "+code).Run() }
	for _, c := range []struct {
		err    error
		note   string
		failed bool
	}{
		{nil, "", false},
		{status("2"), "Nothing uncommitted", false},
		{status("3"), "On the default branch: no base to review against", false},
		{status("1"), "nvim: exit status 1", true},
	} {
		m.note, s.reran = "", nil
		drain(m, func() tea.Msg { return (*done)(c.err) })
		if m.note != c.note || m.noteFailed != c.failed || s.last(s.reran) != "local-work" {
			t.Errorf("%v: said %q (failed %v), reran %q", c.err, m.note, m.noteFailed, s.reran)
		}
	}
}

// Neovim quit, the mouse on again: Bubble Tea turns it off as it gives
// neovim the terminal, never on again after (wheel and clicks lost)
func TestReviewedMouseBack(t *testing.T) {
	m, _ := demoModel(t)
	mouseOn := fmt.Sprintf("%T", tea.EnableMouseCellMotion())
	for _, msg := range []reviewedMsg{{}, {row: "acme/api#4120"}} {
		var found bool
		var walk func(tea.Cmd)
		walk = func(cmd tea.Cmd) {
			if cmd == nil {
				return
			}
			switch got := cmd().(type) {
			case tea.BatchMsg:
				for _, c := range got {
					walk(c)
				}
			default:
				found = found || fmt.Sprintf("%T", got) == mouseOn
			}
		}
		walk(m.reviewed(msg))
		if !found {
			t.Errorf("%+v: the mouse left off", msg)
		}
	}
}
