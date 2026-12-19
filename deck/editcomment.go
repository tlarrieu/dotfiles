package main

import (
	"cmp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// A comment of mine edited (c on it in comment mode, cc: my latest, see
// talk.go), on a ticket (see linear_edit_comment) or a pull request (see
// github_edit_comment: its conversation's, a review thread's, a review's
// summary, my pending review's drafts too): its box in its place (see
// talkbox.go), its text in it. Enter: saved (unchanged, empty: nothing
// done), its details fetched again

// openEdit: mine (on r, what: its name) edited, its box in place of the
// comment keyed key, its text in it
func (m *model) openEdit(r *board.Row, what string, mine answer, key string) tea.Cmd {
	cmd := m.openText(editHeading(what, mine), "a comment, in markdown", nil)
	a := m.ask
	a.input.SetValue(mine.body)
	m.talkBoxed(a, r, key, "my comment of "+mine.when+", edited", true, mine.body)
	people, read := m.mentionsFor(r)
	a.people, cmd = people, tea.Batch(cmd, read)
	a.submit = func(text string) tea.Cmd {
		if strings.TrimSpace(text) == strings.TrimSpace(mine.body) {
			m.say("%s: unchanged", what)
			return nil
		}
		return m.saveEdit(r, what, mine.edit, text)
	}
	return cmd
}

// editHeading: the prompt's heading, editing a on what
func editHeading(what string, a answer) string {
	return bold.Render(what) + ": my comment of " + a.when + ", edited"
}

// mineToEdit: a comment of mine, to edit (id: its own)
func mineToEdit(id, body string, at time.Time) answer {
	return answer{edit: id, body: body, at: at, label: gist(body), when: at.Local().Format("Jan 2 15:04")}
}

// threadMine: t's comment i (0: its first, then its replies), to edit: ok
// false, not mine (a draft of mine: mine, GitHub edits it as any)
func threadMine(t thread, i int) (answer, bool) {
	if i == 0 {
		return mineToEdit(t.Comment, t.Body, t.At), t.Mine && t.Comment != ""
	}
	c := t.Comments[i-1]
	return mineToEdit(c.ID, c.Body, c.At), c.Mine && c.ID != ""
}

// saidMine: a conversation's comment, a review's summary, to edit: ok
// false, not mine (nothing said, no id)
func saidMine(id, author, state, body string, mine bool, at time.Time) (answer, bool) {
	if !mine || id == "" || strings.TrimSpace(body) == "" {
		return answer{}, false
	}
	return mineToEdit(id, body, at), true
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
