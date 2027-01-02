package main

import (
	"cmp"
	"deck/board"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"slices"
	"strings"
	"time"
)

// The News tab: what's to read on a pull request or a ticket, out of its
// Activity tab: what waits on me, as a pull request's icons count it, and what's
// new since I last marked it seen (space); my pending review, until submitted.
// In that tab's place while there's any.

// news: as details, drawn as the Activity tab's. new: some of what waits too
type news struct {
	pending        []pullrequest.Thread // with drafts of mine
	waiting, fresh detail
	ticket         ticketNews
	new            bool
}

// ticketNews: threads whole, a reply read with what it answers. changes: others',
// of its status and assignee alone (labels, estimates… are upkeep)
type ticketNews struct {
	waiting, fresh []ticketComment
	threads, said  int // how many of each
	changes        []ticketEvent
}

func (n news) any() bool { return len(n.pending) > 0 || n.count() > 0 }

// count: my drafts aside, told apart in the tab's title
func (n news) count() int {
	pushes := 0
	if len(n.fresh.History)+len(n.ticket.changes) > 0 {
		pushes = 1
	}
	return len(n.waiting.Threads) + len(n.waiting.Reviews) + len(n.waiting.Comments) + len(n.fresh.Reviews) +
		n.ticket.threads + n.ticket.said + pushes
}

// says: whether cleanBody leaves anything, without its cost: asked of each
// comment at each draw
func says(body string) bool {
	for {
		body = strings.TrimSpace(body)
		if !strings.HasPrefix(body, "<!--") {
			return body != ""
		}
		_, rest, ok := strings.Cut(body, "-->")
		if !ok {
			return true
		}
		body = rest
	}
}

// newsIn: since: when I last marked it seen (zero: never, nothing new). pushes:
// told, others' (me: my name)
func newsIn(d *detail, since time.Time, pushes bool, me string) news {
	var n news
	isNew := func(at time.Time) bool { return !since.IsZero() && at.After(since) }
	for _, t := range d.Threads {
		last, at := t.Mine, t.At
		if n := len(t.Comments); n > 0 {
			last, at = t.Comments[n-1].Mine, t.Comments[n-1].At
		}
		waits := !t.Resolved && !t.Draft && !t.Acked && !last
		n.new = n.new || waits && isNew(at)
		if t.Draft || slices.ContainsFunc(t.Comments, func(c pullrequest.Comment) bool { return c.Draft }) {
			n.pending = append(n.pending, t)
		} else if waits {
			n.waiting.Threads = append(n.waiting.Threads, t)
		}
	}
	var answered time.Time // all said before my last comment
	for _, c := range d.Comments {
		if c.Mine && c.At.After(answered) {
			answered = c.At
		}
	}
	waits := func(mine, acked bool, body string, at time.Time) bool {
		return !mine && !acked && says(body) && !at.Before(answered)
	}
	for _, c := range d.Comments {
		if waits(c.Mine, c.Acked, c.Body, c.At) {
			n.waiting.Comments, n.new = append(n.waiting.Comments, c), n.new || isNew(c.At)
		}
	}
	for _, r := range d.Reviews {
		switch {
		case r.State != "DISMISSED" && waits(r.Mine, r.Acked, r.Body, r.At):
			n.waiting.Reviews, n.new = append(n.waiting.Reviews, r), n.new || isNew(r.At)
		case !r.Mine && !r.Acked && isNew(r.At) && (r.State != "COMMENTED" || says(r.Body)):
			n.fresh.Reviews = append(n.fresh.Reviews, r)
		}
	}
	if pushes {
		for _, h := range d.History {
			if isNew(h.At) && h.Author != me {
				n.fresh.History = append(n.fresh.History, h)
			}
		}
	}
	n.new = n.new || len(n.fresh.Reviews)+len(n.fresh.History) > 0
	return n
}

// ticketNewsIn: a thread waits on me on my ticket, or once I took part or was
// asked (asks: the comment); between others, it's only new
func ticketNewsIn(d *ticketDetail, since time.Time, mine bool, asks string) (n ticketNews, fresh bool) {
	isNew := func(at time.Time) bool { return !since.IsZero() && at.After(since) }
	of := func(c ticketComment) string { return cmp.Or(c.ParentID, c.ID) }
	for i, first := range d.Comments {
		id := of(first)
		if slices.ContainsFunc(d.Comments[:i], func(c ticketComment) bool { return of(c) == id }) {
			continue
		}
		last, forMe, resolved, said := first, mine, false, false
		for _, c := range d.Comments[i:] {
			if of(c) != id {
				continue
			}
			if !c.CreatedAt.Before(last.CreatedAt) {
				last = c
			}
			forMe = forMe || c.Mine || c.ID == asks
			resolved = resolved || c.ResolvedAt != nil && c.ParentID == ""
			said = said || !c.Mine && !c.Acked && isNew(c.CreatedAt)
		}
		into := &n.waiting
		switch {
		case last.Mine || last.Acked:
			continue
		case forMe && !resolved:
			n.threads++
		case said:
			into = &n.fresh
			n.said++
		default:
			continue
		}
		fresh = fresh || said
		for _, c := range d.Comments[i:] {
			if of(c) == id {
				*into = append(*into, c)
			}
		}
	}
	for _, e := range d.History {
		if !e.Mine && isNew(e.At) && (e.Kind == "status_change" || e.Kind == "assignee_change") {
			n.changes = append(n.changes, e)
		}
	}
	return n, fresh || len(n.changes) > 0
}

