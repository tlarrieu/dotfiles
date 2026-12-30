package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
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
			return doneMsg{note: pr + ": " + what + ": " + err.Error(), failed: true, undo: undo}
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
			return doneMsg{note: pr + ": " + strings.Join(said, ", ") + " acknowledged", rerun: []string{tracker}, edit: edit}
		case len(f) > 0 && f[0] == "unacknowledged":
			return doneMsg{note: pr + ": " + plural(count(1), "acknowledgement") + " undone", rerun: []string{tracker}, edit: edit}
		}
		msg := doneMsg{note: pr + ": nothing to acknowledge", nothing: true}
		if edit != nil { // its row was behind
			msg.edit, msg.rerun = edit, []string{tracker}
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
		threads, reviews, comments := slices.Clone(d.Threads), slices.Clone(d.Reviews), slices.Clone(d.Comments)
		was = func() { d.Threads, d.Reviews, d.Comments = threads, reviews, comments }
		d.acknowledge(on)
		open = d.open(false)
	}
	edit = func(r *board.Row) { r.Threads, r.Comments = open[0], open[1] }
	key, threads, comments := syncKey(r), r.Threads, r.Comments
	before := m.edits[key]
	edit(r)
	m.editRows(key, edit)
	return edit, func() {
		was()
		delete(m.edits, key)
		m.editRows(key, func(r *board.Row) { r.Threads, r.Comments = threads, comments })
		if delete(m.edits, key); before != nil {
			m.edits[key] = before
		}
	}
}

// open: its threads and its comments as its row counts them; acked: those
// acknowledged instead
func (d *detail) open(acked bool) (n [2]int) {
	n[0] = count(d.Threads, func(t thread) bool { return !t.Resolved && !t.Draft && t.Acked == acked })
	n[1] = count(d.Comments, func(c comment) bool { return !c.Mine && c.Acked == acked && says(c.Body) }) +
		count(d.Reviews, func(r review) bool { return !r.Mine && r.State != "DISMISSED" && r.Acked == acked && says(r.Body) })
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
	was := func() {}
	if d != nil && latest.ID != "" {
		was = d.acknowledge(func(c ticketComment) bool { return c.Acked || !c.CreatedAt.After(latest.CreatedAt) })
	}
	return m.workOn(r, func() tea.Msg {
		for _, comment := range said {
			if _, err := m.sh("linear_acknowledge", id, comment); err != nil {
				return doneMsg{note: id + ": not acknowledged: " + err.Error(), failed: true, undo: was}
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
	was := d.acknowledge(func(ticketComment) bool { return false })
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh("linear_unacknowledge", args...); err != nil {
			return doneMsg{note: id + ": still acknowledged: " + err.Error(), failed: true, undo: was}
		}
		return doneMsg{note: id + ": acknowledgement undone", rerun: []string{"linear-issues"}, edit: func(*board.Row) {}}
	})
}

// acknowledge: undo: as they were
func (d *ticketDetail) acknowledge(acked func(ticketComment) bool) (undo func()) {
	was := d.Comments
	d.Comments = slices.Clone(was)
	for i, c := range was {
		d.Comments[i].Acked = acked(c)
	}
	return func() { d.Comments = was }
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
