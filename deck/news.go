package main

import (
	"slices"
	"strings"
	"time"

	"deck/board"
)

// The News tab: what's to read on a pull request, out of its Activity tab:
// what waits on me, as its row's icons count it, and what's new since I last
// marked it seen (space). In that tab's place while there's any.

// news: as details, drawn as the Activity tab's. new: some of what waits too
type news struct {
	waiting, fresh detail
	new            bool
}

func (n news) count() int {
	pushes := 0
	if len(n.fresh.History) > 0 {
		pushes = 1
	}
	return len(n.waiting.Threads) + len(n.waiting.Reviews) + len(n.waiting.Comments) + len(n.fresh.Reviews) + pushes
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
		if !t.Resolved && !t.Draft && !t.Acked && !last {
			n.waiting.Threads, n.new = append(n.waiting.Threads, t), n.new || isNew(at)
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

// newsOf: none until its details are there
func (m *model) newsOf(r *board.Row) news {
	if r == nil || !prRow(r) {
		return news{}
	}
	d := m.details[detailKey(r)]
	if d == nil {
		return news{}
	}
	return newsIn(d, m.seen[ownRow(r).Key].at, detailRow(r).Group == board.Review, m.myAuthor(r))
}

// newsUp: whether r's news shows in place of its Activity tab: by default;
// never put under me as I read the other
func (m *model) newsUp(r *board.Row) bool {
	if !prRow(r) || m.newsOf(r).count() == 0 {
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
	if p := detailRow(r); p.Group != board.Review && checksNeedMe(p) {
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
	n, since := m.newsOf(r), m.seen[ownRow(r).Key].at
	group := 0
	part := func(title string, d *detail) {
		if len(d.Threads)+len(d.Reviews)+len(d.Comments)+len(d.History) == 0 {
			return
		}
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		out = append(out, cut(" "+title, width))
		lines, at := activityStops(d, width, m.now, since, "")
		at = shifted(at, len(out))
		for i := range at {
			at[i].group += group
		}
		if len(at) > 0 {
			group = at[len(at)-1].group + 1
		}
		out, stops = append(out, lines...), append(stops, at...)
	}
	waiting := "Waiting on you"
	if detailRow(r).Group == board.Review { // between others too
		waiting = "Still open"
	}
	part(bold.Render(waiting), &n.waiting)
	part(bold.Render("New")+dim.Render(" since "+ago(since, m.now)+" · space: seen"), &n.fresh)
	return out, stops
}

// talkTab: comments to go through on it (c, C)
func talkTab(t int) bool { return t == tabActivity || t == tabNews }
