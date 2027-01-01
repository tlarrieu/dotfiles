package main

import (
	"deck/pullrequest"
	"deck/ui"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"deck/board"

	tea "github.com/charmbracelet/bubbletea"
)

// space on a pull request: its open comments and unresolved threads acknowledged,
// here only (a reply in a thread counts it again); none open: those
// acknowledged, open again. Acknowledged ones stop counting, still shown. A
// mention first, alone. Shown at once, taken back should it fail.
func (m *model) acknowledge(r *board.Row) tea.Cmd {
	if r.Asks() {
		return m.change(r, prName(r), "mention acknowledged", "mention not acknowledged", []string{"review-queue"},
			func(r *board.Row) { r.Answered = true }, "github_acknowledge_mention", r.Mention)
	}
	d := m.details[detailKey(r)]
	if d != nil && !d.has() {
		d = nil
	}
	repo, number := r.Repo, itoa(r.Number)
	var edit func(*board.Row)
	undo := func() {}
	helper, args := "github_acknowledge", []string{repo, number} // either way, as GitHub has it
	switch {
	case r.Threads+r.Comments > 0 || d != nil && d.open(false) != [2]int{}:
		args = append(args, fmt.Sprint(m.now.Unix())) // none open there: nothing undone
		edit, undo = m.acked(r, d, true)
	case d != nil && d.open(true) != [2]int{}:
		helper = "github_unacknowledge"
		edit, undo = m.acked(r, d, false)
	}
	touched, shown := "", edit != nil
	if shown && d != nil {
		touched = m.touch(detailKey(r))
	}
	pr := fmt.Sprintf("%s#%d", repo, r.Number)
	tracker := "merge-queue --pr " + pr
	if r.Group == board.Review {
		tracker = "review-queue"
	}
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh(helper, args...)
		if err != nil {
			what := "not acknowledged"
			if helper == "github_unacknowledge" {
				what = "still acknowledged"
			}
			return doneMsg{note: pr + ": " + what + ": " + err.Error(), failed: true, undo: undo, touched: touched}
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
				said = append(said, ui.Plural(n, "comment"))
			}
			if n := count(2); n > 0 {
				said = append(said, ui.Plural(n, "thread"))
			}
			return doneMsg{note: pr + ": " + strings.Join(said, ", ") + " acknowledged", rerun: []string{tracker}, edit: edit, shown: shown, touched: touched}
		case len(f) > 0 && f[0] == "unacknowledged":
			return doneMsg{note: pr + ": " + ui.Plural(count(1), "acknowledgement") + " undone", rerun: []string{tracker}, edit: edit, shown: shown, touched: touched}
		}
		msg := doneMsg{note: pr + ": nothing to acknowledge", nothing: true, touched: touched}
		if edit != nil { // its row was behind
			msg.edit, msg.shown, msg.rerun = edit, true, []string{tracker}
		}
		return msg
	})
}

// acked: r's icons and its details (nil: not there) as acknowledged, or as open
// again, at once: what its trackers and GitHub tell comes later. undo: as they
// were
func (m *model) acked(r *board.Row, d *detail, on bool) (edit func(*board.Row), undo func()) {
	var open [2]int
	was := func() {}
	if d != nil {
		was = d.keep()
		d.acknowledge(on)
		open = d.open(false)
	}
	edit = func(r *board.Row) { r.Threads, r.Comments = open[0], open[1] }
	return edit, undoing(was, m.editNow(syncKey(r), edit))
}

// keep: before a change shown at once: its own lists to change; undo: as they
// were
func (d *detail) keep() (undo func()) {
	threads, reviews, comments, reviewers := d.Threads, d.Reviews, d.Comments, d.Reviewers
	d.Threads, d.Reviews, d.Comments, d.Reviewers = slices.Clone(threads), slices.Clone(reviews), slices.Clone(comments), slices.Clone(reviewers)
	return d.undoing(func() { d.Threads, d.Reviews, d.Comments, d.Reviewers = threads, reviews, comments, reviewers })
}

