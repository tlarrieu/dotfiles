package main

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// C: a comment of mine edited, on a ticket (see linear_edit_comment) or a
// pull request (see github_edit_comment: its conversation's, a review
// thread's, a review's summary; my pending review's drafts left out, r's
// review edits them): the latest first, its text in the input; ctrl+n,
// ctrl+p an older one, a newer one (what's typed in each kept, see
// askKey). Enter: saved (unchanged, empty: nothing done), its details
// fetched again

// editComment: C, the prompt editing my latest comment on r (its
// discussion fetched first)
func (m *model) editComment(r *board.Row) tea.Cmd {
	var mine []answer
	what, fetched := "", false
	switch {
	case r.Ticket != nil:
		d := m.tickets[r.Ticket.ID]
		what, fetched = r.Ticket.ID, d != nil && d.err == "" && (!d.at.IsZero() || d.static)
		if fetched {
			mine = ticketMine(d)
		}
	case prRow(r):
		d := m.details[detailKey(r)]
		what, fetched = detailRow(r).Label(), d != nil && (!d.at.IsZero() || d.static)
		if fetched {
			mine = prMine(d)
		}
	default:
		m.say("Nothing to edit there")
		return nil
	}
	switch {
	case !fetched:
		m.say("%s: its discussion not fetched yet", what)
		return nil
	case len(mine) == 0:
		m.say("%s: no comment of mine to edit", what)
		return nil
	}
	slices.SortStableFunc(mine, func(a, b answer) int { return b.at.Compare(a.at) })
	cmd := m.openText(editHeading(what, mine[0]), "a comment, in markdown", nil)
	a := m.ask
	a.replies, a.what, a.scroll, a.edits = mine, what, -1, map[int]string{}
	a.input.SetValue(mine[0].body)
	people, read := m.mentionsFor(r)
	a.people, cmd = people, tea.Batch(cmd, read)
	a.submit = func(text string) tea.Cmd {
		to := a.answering()
		if strings.TrimSpace(text) == strings.TrimSpace(to.body) {
			m.say("%s: unchanged", what)
			return nil
		}
		return m.saveEdit(r, what, to.edit, text)
	}
	return cmd
}

// editHeading: the prompt's heading, editing a on what
func editHeading(what string, a answer) string {
	return bold.Render(what) + ": my comment of " + a.when + ", edited"
}

// editTo: the edit prompt on another comment of mine (i: its place), what
// was typed in the one left kept, the one's text back (what was typed in
// it before, else its own)
func (a *ask) editTo(i int) {
	a.edits[a.reply] = a.input.Value()
	a.reply, a.scroll = i, -1
	a.input.SetValue(cmp.Or(a.edits[i], a.replies[i].body))
	a.heading = editHeading(a.what, a.answering())
}

// mineToEdit: a comment of mine, to edit (id: its own), its card (a
// thread's, when it's in one: the thread whole)
func mineToEdit(id, body string, at time.Time, thread bool, card func(width int, now time.Time) []string) answer {
	a := answer{edit: id, body: body, at: at, card: card, label: gist(body), when: at.Local().Format("Jan 2 15:04")}
	if thread {
		a.thread = id // (its card shown at its end, see replyCard)
	}
	return a
}

// ticketMine: my comments on a ticket
func ticketMine(d *ticketDetail) []answer {
	byThread := map[string][]ticketComment{}
	for _, c := range d.Comments {
		root := cmp.Or(c.ParentID, c.ID)
		byThread[root] = append(byThread[root], c)
	}
	var out []answer
	for _, c := range d.Comments {
		if !c.Mine || c.ID == "" {
			continue
		}
		thread := byThread[cmp.Or(c.ParentID, c.ID)]
		card := func(width int, now time.Time) []string {
			var lines []string
			for i, c := range thread {
				if i > 0 {
					lines = append(lines, cardRule)
				}
				lines = append(lines, saidLines(said{Author: c.Author.Name, Body: c.Body, At: c.CreatedAt}, width, now, math.MaxInt)...)
			}
			return lines
		}
		out = append(out, mineToEdit(c.ID, c.Body, c.CreatedAt, len(thread) > 1, card))
	}
	return out
}

// prMine: my comments on a pull request: in its review threads, on its
// conversation, my reviews' summaries (drafts left out)
func prMine(d *detail) []answer {
	var out []answer
	for _, t := range d.Threads {
		if t.Draft {
			continue
		}
		card := func(width int, now time.Time) []string {
			return threadLines(t, width, now, time.Time{})
		}
		if t.Mine && t.Comment != "" {
			out = append(out, mineToEdit(t.Comment, t.Body, t.At, true, card))
		}
		for _, c := range t.Comments {
			if c.Mine && !c.Draft && c.ID != "" {
				out = append(out, mineToEdit(c.ID, c.Body, c.At, true, card))
			}
		}
	}
	alone := func(id, author, state, body string, at time.Time) {
		card := func(width int, now time.Time) []string {
			return saidLines(said{author, state, body, false, at}, width, now, math.MaxInt)
		}
		out = append(out, mineToEdit(id, body, at, false, card))
	}
	for _, c := range d.Comments {
		if c.Mine && c.ID != "" {
			alone(c.ID, c.Author, "", c.Body, c.At)
		}
	}
	for _, r := range d.Reviews {
		if r.Mine && r.ID != "" && strings.TrimSpace(r.Body) != "" {
			alone(r.ID, r.Author, r.State, r.Body, r.At)
		}
	}
	return out
}

// saveEdit: my comment id on r written anew, text; its details fetched
// again after (see commentedMsg)
func (m *model) saveEdit(r *board.Row, what, id, text string) tea.Cmd {
	sh := m.sh
	fn := "github_edit_comment"
	if r.Ticket != nil {
		fn = "linear_edit_comment"
	}
	key := syncKey(r)
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		out, err := sh(fn, id, text)
		if err != nil {
			return commentedMsg{key: key, row: r.Key, note: what + ": not edited: " + firstLine(cmp.Or(strings.TrimSpace(out), err.Error())), failed: true}
		}
		return commentedMsg{key: key, row: r.Key, note: what + ": comment edited", rerun: commentTrackers(r)}
	})
}
