package main

import (
	"deck/board"
	"deck/pullrequest"
	"deck/theme"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Edits a comment of mine in its place, drafts of a pending review too. Enter
// saves, unless unchanged or empty.

func (m *model) openEdit(r *board.Row, what string, mine answer, key string) tea.Cmd {
	cmd := m.openText(rowRef(r), "a comment, in markdown", nil)
	a := m.ask
	a.lead = theme.Dim.Render("edit on ")
	a.input.SetValue(mine.body)
	m.talkBoxed(a, r, key, true, mine.body)
	people, read := m.mentionsFor(r)
	a.people, cmd = people, tea.Batch(cmd, read)
	a.submit = func(text string) tea.Cmd {
		if strings.TrimSpace(text) == strings.TrimSpace(mine.body) {
			return nil
		}
		return m.saveEdit(r, a.box(), what, mine.edit, text)
	}
	return cmd
}

func mineToEdit(id, body string, at time.Time) answer {
	return answer{edit: id, body: body, at: at}
}

// threadMine: t's comment i (0: its first, then its replies); a draft of
// mine counts as mine, GitHub edits it as any
func threadMine(t pullrequest.Thread, i int) (answer, bool) {
	if i == 0 {
		return mineToEdit(t.Comment, t.Body, t.At), t.Mine && t.Comment != ""
	}
	c := t.Comments[i-1]
	return mineToEdit(c.ID, c.Body, c.At), c.Mine && c.ID != ""
}

// saidMine: a conversation's comment, a review's summary; not editable
// without an id
func saidMine(id, body string, mine bool, at time.Time) (answer, bool) {
	if !mine || id == "" || strings.TrimSpace(body) == "" {
		return answer{}, false
	}
	return mineToEdit(id, body, at), true
}

// saveEdit: not taken: the box's text kept (box nil: none)
func (m *model) saveEdit(r *board.Row, box *talkBox, what, id, text string) tea.Cmd {
	unsent := m.keeping(box, text)
	if !onLinear(r) && m.details[detailKey(r)] != nil { // shown at once; told sending until GitHub takes it
		var threads []pullrequest.Thread
		var comments []pullrequest.Comment
		var reviews []pullrequest.Review
		return m.talkChange(r, func(d *detail) {
			threads, comments, reviews = d.Threads, d.Comments, d.Reviews
			d.Threads, d.Comments, d.Reviews = slices.Clone(d.Threads), slices.Clone(d.Comments), slices.Clone(d.Reviews)
			for i := range d.Threads {
				t := &d.Threads[i]
				if t.Comment == id {
					t.Body, t.Sending = text, true
				}
				if j := slices.IndexFunc(t.Comments, func(c pullrequest.Comment) bool { return c.ID == id }); j >= 0 {
					t.Comments = slices.Clone(t.Comments)
					t.Comments[j].Body, t.Comments[j].Sending = text, true
				}
			}
			for i := range d.Comments {
				if d.Comments[i].ID == id {
					d.Comments[i].Body, d.Comments[i].Sending = text, true
				}
			}
			for i := range d.Reviews {
				if d.Reviews[i].ID == id {
					d.Reviews[i].Body = text
				}
			}
		}, func(d *detail) {
			d.Threads, d.Comments, d.Reviews = threads, comments, reviews
			unsent()
		}, "github_edit_comment", id, text)
	}
	sh := m.sh
	fn := "github_edit_comment"
	if onLinear(r) {
		fn = "linear_edit_comment"
	}
	var key string
	var unedit func()
	if d := m.linearTalk(r); d != nil {
		was := d.Comments
		d.Comments = slices.Clone(was)
		for i := range d.Comments {
			if d.Comments[i].ID == id {
				d.Comments[i].Body, d.Comments[i].Sending = text, true
			}
		}
		key, unedit = m.touch(linearKey(r)), func() { d.Comments = was }
	}
	return m.postOn(key, r, func() (string, error) { return sh(fn, id, text) }, what+": not edited: ", undoing(unedit, unsent), false)
}
