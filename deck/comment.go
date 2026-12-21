package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Comments written here (a prompt, see openText), on a ticket (see
// linear_comment) or a pull request (see github_comment), from the
// Discussion tab: C a new one; in comment mode (see talk.go), c an answer
// to the comment under the cursor. A ticket's thread: a reply in it. A
// pull request's open thread: a reply in it; its conversation's
// comments, its reviews' summaries (GitHub threads neither): a comment
// quoting it, its author mentioned (but a bot). Its details fetched again
// once it's posted

// answer: what a comment answers: a thread (its id: a ticket's first
// comment's, a pull request's thread's), else a comment quoted (quote,
// by: its author, mentioned)
type answer struct {
	label  string // its gist: who, what they said
	who    string // who said it (a thread: who opened it), the prompt's heading's
	at     time.Time
	thread string
	quote  string
	by     string
	// A comment of mine to edit (see editComment): its id, its text, when
	// it was written (the prompt's heading's)
	edit, body, when string
}

// newComment: C on the Discussion tab (c there, none to put the cursor
// on): a new comment on r, its box at the tab's bottom (see talkbox.go)
func (m *model) newComment(r *board.Row) tea.Cmd {
	cmd := m.openComment(r, talkWhat(r))
	if m.ask != nil {
		m.openNewBox(m.ask, r)
	}
	return cmd
}

// openReply: the reply to to (on r, what: its name), its box in comment
// mode's tab, under the comment keyed key (see talkbox.go): in its
// thread, else quoting it
func (m *model) openReply(r *board.Row, what string, to answer, key string) tea.Cmd {
	cmd := m.openText(rowRef(r), "a comment, in markdown", nil)
	a := m.ask
	a.lead = answerLead(to)
	m.talkBoxed(a, r, key, answerLabel(to), false, "")
	people, read := m.mentionsFor(r)
	a.people, cmd = people, tea.Batch(cmd, read)
	a.submit = func(text string) tea.Cmd {
		if to.quote != "" {
			text = quoted(to, text)
		}
		if to.thread != "" && r.Ticket == nil {
			return m.draftReply(r, a.talk, to.thread, text)
		}
		return m.postComment(r, what, to.thread, text, true)
	}
	return cmd
}

// draftReply: text, a reply in r's review thread thread, in my pending
// review (see github_draft_reply): shown at once, a draft, submitted with
// the rest (v); taken back if GitHub won't, its box's text kept (box nil:
// none)
func (m *model) draftReply(r *board.Row, box *talkBox, thread, text string) tea.Cmd {
	pr := detailRow(r)
	c := comment{Author: m.myAuthor(r), Body: text, At: m.now, Draft: true, Mine: true}
	var kept talkBox
	if box != nil {
		kept = *box
	}
	return m.talkChange(r, func(d *detail) {
		for i := range d.Threads {
			if d.Threads[i].ID == thread {
				d.Threads[i].Comments = append(slices.Clone(d.Threads[i].Comments), c)
				d.Threads[i].Replies++
			}
		}
	}, func(d *detail) {
		for i := range d.Threads {
			t := &d.Threads[i]
			if j := slices.IndexFunc(t.Comments, func(o comment) bool { return o.ID == "" && o.Draft && o.Body == text }); t.ID == thread && j >= 0 {
				t.Comments = slices.Delete(slices.Clone(t.Comments), j, j+1)
				t.Replies = max(t.Replies-1, 0)
			}
		}
		if box != nil {
			m.keepUnsent(kept, text)
		}
	}, pr.Label()+": reply drafted: v to submit it", "github_draft_reply", pr.Repo, itoa(pr.Number), thread, text)
}

// answerLead: a prompt's heading's lead, answering a (zero: a new
// comment), dimmed before what it's on (see ask.lead)
func answerLead(a answer) string {
	if a.thread != "" || a.quote != "" {
		return dim.Render("reply on ")
	}
	return dim.Render("comment on ")
}

// answerLabel: what a comment answering a is (zero: a new comment)
func answerLabel(a answer) string {
	switch {
	case a.thread != "":
		return "a reply to " + a.who + "'s thread"
	case a.quote != "":
		return "a comment quoting " + a.who
	}
	return "a new comment"
}

// ticketThreadAnswer: a reply in the thread root opens on d (its first
// comment), when last said in
func ticketThreadAnswer(d *ticketDetail, root ticketComment) answer {
	thread, last := []ticketComment{root}, root.CreatedAt
	for _, c := range d.Comments {
		if c.ParentID == root.ID && root.ID != "" {
			thread = append(thread, c)
			if c.CreatedAt.After(last) {
				last = c.CreatedAt
			}
		}
	}
	who := cmp.Or(root.Author.Name, "someone")
	return answer{label: who + ": " + gist(root.Body), at: last, thread: root.ID, who: who}
}

// threadAnswer: a reply in t, when last said in (my draft replies left
// out)
func threadAnswer(t thread) answer {
	last := t.At
	for _, c := range t.Comments {
		if !c.Draft && c.At.After(last) {
			last = c.At
		}
	}
	where := t.Path
	if t.Line > 0 {
		where += ":" + itoa(t.Line)
	}
	return answer{label: where + ", " + cmp.Or(t.Author, "someone") + ": " + gist(t.Body), at: last, thread: t.ID,
		who: cmp.Or(t.Author, "someone")}
}

// toldAnswer: a comment quoting what was said (a conversation's comment,
// a review's summary), its author mentioned (a bot's not: called, it might
// run again); ok false: nothing said
func toldAnswer(author, state, body string, bot bool, at time.Time) (answer, bool) {
	if strings.TrimSpace(cleanBody(body)) == "" {
		return answer{}, false
	}
	by := author
	if bot {
		by = ""
	}
	return answer{label: cmp.Or(author, "someone") + ": " + gist(body), at: at, quote: body, by: by,
		who: cmp.Or(author, "someone")}, true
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

// openComment: the prompt for a new comment on r (what: its name),
// posted once written (a reply's: see openReply)
func (m *model) openComment(r *board.Row, what string) tea.Cmd {
	var a *ask
	cmd := m.openText(rowRef(r), "a comment, in markdown", func(text string) tea.Cmd {
		if r.Ticket == nil && m.details[detailKey(r)] != nil {
			return m.sendComment(r, a.talk, text)
		}
		return m.postComment(r, what, "", text, false)
	})
	a = m.ask
	a.lead = answerLead(answer{})
	people, read := m.mentionsFor(r)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// sendComment: text, a new comment on r's pull request (its
// conversation): shown at once, told sending (see sending) until GitHub
// takes it, its details fetched again; taken back if GitHub won't, its
// box's text kept (box nil: none)
func (m *model) sendComment(r *board.Row, box *talkBox, text string) tea.Cmd {
	pr := detailRow(r)
	c := comment{Author: m.myAuthor(r), Body: text, At: m.now, Mine: true, Sending: true}
	var kept talkBox
	if box != nil {
		kept = *box
	}
	var before []comment
	return m.talkChange(r, func(d *detail) { before, d.Comments = d.Comments, append(slices.Clone(d.Comments), c) }, func(d *detail) {
		d.Comments = before
		if box != nil {
			m.keepUnsent(kept, text)
		}
	}, pr.Label()+": commented", "github_comment", pr.Repo, itoa(pr.Number), text, "")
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
		return commentedMsg{key: key, row: r.Key, note: note, rerun: commentTrackers(r)}
	})
}

// commentedMsg: a comment posted (or failing): said, its row released, its
// details (shown) fetched again
type commentedMsg struct {
	key, row, note string
	failed         bool
	rerun          []string // its row's trackers (see commentTrackers)
	undo           func()   // failed: what was shown at once taken back (see talkChange)
}

// commentTrackers: the trackers telling r's row (whether it needs me),
// rerun once I commented on it
func commentTrackers(r *board.Row) []string {
	if r.Ticket != nil {
		return []string{"linear-projects --ticket " + r.Ticket.ID, "linear-issues"}
	}
	return []string{reviewTracker(detailRow(r))}
}

func (m *model) gotCommented(msg commentedMsg) tea.Cmd {
	m.release(msg.key)
	if msg.failed {
		if msg.undo != nil {
			msg.undo()
		}
		m.warn("%s", msg.note)
	} else {
		m.say("%s", msg.note)
	}
	// Failed too: its details fetched again all the same, GitHub's own told
	// (not what was shown, taken back)
	var rerun tea.Cmd
	if len(msg.rerun) > 0 { // (behind: its row reloads as their caches change, held no longer)
		run := m.refresh(msg.rerun...)
		rerun = func() tea.Msg { run(); return nil }
	}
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
	return tea.Batch(m.fetchDetails(), rerun)
}
