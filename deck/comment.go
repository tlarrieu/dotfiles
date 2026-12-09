package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Comments written here (a prompt, see openText), on a ticket (see
// linear_comment) or a pull request (see github_comment):
//   - c: an answer to what was said, picked (the latest first, Enter: it).
//     A ticket's thread: a reply in it. A pull request's open thread: a
//     reply in it; its conversation's comments, its reviews' summaries
//     (GitHub threads neither): a comment quoting it, its author mentioned
//     (but a bot).
//     Nothing to answer: a new comment, as C
//   - C: a new comment (a ticket's thread, its conversation's)
// Its details fetched again once it's posted

// answer: what a comment answers: a thread (its id: a ticket's first
// comment's, a pull request's thread's), else a comment quoted (quote,
// by: its author, mentioned)
type answer struct {
	label  string // as the picker, the prompt's heading show it
	at     time.Time
	thread string
	quote  string
	by     string
}

// comment: c (reply: what was said, picked, its discussion fetched first),
// C (a new comment)
func (m *model) comment(r *board.Row, reply bool) tea.Cmd {
	var answers []answer
	what, fetched := "", false
	switch {
	case r.Ticket != nil:
		d := m.tickets[r.Ticket.ID]
		what, fetched = r.Ticket.ID, d != nil && d.err == "" && (!d.at.IsZero() || d.static)
		if fetched {
			answers = ticketAnswers(d)
		}
	case prRow(r):
		d := m.details[detailKey(r)]
		what, fetched = detailRow(r).Label(), d != nil && (!d.at.IsZero() || d.static)
		if fetched {
			answers = prAnswers(d)
		}
	default:
		m.say("Nothing to comment on there")
		return nil
	}
	if reply && !fetched {
		m.say("Its discussion not fetched yet (C: a new comment)")
		return nil
	}
	if !reply || len(answers) == 0 {
		return m.openComment(r, what, answer{})
	}
	slices.SortStableFunc(answers, func(a, b answer) int { return b.at.Compare(a.at) })
	items := make([]pickItem, len(answers))
	for i, a := range answers {
		items[i] = pickItem{label: a.label, value: strconv.Itoa(i), note: ago(a.at, m.now)}
	}
	m.picker = newPicker(bold.Render(what)+": reply to", items, false, func(chosen []pickItem) tea.Cmd {
		if len(chosen) == 0 {
			return nil
		}
		i, _ := strconv.Atoi(chosen[0].value)
		return m.openComment(r, what, answers[i])
	})
	return nil
}

// ticketAnswers: a ticket's threads, to reply in, each when last said in
func ticketAnswers(d *ticketDetail) []answer {
	last := map[string]time.Time{}
	for _, c := range d.Comments {
		root := cmp.Or(c.ParentID, c.ID)
		if c.CreatedAt.After(last[root]) {
			last[root] = c.CreatedAt
		}
	}
	var out []answer
	for _, c := range d.Comments {
		if c.ParentID == "" {
			out = append(out, answer{label: cmp.Or(c.Author.Name, "someone") + ": " + gist(c.Body), at: last[c.ID], thread: c.ID})
		}
	}
	return out
}

// prAnswers: a pull request's open threads (a reply in each), its
// conversation's comments and its reviews' summaries (quoted; a bot's not
// mentioned: called, it might run again)
func prAnswers(d *detail) []answer {
	var out []answer
	for _, t := range d.Threads {
		if t.Resolved || t.ID == "" {
			continue
		}
		last := t.At
		for _, c := range t.Comments {
			if c.At.After(last) {
				last = c.At
			}
		}
		where := t.Path
		if t.Line > 0 {
			where += ":" + itoa(t.Line)
		}
		out = append(out, answer{label: where + ", " + cmp.Or(t.Author, "someone") + ": " + gist(t.Body), at: last, thread: t.ID})
	}
	said := func(author, body string, bot bool, at time.Time) {
		if strings.TrimSpace(cleanBody(body)) == "" {
			return
		}
		by := author
		if bot {
			by = ""
		}
		out = append(out, answer{label: cmp.Or(author, "someone") + ": " + gist(body), at: at, quote: body, by: by})
	}
	for _, c := range d.Comments {
		said(c.Author, c.Body, c.Bot, c.At)
	}
	for _, r := range d.Reviews {
		said(r.Author, r.Body, r.Bot, r.At)
	}
	return out
}

// gist: a comment's first line of text (its markdown rendered, plain),
// cut short
func gist(body string) string {
	for _, l := range markdown(cleanBody(body), 200, plain()) {
		if l = strings.TrimSpace(ansi.Strip(l)); l != "" {
			return cut(l, 60)
		}
	}
	return "…"
}

// quoted: a comment quoted (its first lines), its author mentioned, then
// text (as GitHub's "Quote reply")
func quoted(a answer, text string) string {
	var lines []string
	for _, l := range strings.Split(cleanBody(a.quote), "\n") {
		if l = strings.TrimSpace(l); l != "" && len(lines) < 3 {
			lines = append(lines, "> "+l)
		}
	}
	mention := ""
	if a.by != "" {
		mention = "@" + a.by + " "
	}
	return strings.Join(lines, "\n") + "\n\n" + mention + text
}

// openComment: the prompt for a comment on r (what: its name), answering
// a (zero: a new comment), posted once written
func (m *model) openComment(r *board.Row, what string, a answer) tea.Cmd {
	heading := bold.Render(what) + ": a new comment"
	switch {
	case a.thread != "":
		heading = bold.Render(what) + ": a reply to " + a.label
	case a.quote != "":
		heading = bold.Render(what) + ": a comment quoting " + a.label
	}
	return m.openText(heading, "a comment, in markdown", func(text string) tea.Cmd {
		if a.quote != "" {
			text = quoted(a, text)
		}
		return m.postComment(r, what, a.thread, text, a != answer{})
	})
}

// postComment: text posted on r, in thread ("": none), its details fetched
// again after (see commentedMsg)
func (m *model) postComment(r *board.Row, what, thread, text string, reply bool) tea.Cmd {
	sh := m.sh
	var call func() (string, error)
	if r.Ticket != nil {
		id := r.Ticket.ID
		call = func() (string, error) { return sh("linear_comment", id, text, thread) }
	} else {
		pr := detailRow(r)
		repo, number := pr.Repo, itoa(pr.Number)
		call = func() (string, error) { return sh("github_comment", repo, number, text, thread) }
	}
	key := syncKey(r)
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		out, err := call()
		if err != nil {
			return commentedMsg{key: key, row: r.Key, note: what + ": not posted: " + firstLine(cmp.Or(strings.TrimSpace(out), err.Error())), failed: true}
		}
		note := what + ": commented"
		if reply {
			note = what + ": replied"
		}
		return commentedMsg{key: key, row: r.Key, note: note}
	})
}

// commentedMsg: a comment posted (or failing): said, its row released, its
// details (shown) fetched again
type commentedMsg struct {
	key, row, note string
	failed         bool
}

func (m *model) gotCommented(msg commentedMsg) tea.Cmd {
	m.release(msg.key)
	if msg.failed {
		m.warn("%s", msg.note)
		return nil
	}
	m.say("%s", msg.note)
	for _, r := range m.rows {
		if r.Key != msg.row {
			continue
		}
		if r.Ticket != nil {
			if d := m.tickets[r.Ticket.ID]; d != nil {
				d.stale()
			}
		} else if d := m.details[detailKey(r)]; d != nil {
			d.stale()
		}
	}
	return m.fetchDetails()
}
