package main

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Comments written here (a prompt, see openText), on a ticket (see
// linear_comment) or a pull request (see github_comment):
//   - c: an answer to what was said, the latest first (ctrl+n: an older
//     one; ctrl+p from the latest: a new comment, a ticket's thread, its
//     conversation's). A ticket's thread: a reply in it. A pull request's
//     open thread: a reply in it; its conversation's comments, its
//     reviews' summaries (GitHub threads neither): a comment quoting it,
//     its author mentioned (but a bot).
//     Nothing to answer (its discussion not fetched yet): a new comment
// Its details fetched again once it's posted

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
	// What it is, in full: a card's lines width wide (a thread's comments
	// all, its latest last), shown above a reply's input (see openReply)
	card func(width int, now time.Time) []string
	// A comment of mine to edit (see editComment): its id, its text, when
	// it was written (the prompt's heading's)
	edit, body, when string
}

// comment: c, a reply to what was said (its discussion fetched first), a
// new comment a ctrl+p away; nothing to answer: a new comment
func (m *model) comment(r *board.Row) tea.Cmd {
	what, answers, fetched, ok := m.discussion(r, ticketAnswers, prAnswers)
	if !ok {
		m.say("Nothing to comment on there")
		return nil
	}
	if !fetched {
		m.say("%s: its discussion not fetched yet, a new comment", what)
	}
	if len(answers) == 0 {
		return m.openComment(r, what)
	}
	slices.SortStableFunc(answers, func(a, b answer) int { return b.at.Compare(a.at) })
	return m.openReply(r, what, answers)
}

// discussion: what r's discussion is (a ticket's id, a pull request's
// label), what of it tickets or prs pick (once fetched); ok: one there
// (a ticket, a pull request)
func (m *model) discussion(r *board.Row, tickets func(*ticketDetail) []answer, prs func(*detail) []answer) (what string, got []answer, fetched, ok bool) {
	switch {
	case r.Ticket != nil:
		d := m.tickets[r.Ticket.ID]
		if fetched = d != nil && d.err == "" && (!d.at.IsZero() || d.static); fetched {
			got = tickets(d)
		}
		return r.Ticket.ID, got, fetched, true
	case prRow(r):
		d := m.details[detailKey(r)]
		if fetched = d != nil && (!d.at.IsZero() || d.static); fetched {
			got = prs(d)
		}
		return detailRow(r).Label(), got, fetched, true
	}
	return "", nil, false, false
}

// openReply: the prompt for a reply on r, to the latest of answers (the
// latest first), shown in full above its input; ctrl+n, ctrl+p: to an
// older one, a newer one, shown instead (see askKey), the latest's newer
// a new comment
func (m *model) openReply(r *board.Row, what string, answers []answer) tea.Cmd {
	cmd := m.openText(answerHeading(what, answers[0]), "a comment, in markdown", nil)
	a := m.ask
	a.replies, a.what, a.scroll = answers, what, -1
	people, read := m.mentionsFor(r)
	a.people, cmd = people, tea.Batch(cmd, read)
	a.submit = func(text string) tea.Cmd {
		if a.reply < 0 {
			return m.postComment(r, what, "", text, false)
		}
		to := answers[a.reply]
		if to.quote != "" {
			text = quoted(to, text)
		}
		return m.postComment(r, what, to.thread, text, true)
	}
	return cmd
}

// answering: what the reply answers (zero: none, a new comment)
func (a *ask) answering() answer {
	if a.reply < 0 || a.reply >= len(a.replies) {
		return answer{}
	}
	return a.replies[a.reply]
}

// answerHeading: a prompt's heading, answering a (zero: a new comment) on
// what
func answerHeading(what string, a answer) string {
	switch {
	case a.thread != "":
		return bold.Render(what) + ": a reply to " + a.who + "'s thread"
	case a.quote != "":
		return bold.Render(what) + ": a comment quoting " + a.who
	}
	return bold.Render(what) + ": a new comment"
}

