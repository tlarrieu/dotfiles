package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Reviews, in deck's own window: dd the uncommitted work where the row is
// checked out, db its branch against its base; a pull request checked out
// nowhere, db in its repository's clone, as GitHub has it (CodeDiff pr:
// nothing checked out, its target branch GitHub's). Neovim takes the
// terminal over, CodeDiff open (:Review, see config/nvim/lua/plug/git.lua),
// deck back as it was once it quits (closing the diff quits it). Nothing to
// review, neovim quits at once, its status telling why (see reviewWhy)

// reviewArgs: neovim's, for a review (review: its command)
func reviewArgs(review string) []string {
	return []string{"--cmd", "let g:review_only = 1", "+" + review}
}

// reviewDir: where r is checked out, to review; else why not
func reviewDir(r *board.Row) (dir, why string) {
	switch {
	case r == nil:
		return "", ""
	case r.Dir != "" && dirExists(r.Dir):
		return r.Dir, ""
	case r.Issue != nil, r.Ticket != nil:
		return "", "Nothing checked out to review there"
	default:
		return "", "Checked out nowhere here"
	}
}

// deck's window's titles: its own, while neovim reviews (then neovim's
// own): awesome makes it large meanwhile (see config/awesome/signals.lua)
const (
	deckTitle   = "deck"
	reviewTitle = "deck · review"
)

// titled: deck's window titled deck's (see deckTitle)
var titled = tea.SetWindowTitle(deckTitle)

// reviewWhy: why neovim quit at once, by its status ("": it didn't say)
var reviewWhy = map[int]string{
	2: "Nothing uncommitted",
	3: "On the default branch: no base to review against",
	4: "Could not tell its base branch",
}

// reviewedMsg: neovim quit, a review over (err: its status, if not 0)
type reviewedMsg struct{ err error }

// review: neovim reviewing r's work (see above), once told there's some
// (see reviewable: neovim started for nothing, quitting at once, the
// terminal's answers to its queries come after it, written on the screen),
// its local work reloaded once it quits (some committed, maybe)
func (m *model) review(r *board.Row, base bool) tea.Cmd {
	dir, why := reviewDir(r)
	if dir != "" {
		reviewable, review := m.reviewable, "Review"
		if base {
			review += " base"
		}
		return func() tea.Msg { return reviewPlan{dir, review, reviewable(dir, base)} }
	}
	if r == nil || !prRow(r) || r.Dir != "" { // (checked out, gone since: not GitHub's to tell)
		if why != "" {
			m.say("%s", why)
		}
		return nil
	}
	if !base {
		m.say("Not checked out: db reviews it as on GitHub")
		return nil
	}
	sh, repo, number := m.sh, r.Repo, itoa(r.Number)
	return func() tea.Msg {
		clone, err := sh("github_clone", repo)
		if err != nil || clone == "" {
			return reviewPlan{why: "No clone of " + repo + " here (in ~/dev or ~/git)"}
		}
		return reviewPlan{dir: clone, review: "CodeDiff pr " + number}
	}
}

// reviewPlan: neovim's review (its command), in dir; else why none
type reviewPlan struct {
	dir, review string
	why         string
}

// reviewNow: neovim given the terminal, something to review
func (m *model) reviewNow(p reviewPlan) tea.Cmd {
	if p.why != "" {
		m.say("%s", p.why)
		return nil
	}
	c := exec.Command("nvim", reviewArgs(p.review)...)
	// The terminal itself, not Bubble Tea's output (deck's, wrapped: see
	// cursorOutput), which exec would pipe through: neovim, its output not a
	// terminal, would draw at 80x24 and leave the keys echoed, unread
	c.Dir, c.Stdin, c.Stdout, c.Stderr = p.dir, os.Stdin, os.Stdout, os.Stderr
	return tea.Sequence(tea.SetWindowTitle(reviewTitle), m.exec(c, func(err error) tea.Msg { return reviewedMsg{err} }))
}

// gitReviewable: why there's nothing to review in dir ("": there may be):
// nothing uncommitted; for its base, on the default branch (neither known:
// neovim tells, see reviewWhy)
func gitReviewable(dir string, base bool) string {
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", dir, "--no-optional-locks"}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	if !base {
		if out, err := git("status", "--porcelain"); err == nil && out == "" {
			return reviewWhy[2]
		}
		return ""
	}
	current, _ := git("branch", "--show-current")
	if def, _ := git("rev-parse", "--abbrev-ref", "origin/HEAD"); current != "" && def == "origin/"+current {
		return reviewWhy[3]
	}
	return ""
}

// reviewed: what neovim's status told, the local work reloaded
func (m *model) reviewed(msg reviewedMsg) tea.Cmd {
	var exit *exec.ExitError
	switch {
	case msg.err == nil:
	case errors.As(msg.err, &exit) && reviewWhy[exit.ExitCode()] != "":
		m.say("%s", reviewWhy[exit.ExitCode()])
	default:
		m.warn("nvim: %v", msg.err)
	}
	return tea.Batch(titled, m.refresh("local-work"))
}
