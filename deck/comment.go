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

// An answer is a reply in its thread (a ticket's, a pull request's open one),
// else a comment quoting it, its author mentioned (but a bot).

// answer: a thread (its id: a ticket's first comment's, a pull request's
// thread's), else a comment quoted (quote, by: its author, mentioned)
type answer struct {
	at         time.Time
	thread     string
	quote      string
	by         string
	edit, body string
}

// newComment: a new comment on r, its box at the tab's bottom.
func (m *model) newComment(r *board.Row) tea.Cmd {
	cmd := m.openComment(r, talkWhat(r))
	if m.ask != nil {
		m.openNewBox(m.ask, r)
	}
	return cmd
}

// openReply: the reply to to (on r, what: its name), its box under the
// comment keyed key: in its thread, else quoting it
func (m *model) openReply(r *board.Row, what string, to answer, key string) tea.Cmd {
	cmd := m.openText(rowRef(r), "a comment, in markdown", nil)
	a := m.ask
	a.lead = answerLead(to)
	m.talkBoxed(a, r, key, false, "")
	people, read := m.mentionsFor(r)
	a.people, cmd = people, tea.Batch(cmd, read)
	a.submit = func(text string) tea.Cmd {
		if to.quote != "" {
			text = quoted(to, text)
		}
		if to.thread != "" && !onLinear(r) {
			return m.draftReply(r, a.box(), to.thread, text)
		}
		return m.postComment(r, a.box(), what, to.thread, text)
	}
	return cmd
}

// draftReply: shown at once, submitted with the rest (v). Taken back if GitHub
// won't, its box's text kept (box nil: none).
func (m *model) draftReply(r *board.Row, box *talkBox, thread, text string) tea.Cmd {
	pr := detailRow(r)
	c := pullrequest.Comment{Author: m.myAuthor(r), Body: text, At: m.now, Draft: true, Mine: true}
	unsent := m.keeping(box, text)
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
			if j := slices.IndexFunc(t.Comments, func(o pullrequest.Comment) bool { return o.ID == "" && o.Draft && o.Body == text }); t.ID == thread && j >= 0 {
				t.Comments = slices.Delete(slices.Clone(t.Comments), j, j+1)
				t.Replies = max(t.Replies-1, 0)
			}
		}
		unsent()
	}, "github_draft_reply", pr.Repo, itoa(pr.Number), thread, text)
}

// answerLead: the lead of a prompt's heading, answering a (zero: a new
// comment)
func answerLead(a answer) string {
	if a.thread != "" || a.quote != "" {
		return theme.Dim.Render("reply on ")
	}
	return theme.Dim.Render("comment on ")
}

// ticketThreadAnswer: a reply in the thread root, when last said in
func ticketThreadAnswer(d *ticketDetail, root ticketComment) answer {
	last := root.CreatedAt
	for _, c := range d.Comments {
		if c.ParentID == root.ID && root.ID != "" && c.CreatedAt.After(last) {
			last = c.CreatedAt
		}
	}
	return answer{at: last, thread: root.ID}
}

// threadAnswer: a reply in t, when last said in (my draft replies left
// out)
func threadAnswer(t pullrequest.Thread) answer {
	last := t.At
	for _, c := range t.Comments {
		if !c.Draft && c.At.After(last) {
			last = c.At
		}
	}
	return answer{at: last, thread: t.ID}
}

// toldAnswer: a comment quoting what was said (a conversation's comment,
// a review's summary), its author mentioned (a bot's not: called, it might
// run again); ok false: nothing said
func toldAnswer(author, body string, bot bool, at time.Time) (answer, bool) {
	if strings.TrimSpace(cleanBody(body)) == "" {
		return answer{}, false
	}
	by := author
	if bot {
		by = ""
	}
	return answer{at: at, quote: body, by: by}, true
}

// quoted: a comment quoted, its author mentioned, then text (as GitHub's
// "Quote reply"). Whole, its lines as written: cut, it misquotes; its indents
// and blank lines are markdown.
func quoted(a answer, text string) string {
	var lines []string
	for _, l := range strings.Split(cleanBody(a.quote), "\n") {
		if l = strings.TrimSuffix(l, "\r"); strings.TrimSpace(l) == "" {
			lines = append(lines, ">")
			continue
		}
		lines = append(lines, "> "+l)
	}
	mention := ""
	if a.by != "" {
		mention = "@" + a.by + " "
	}
	return strings.Join(lines, "\n") + "\n\n" + mention + text
}

