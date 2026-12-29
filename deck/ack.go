package main

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// space on a pull request: its open comments and unresolved threads acknowledged,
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

// acknowledgeTalk: space on a ticket talked about since it was done (or in
// validation, someone else's word last): its latest comment acknowledged; a
// mention of me on it too. Other tickets: nothing to acknowledge.
func (m *model) acknowledgeTalk(r *board.Row) tea.Cmd {
	id := r.Ticket.ID
	said := talkOf(r)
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

// talkOf: a ticket's comments to acknowledge, their ids
func talkOf(r *board.Row) (said []string) {
	if r.Ticket.Talk != "" {
		said = append(said, r.Ticket.Talk)
	}
	if r.Asks() && r.Mention != r.Ticket.Talk {
		said = append(said, r.Mention)
	}
	return said
}
