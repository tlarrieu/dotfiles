package main

import (
	"cmp"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// A comment of mine edited (c on it in comment mode, cc: my latest, see
// talk.go), on a ticket (see linear_edit_comment) or a
// pull request (see github_edit_comment: its conversation's, a review
// thread's, a review's summary, my pending review's drafts too): the
// latest first, its text in the input; ctrl+n,
// ctrl+p an older one, a newer one (what's typed in each kept, see
// askKey). Enter: saved (unchanged, empty: nothing done), its details
// fetched again

// openEdit: the prompt editing the first of mine (my comments on r, what:
// its name), its text in the input; ctrl+n, ctrl+p the others
func (m *model) openEdit(r *board.Row, what string, mine []answer) tea.Cmd {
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

// threadMine: t's comment i (0: its first, then its replies), to edit: ok
// false, not mine (a draft of mine: mine, GitHub edits it as any)
func threadMine(t thread, i int) (answer, bool) {
	card := func(width int, now time.Time) []string {
		return threadLines(t, width, now, time.Time{})
	}
	if i == 0 {
		return mineToEdit(t.Comment, t.Body, t.At, true, card), t.Mine && t.Comment != ""
	}
	c := t.Comments[i-1]
	return mineToEdit(c.ID, c.Body, c.At, true, card), c.Mine && c.ID != ""
}

// saidMine: a conversation's comment, a review's summary, to edit: ok
// false, not mine (nothing said, no id)
func saidMine(id, author, state, body string, mine bool, at time.Time) (answer, bool) {
	if !mine || id == "" || strings.TrimSpace(body) == "" {
		return answer{}, false
	}
	card := func(width int, now time.Time) []string {
		return saidLines(said{author, state, body, false, at}, width, now, math.MaxInt)
	}
	return mineToEdit(id, body, at, false, card), true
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