// open: its threads and its comments as its row counts them; acked: those
// acknowledged instead
func (d *detail) open(acked bool) (n [2]int) {
	n[0] = count(d.Threads, func(t pullrequest.Thread) bool { return !t.Resolved && !t.Draft && t.Acked == acked })
	n[1] = count(d.Comments, func(c pullrequest.Comment) bool { return !c.Mine && c.Acked == acked && says(c.Body) }) +
		count(d.Reviews, func(r pullrequest.Review) bool {
			return !r.Mine && r.State != "DISMISSED" && r.Acked == acked && says(r.Body)
		})
	return n
}

func (d *detail) acknowledge(on bool) {
	for i := range d.Threads {
		if t := &d.Threads[i]; !t.Resolved && !t.Draft {
			t.Acked = on
		}
	}
	for i := range d.Reviews {
		r := &d.Reviews[i]
		r.Acked = on && !r.Mine && says(r.Body)
	}
	for i := range d.Comments {
		d.Comments[i].Acked = on && !d.Comments[i].Mine
	}
}

// acknowledgeTalk: space on a ticket: the threads waiting on me, what was said
// since it was done, a mention of me; none: those acknowledged, open again. Here
// only, shown at once, taken back should it fail.
func (m *model) acknowledgeTalk(r *board.Row) tea.Cmd {
	id, d := r.Ticket.ID, m.tickets[r.Ticket.ID]
	said := talkOf(r)
	var latest ticketComment
	for _, c := range m.newsOf(r).ticket.waiting {
		if !c.Mine && !c.CreatedAt.Before(latest.CreatedAt) {
			latest = c
		}
	}
	if latest.ID != "" && !slices.Contains(said, latest.ID) {
		said = append([]string{latest.ID}, said...)
	}
	if len(said) == 0 {
		return m.unacknowledgeTalk(r, d)
	}
	was, touched := func() {}, ""
	if d != nil && latest.ID != "" {
		touched = m.touch(linearKey(r))
		was = d.acknowledge(func(c ticketComment) bool { return c.Acked || !c.CreatedAt.After(latest.CreatedAt) })
	}
	edit := func(r *board.Row) { r.Ticket.Talk, r.Answered = "", true }
	undo := undoing(was, m.editNow(syncKey(r), edit))
	return m.workOn(r, func() tea.Msg {
		for _, comment := range said {
			if _, err := m.sh("linear_acknowledge", id, comment); err != nil {
				return doneMsg{note: id + ": not acknowledged: " + err.Error(), failed: true, undo: undo, touched: touched}
			}
		}
		return doneMsg{note: id + ": acknowledged", rerun: []string{"linear-issues"}, edit: edit, shown: true, touched: touched}
	})
}

// unacknowledgeTalk: not the mention, answered once and for all
func (m *model) unacknowledgeTalk(r *board.Row, d *ticketDetail) tea.Cmd {
	id := r.Ticket.ID
	args := []string{id}
	if d != nil {
		for _, c := range d.Comments {
			if c.Acked && !c.Mine && c.ID != r.Mention {
				args = append(args, c.ID)
			}
		}
	}
	if len(args) == 1 {
		m.warn("%s: nothing to acknowledge", id)
		return nil
	}
	touched := m.touch(linearKey(r))
	was := d.acknowledge(func(ticketComment) bool { return false })
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh("linear_unacknowledge", args...); err != nil {
			return doneMsg{note: id + ": still acknowledged: " + err.Error(), failed: true, undo: was, touched: touched}
		}
		return doneMsg{note: id + ": acknowledgement undone", rerun: []string{"linear-issues"}, edit: func(*board.Row) {}, touched: touched}
	})
}

// acknowledge: undo: as they were
func (d *ticketDetail) acknowledge(acked func(ticketComment) bool) (undo func()) {
	was := d.Comments
	d.Comments = slices.Clone(was)
	for i, c := range was {
		d.Comments[i].Acked = acked(c)
	}
	return d.undoing(func() { d.Comments = was })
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
