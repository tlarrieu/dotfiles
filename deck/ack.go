package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/files"
	"deck/source"
)

// e on a pull request: its open comments and unresolved threads acknowledged,
// here only (a reply in a thread counts it again). Acknowledged ones stop
// counting, still shown. A mention first, alone.
func (m *model) acknowledge(r *board.Row) tea.Cmd {
	if r.Asks() {
		return m.change(r, prName(r), "mention acknowledged", "mention not acknowledged", []string{"review-queue"},
			func(r *board.Row) { r.Answered = true }, "github_acknowledge_mention", r.Mention)
	}
	pr := fmt.Sprintf("%s#%d", r.Repo, r.Number)
	tracker := "merge-queue --pr " + pr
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

// ackedFile: the acknowledged comments' file, a line each:
// <owner/repo>#<number>, a tab, its id
func ackedFile() string {
	return filepath.Join(source.StateHome(), "github", "acknowledged")
}

// pruneAcked: forgets the acknowledged comments of pull requests no longer
// listed, behind the board's reload (its lock waited on, not by the loop).
// Not while GitHub's lists may lack some (unreachable, a tracker failing, no
// repositories watched): those would be forgotten too
func (m *model) pruneAcked() tea.Cmd {
	if m.ackedFile == "" || m.status.Stale != "" || m.status.Failed != "" || m.status.Unwatched != "" {
		return nil
	}
	listed := map[string]bool{} // read here: the rows are the loop's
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

// pruneAcked: under its lock, as an e's lines appended meanwhile would be lost
func pruneAcked(file string, listed map[string]bool) {
	_ = files.Locked(file+".lock", func() error {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil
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
			return nil
		}
		out := ""
		if len(keep) > 0 {
			out = strings.Join(keep, "\n") + "\n"
		}
		return files.Write(file, []byte(out), 0o600)
	})
}

// acknowledgeTalk: e on a ticket talked about since it was done (or in
// validation, someone else's word last): its latest comment acknowledged, its
// row leaves the board's views (in validation, the projects' view alone) till
// another comes. A mention of me on it too, its row staying. Other tickets:
// nothing to acknowledge.
func (m *model) acknowledgeTalk(r *board.Row) tea.Cmd {
	id := r.Ticket.ID
	var said []string
	if r.Ticket.Talk != "" {
		said = append(said, r.Ticket.Talk)
	}
	if r.Asks() && r.Mention != r.Ticket.Talk {
		said = append(said, r.Mention)
	}
	if len(said) == 0 {
		m.warn("%s: nothing to acknowledge", id)
		return nil
	}
	return m.workOn(r, func() tea.Msg {
		for _, latest := range said {
			if _, err := m.sh("linear_acknowledge", id, latest); err != nil {
				return doneMsg{note: id + ": not acknowledged: " + err.Error(), failed: true}
			}
		}
		return doneMsg{note: id + ": acknowledged", rerun: []string{"linear-issues"},
			edit: func(r *board.Row) {
				if r.Ticket != nil {
					t := *r.Ticket
					t.Talk = ""
					r.Ticket, r.Answered = &t, true
				}
			}}
	})
}