// newsRow: with news of its own
func newsRow(r *board.Row) bool { return prRow(r) || r.Ticket != nil }

// toldRow: the row whose mark tells what's seen of r
func toldRow(r *board.Row) *board.Row {
	if r.Ticket == nil { // a ticket under a pull request: its own
		r = detailRow(r)
	}
	return ownRow(r)
}

// newsOf: none until its details are there
func (m *model) newsOf(r *board.Row) news {
	if r == nil || !newsRow(r) {
		return news{}
	}
	if t := r.Ticket; t != nil {
		d := m.tickets[t.ID]
		if d == nil || !d.has() {
			return news{}
		}
		asks := ""
		if r.Asks() {
			asks = r.Mention
		}
		var n news
		n.ticket, n.new = ticketNewsIn(d, m.seen[toldRow(r).Key].at, t.Assignee == "me", asks)
		return n
	}
	d := m.details[detailKey(r)]
	if d == nil {
		return news{}
	}
	return newsIn(d, m.seen[ownRow(r).Key].at, detailRow(r).Group == board.Review, m.myAuthor(r))
}

// withNewsCounts: r, its icons counting as its tabs do, changed at once with
// them: its tracker is behind, and tells none of a ticket's threads
func (m *model) withNewsCounts(r *board.Row) *board.Row {
	threads, comments, mine := r.Threads, r.Comments, r.Drafts
	d := m.details[detailKey(r)]
	switch {
	case r.Ticket != nil:
		comments = m.newsOf(r).ticket.threads
	case !prRow(r) || d == nil || !d.has():
	case d.err == "" && !d.kept && !d.static:
		open := d.open(false)
		threads, comments, mine = open[0], open[1], drafts(d.Threads)
	default: // behind too, maybe: the most either tells
		n := m.newsOf(r)
		threads, comments, mine = max(threads, len(n.waiting.Threads)), max(comments, len(n.waiting.Comments)+len(n.waiting.Reviews)), max(mine, drafts(n.pending))
	}
	if threads == r.Threads && comments == r.Comments && mine == r.Drafts {
		return r
	}
	x := *r
	x.Threads, x.Comments, x.Drafts = threads, comments, mine
	return &x
}

// newsUp: whether r's news shows in place of its Activity tab: by default;
// never put under me as I read the other
func (m *model) newsUp(r *board.Row) bool {
	if !m.newsOf(r).any() {
		return false
	}
	if m.tabRow == r.Key {
		switch {
		case m.tab == tabNews:
			return true
		case m.tab == tabActivity, m.overNews == r.Key:
			return false
		}
	}
	return true
}

// withNews: order, the News tab for the Activity one, first but for its agent's;
// after what my failing checks tell
func (m *model) withNews(r *board.Row, order []int) []int {
	if !m.newsUp(r) {
		return order
	}
	if p := detailRow(r); r.Ticket == nil && p.Group != board.Review && checksNeedMe(p) {
		order[slices.Index(order, tabActivity)] = tabNews
		return order
	}
	order = slices.DeleteFunc(order, func(t int) bool { return t == tabActivity })
	at := 0
	if len(order) > 0 && order[0] == tabAgent {
		at = 1
	}
	return slices.Insert(order, at, tabNews)
}

func (m *model) newsStops(r *board.Row, width int) (out []string, stops []stop) {
	n, since := m.newsOf(r), m.seen[toldRow(r).Key].at
	group := 0
	part := func(title string, lines []string, at []stop) {
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		out = append(out, ui.Cut(" "+title, width))
		at = shifted(at, len(out))
		for i := range at {
			at[i].group += group
		}
		if len(at) > 0 {
			group = at[len(at)-1].group + 1
		}
		out, stops = append(out, lines...), append(stops, at...)
	}
	waiting, fresh := theme.Bold.Render("Waiting on you"), theme.Bold.Render("New")+theme.Dim.Render(" since "+ago(since, m.now)+" · space: seen")
	if r.Ticket != nil {
		told := func(title string, comments []ticketComment, changes []ticketEvent) {
			if len(comments)+len(changes) == 0 {
				return
			}
			d := &ticketDetail{Comments: comments, History: changes, States: m.tickets[r.Ticket.ID].States, fetched: fetched{static: true}}
			lines, at := ticketTalkStops(d, r.Ticket.PRs, r.URL, width, m.now, "", since)
			part(title, lines, at)
		}
		told(waiting, n.ticket.waiting, nil)
		told(fresh, n.ticket.fresh, n.ticket.changes)
		return out, stops
	}
	if len(n.pending) > 0 {
		threads := unfolded(n.pending, "")
		for i := range threads {
			threads[i].unfolded = true // resolved meanwhile: my draft in it still to see
		}
		lines, at := activityOf(&detail{}, threads, width, m.now, since, "")
		part(theme.Bold.Render("Your pending review")+theme.Dim.Render(" · v: submit"), lines, at)
	}
	told := func(title string, d *detail) {
		if len(d.Threads)+len(d.Reviews)+len(d.Comments)+len(d.History) > 0 {
			lines, at := activityStops(d, width, m.now, since, "")
			part(title, lines, at)
		}
	}
	if detailRow(r).Group == board.Review { // between others too
		waiting = theme.Bold.Render("Still open")
	}
	told(waiting, &n.waiting)
	told(fresh, &n.fresh)
	return out, stops
}

// talkTab: comments to go through on it (c, d)
func talkTab(t int) bool { return t == tabActivity || t == tabNews }
