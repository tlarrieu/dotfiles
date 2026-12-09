package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// gc on a pull request: its open comments (those its row counts: a bot's
// risk rating, say) acknowledged, here only (see github_acknowledge): no
// longer counted, its row dimmed again, still shown (in the Discussion tab,
// marked). None open, some acknowledged: those open again. Its row's
// tracker asked again, then its details (as requestReviews's)
func (m *model) acknowledge(r *board.Row) tea.Cmd {
	pr := fmt.Sprintf("%s#%d", r.Repo, r.Number)
	tracker := "merge-queue --pr " + pr // (mine: see board.Inputs.Mine)
	if r.Group == board.Review {
		tracker = "review-queue"
	}
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("github_acknowledge", r.Repo, itoa(r.Number))
		if err != nil {
			return doneMsg{note: pr + ": not acknowledged: " + err.Error(), failed: true}
		}
		what, count, _ := strings.Cut(strings.TrimSpace(out), " ")
		n, _ := strconv.Atoi(count)
		switch what {
		case "acknowledged":
			return doneMsg{note: pr + ": " + plural(n, "comment") + " acknowledged", rerun: []string{tracker}}
		case "unacknowledged":
			return doneMsg{note: pr + ": " + plural(n, "comment") + " open again", rerun: []string{tracker}}
		}
		return doneMsg{note: pr + ": no comment to acknowledge"}
	})
}

// ackedFile: where github_acknowledge keeps the comments acknowledged (its
// github_acked_file), a line each: <owner/repo>#<number>, a tab, its id
func ackedFile() string {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, _ := os.UserHomeDir()
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "github", "acknowledged")
}

// pruneAcked: the comments acknowledged of pull requests no longer listed
// (merged, closed, no longer mine to review) forgotten, as the board's
// reloaded. Not while GitHub's lists may lack some (unreachable, a tracker
// failing, no repositories watched): those would be forgotten too; nor
// while a row's worked on (a gc's lines, written meanwhile, lost)
func (m *model) pruneAcked() {
	if m.ackedFile == "" || len(m.syncing) > 0 || m.status.Stale || m.status.Failed != "" || m.status.Unwatched != "" {
		return
	}
	data, err := os.ReadFile(m.ackedFile)
	if err != nil {
		return
	}
	listed := map[string]bool{}
	for _, r := range m.rows {
		if r.Repo != "" && r.Number > 0 {
			listed[fmt.Sprintf("%s#%d", r.Repo, r.Number)] = true
		}
	}
	var keep []string
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	for _, l := range lines {
		if pr, _, ok := strings.Cut(l, "\t"); ok && listed[pr] {
			keep = append(keep, l)
		}
	}
	if len(keep) == len(lines) {
		return
	}
	out := ""
	if len(keep) > 0 {
		out = strings.Join(keep, "\n") + "\n"
	}
	if os.WriteFile(m.ackedFile+".tmp", []byte(out), 0o644) == nil {
		_ = os.Rename(m.ackedFile+".tmp", m.ackedFile)
	}
}
