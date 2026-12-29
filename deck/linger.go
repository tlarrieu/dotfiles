package main

import (
	"slices"
	"time"

	"deck/board"
)

// A review sent, its pull request leaves the queue: its row kept a while, a
// timer on it, that only runs with the cursor away

const lingerFor = 30 * time.Second

// lingerWait: how long after the review its row may still leave: GitHub's
// search lags behind, listing it for a refresh or more
const lingerWait = 10 * time.Minute

type linger struct {
	at    time.Time
	bench bool
}

func (m *model) linger(key string) {
	i := slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == key })
	if i < 0 || m.rows[i].Group != board.Review { // peeked at, or mine: not leaving
		return
	}
	r := m.rows[i]
	if m.lingers == nil {
		m.lingers = map[string]linger{}
	}
	m.lingers[key] = linger{m.now, sectionOf(r) == board.Mine}
	if r.Leaving > 0 { // reviewed again
		r.Leaving = lingerFor
	}
}

// withLingers: rows, and those just reviewed no longer among them, each
// after the one it followed
func (m *model) withLingers(rows []*board.Row) []*board.Row {
	if len(m.lingers) == 0 {
		return rows
	}
	at := map[string]bool{}
	for _, r := range rows {
		at[r.Key] = true
	}
	rows = slices.Clone(rows)
	prev, left := "", map[string]bool{}
	for _, r := range m.rows {
		l, ok := m.lingers[r.Key]
		if ok && !at[r.Key] {
			i := slices.IndexFunc(rows, func(x *board.Row) bool { return x.Key == prev }) + 1
			for i > 0 && i < len(rows) && rows[i].Child {
				i++
			}
			rows = slices.Insert(rows, i, leaving(r, l))
			at[r.Key], left[r.Key] = true, true
		}
		if at[r.Key] {
			prev = r.Key
		}
	}
	for key, l := range m.lingers {
		if !left[key] && (!at[key] || m.now.Sub(l.at) > lingerWait) {
			delete(m.lingers, key)
		}
	}
	return rows
}

// leaving: on its own: the rows it was tied to are of the board before, and
// its agent, if any, has a row of its own now
func leaving(r *board.Row, l linger) *board.Row {
	c := *r
	c.Child, c.Shares = false, false
	c.Parent, c.Joined, c.Twin, c.Lead, c.On = nil, nil, nil, nil, nil
	c.Agent, c.Session = "", ""
	c.Drafts, c.Tint = 0, ""
	c.NeedsMe, c.Faded = false, true
	c.Bench = l.bench
	if c.Leaving == 0 {
		c.Leaving = lingerFor
	}
	return &c
}

func (m *model) cursorOn(r *board.Row) bool {
	return m.cursor >= 0 && m.cursor < len(m.visible) && m.visible[m.cursor].Key == r.Key
}

// runLingers: each second
func (m *model) runLingers() {
	since := min(m.now.Sub(m.lingeredAt), 2*time.Second) // the laptop asleep meanwhile: not counted
	m.lingeredAt = m.now
	over := map[*board.Row]bool{}
	for _, r := range m.rows {
		if r.Leaving == 0 || m.cursorOn(r) {
			continue
		}
		if r.Leaving -= since; r.Leaving <= 0 {
			over[r] = true
			delete(m.lingers, r.Key)
		}
	}
	if len(over) > 0 {
		m.rows = slices.DeleteFunc(slices.Clone(m.rows), func(r *board.Row) bool { return over[r] })
		m.relist()
	}
}

func timeLeft(d time.Duration) string {
	return itoa(int((d+time.Second-1)/time.Second)) + "s"
}
