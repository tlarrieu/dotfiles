package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// e on a pull request: its open comments (those its row counts: a bot's
// risk rating, say) and unresolved threads (a question to someone else, by
// its latest comment: a reply counts it again) acknowledged, here only (see
// github_acknowledge): no longer counted, its row dimmed again, still shown
// (in the Discussion tab, marked). None open, some acknowledged: those open
// again. Its row's tracker asked again, then its details (as
// requestReviews's)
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
		f := strings.Fields(out)
		count := func(i int) int {
			if i >= len(f) {
				return 0
			}
			n, _ := strconv.Atoi(f[i])
			return n
		}
		switch {
		case len(f) > 0 && f[0] == "acknowledged":
			var said []string
			if n := count(1); n > 0 {
				said = append(said, plural(n, "comment"))
			}
			if n := count(2); n > 0 {
				said = append(said, plural(n, "thread"))
			}
			return doneMsg{note: pr + ": " + strings.Join(said, ", ") + " acknowledged", rerun: []string{tracker}}
		case len(f) > 0 && f[0] == "unacknowledged":
			return doneMsg{note: pr + ": " + plural(count(1), "acknowledgement") + " undone", rerun: []string{tracker}}
		}
		return doneMsg{note: pr + ": nothing to acknowledge", nothing: true}
	})
}

// ackedFile: where github_acknowledge keeps the comments acknowledged (see
// github.AckedFile), a line each: <owner/repo>#<number>, a tab, its id
func ackedFile() string {
	return filepath.Join(source.StateHome(), "github", "acknowledged")
}

// pruneAcked: the comments acknowledged of pull requests no longer listed
// (merged, closed, no longer mine to review) forgotten, as the board's
// reloaded, behind it (its lock waited on, e's: not by the loop). Not
// while GitHub's lists may lack some (unreachable, a tracker failing, no
// repositories watched): those would be forgotten too
func (m *model) pruneAcked() tea.Cmd {
	if m.ackedFile == "" || m.status.Stale != "" || m.status.Failed != "" || m.status.Unwatched != "" {
		return nil
	}
	listed := map[string]bool{} // (read here: the rows are the loop's)
	for _, r := range m.rows {
		if r.Repo != "" && r.Number > 0 {
			listed[fmt.Sprintf("%s#%d", r.Repo, r.Number)] = true
		}
	}
	file := m.ackedFile
	return func() tea.Msg {
		pruneAcked(file, listed)
		return nil
	}
}

// pruneAcked: file's lines of pull requests not listed, gone, under its
// lock (github_acknowledge's too: an e's lines, appended meanwhile, lost
// otherwise)
func pruneAcked(file string, listed map[string]bool) {
	lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) != nil {
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var keep []string
	n := 0 // its lines (an empty one: none, not rewritten each reload)
	for _, l := range strings.Split(string(data), "\n") {
		if l == "" {
			continue
		}
		n++
		if pr, _, ok := strings.Cut(l, "\t"); ok && listed[pr] {
			keep = append(keep, l)
		}
	}
	if len(keep) == n {
		return
	}
	out := ""
	if len(keep) > 0 {
		out = strings.Join(keep, "\n") + "\n"
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*")
	if err != nil {
		return
	}
	_, err = tmp.WriteString(out)
	if tmp.Close() != nil || err != nil || os.Rename(tmp.Name(), file) != nil {
		_ = os.Remove(tmp.Name())
	}
}

// acknowledgeTalk: e on a ticket done but talked about since, or in
// validation someone else's word last (see board.Ticket.Talk): its latest
// comment acknowledged (see linear_acknowledge), its row gone (closed
// again, behind za; in validation, shipped: in the projects' view alone),
// till another comes; any other ticket: nothing to acknowledge
func (m *model) acknowledgeTalk(r *board.Row) tea.Cmd {
	id, latest := r.Ticket.ID, r.Ticket.Talk
	if latest == "" {
		m.warn("%s: nothing to acknowledge", id)
		return nil
	}
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh("linear_acknowledge", id, latest); err != nil {
			return doneMsg{note: id + ": not acknowledged: " + err.Error(), failed: true}
		}
		return doneMsg{note: id + ": acknowledged", rerun: []string{"linear-issues"},
			edit: func(r *board.Row) {
				if r.Ticket != nil {
					t := *r.Ticket
					t.Talk = ""
					r.Ticket = &t
				}
			}}
	})
}