// ticketAnswers: a ticket's threads, to reply in, each when last said in
func ticketAnswers(d *ticketDetail) []answer {
	var out []answer
	for _, c := range d.Comments {
		if c.ParentID == "" {
			out = append(out, ticketThreadAnswer(d, c))
		}
	}
	return out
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
	return answer{label: who + ": " + gist(root.Body), at: last, thread: root.ID, card: ticketThreadCard(thread), who: who}
}

// ticketThreadCard: a ticket's thread, as a picker's card shows it: its
// comments in full, ruled apart
func ticketThreadCard(thread []ticketComment) func(width int, now time.Time) []string {
	return func(width int, now time.Time) []string {
		var lines []string
		for i, c := range thread {
			if i > 0 {
				lines = append(lines, cardRule)
			}
			lines = append(lines, saidLines(said{Author: c.Author.Name, Body: c.Body, At: c.CreatedAt}, width, now, math.MaxInt)...)
		}
		return lines
	}
}

// prAnswers: a pull request's open threads (a reply in each), its
// conversation's comments and its reviews' summaries (quoted; a bot's not
// mentioned: called, it might run again). My drafts left out: the threads
// my pending review started, my draft replies (in a thread's card, its
// latest's time)
func prAnswers(d *detail) []answer {
	var out []answer
	for _, t := range d.Threads {
		if t.Resolved || t.ID == "" || t.Draft {
			continue
		}
		out = append(out, threadAnswer(t))
	}
	for _, c := range d.Comments {
		if a, ok := toldAnswer(c.Author, "", c.Body, c.Bot, c.At); ok {
			out = append(out, a)
		}
	}
	for _, r := range d.Reviews {
		if a, ok := toldAnswer(r.Author, r.State, r.Body, r.Bot, r.At); ok {
			out = append(out, a)
		}
	}
	return out
}

// threadAnswer: a reply in t (my draft replies left out of its card, its
// latest's time)
func threadAnswer(t thread) answer {
	last, said := t.At, t.Comments[:0:0]
	for _, c := range t.Comments {
		if c.Draft {
			continue
		}
		said = append(said, c)
		if c.At.After(last) {
			last = c.At
		}
	}
	t.Replies -= len(t.Comments) - len(said) // (else told as more on GitHub)
	t.Comments = said
	where := t.Path
	if t.Line > 0 {
		where += ":" + itoa(t.Line)
	}
	card := func(width int, now time.Time) []string {
		return threadLines(t, width, now, time.Time{})
	}
	return answer{label: where + ", " + cmp.Or(t.Author, "someone") + ": " + gist(t.Body), at: last, thread: t.ID, card: card,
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
	card := func(width int, now time.Time) []string {
		return saidLines(said{author, state, body, bot, at}, width, now, math.MaxInt)
	}
	return answer{label: cmp.Or(author, "someone") + ": " + gist(body), at: at, quote: body, by: by, card: card,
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
	cmd := m.openText(answerHeading(what, answer{}), "a comment, in markdown", func(text string) tea.Cmd {
		return m.postComment(r, what, "", text, false)
	})
	people, read := m.mentionsFor(r)
	m.ask.people = people
	return tea.Batch(cmd, read)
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

// replyCard: what the reply answers, in full, a card width wide: as much
// of it as room holds (its lines left above and below told on its edges,
// see torn), a blank line after. Scrolled (see askKey): as it opens, a
// thread at its end (its latest comment), a comment at its start
func (m *model) replyCard(width, room int) []string {
	a := m.ask
	to := a.answering()
	if to.card == nil { // (a new comment's: none)
		return nil
	}
	card := cardBox(to.card(max(width-4, 1), m.now), width)
	room = max(room-1, 3)
	if len(card) <= room {
		a.scroll, a.room = 0, len(card)
		return append(card, "")
	}
	top := a.scroll
	if top < 0 {
		top = 0
		if to.thread != "" {
			top = len(card) - room
		}
	}
	top = min(top, len(card)-room)
	a.scroll, a.room = top, room
	return append(torn(card[top:top+room], top, len(card)-top-room, width), "")
}