// openComment: the prompt for a new comment on r; posted once written
func (m *model) openComment(r *board.Row, what string) tea.Cmd {
	var a *ask
	cmd := m.openText(rowRef(r), "a comment, in markdown", func(text string) tea.Cmd {
		if !onLinear(r) && m.details[detailKey(r)] != nil {
			return m.sendComment(r, a.box(), text)
		}
		return m.postComment(r, a.box(), what, "", text)
	})
	a = m.ask
	a.lead = answerLead(answer{})
	people, read := m.mentionsFor(r)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// sendComment: shown at once, told sending until GitHub takes it. Taken back
// if GitHub won't, its box's text kept (box nil: none).
func (m *model) sendComment(r *board.Row, box *talkBox, text string) tea.Cmd {
	pr := detailRow(r)
	c := pullrequest.Comment{Author: m.myAuthor(r), Body: text, At: m.now, Mine: true, Sending: true}
	unsent := m.keeping(box, text)
	var before []pullrequest.Comment
	return m.talkChange(r, func(d *detail) { before, d.Comments = d.Comments, append(slices.Clone(d.Comments), c) }, func(d *detail) {
		d.Comments = before
		unsent()
	}, "github_comment", pr.Repo, itoa(pr.Number), text)
}

// postComment: text posted on r, in thread (a ticket's; "": none). Not
// taken: its box's text kept (box nil: none)
func (m *model) postComment(r *board.Row, box *talkBox, what, thread, text string) tea.Cmd {
	sh := m.sh
	var call func() (string, error)
	if onLinear(r) {
		id := r.Key // project:<id>
		if r.Ticket != nil {
			id = r.Ticket.ID
		}
		call = func() (string, error) { return sh("linear_comment", id, text, thread) }
	} else {
		pr := detailRow(r)
		repo, number := pr.Repo, itoa(pr.Number)
		call = func() (string, error) { return sh("github_comment", repo, number, text) }
	}
	key, unsay := m.sayNow(r, thread, text)
	unanswer := m.answerNow(r)
	return m.postOn(key, r, call, what+": not posted: ", undoing(m.keeping(box, text), unsay, m.seeNow(r), unanswer), unanswer != nil)
}

// sayNow: shown on Linear's r before it's posted. key: of its details; "": not
// there
func (m *model) sayNow(r *board.Row, thread, text string) (key string, undo func()) {
	d := m.linearTalk(r)
	if d == nil || !d.has() {
		return "", nil
	}
	c := ticketComment{ParentID: thread, Body: text, CreatedAt: m.now, Mine: true, Sending: true}
	c.Author.Name = "me"
	for _, o := range d.Comments {
		if o.Mine {
			c.Author = o.Author
		}
	}
	was := d.Comments
	d.Comments = append(slices.Clone(was), c)
	return m.touch(linearKey(r)), func() { d.Comments = was }
}

// linearKey: its details' key
func linearKey(r *board.Row) string {
	if r.Ticket != nil {
		return board.TicketKey(r.Ticket.ID)
	}
	return r.Key
}

// undoing: all of them, those there are
func undoing(all ...func()) func() {
	return func() {
		for _, undo := range all {
			if undo != nil {
				undo()
			}
		}
	}
}

// post: call, writing on r, its row held meanwhile; failing: failed and
// why told, undo run. edited: its row, by editNow
func (m *model) post(r *board.Row, call func() (string, error), failed string, undo func(), edited bool) tea.Cmd {
	return m.postOn("", r, call, failed, undo, edited)
}

// postOn: touched: the details key it's shown on already
func (m *model) postOn(touched string, r *board.Row, call func() (string, error), failed string, undo func(), edited bool) tea.Cmd {
	key, row := syncKey(r), r.Key
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		out, err := call()
		if err != nil {
			why := whyOf(out, err)
			return commentedMsg{key: key, row: row, note: failed + why, failed: true, undo: undo, touched: touched}
		}
		return commentedMsg{key: key, row: row, rerun: commentTrackers(r), edited: edited, touched: touched}
	})
}

// commentedMsg: a comment posted, or failing: told; its row released
type commentedMsg struct {
	key, row, note string // note: why, failed
	failed         bool
	rerun          []string // its row's trackers
	undo           func()   // failed: what was shown at once taken back
	edited         bool     // its row, until its trackers catch up
	touched        string   // see touch
}

// commentTrackers: the trackers telling r's row (whether it needs me),
// rerun once I commented on it
func commentTrackers(r *board.Row) []string {
	if r.Ticket != nil {
		return []string{"linear-projects --ticket " + r.Ticket.ID, "linear-issues"}
	}
	if r.Head != nil {
		return []string{"linear-projects --project " + r.Head.ID}
	}
	return []string{reviewTracker(detailRow(r))}
}

func (m *model) gotCommented(msg commentedMsg) tea.Cmd {
	m.release(msg.key)
	m.untouch(msg.touched)
	if msg.failed {
		if msg.undo != nil {
			msg.undo()
		}
		m.failed("%s", msg.note)
	}
	// Failed too: its details fetched again all the same, GitHub's own told
	// (not what was shown, taken back)
	var rerun tea.Cmd
	if len(msg.rerun) > 0 { // behind: its row reloads as their caches change, held no longer
		run := m.refresh(msg.rerun...)
		rerun = func() tea.Msg {
			run()
			if msg.edited && !msg.failed {
				return syncedMsg{key: msg.key, edit: true}
			}
			return nil
		}
	}
	for _, r := range m.rows {
		if r.Key == msg.row {
			m.staleWork(r)
		}
	}
	return tea.Batch(m.fetchDetails(), rerun)
}
