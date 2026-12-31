package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// A review sent, its pull request leaves the queue: its row kept a while, a
// timer on it, that only runs with the cursor away

const lingerFor = 30 * time.Second

// lingerWait: how long after the review its row may still leave: GitHub's
// search lags behind, listing it for a refresh or more
const lingerWait = 10 * time.Minute

// overdue: the time left of one over, still listed: none told would be listed
// for good
const overdue = time.Nanosecond

func (m *model) linger(key string) {
	i := slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == key })
	if i < 0 || m.rows[i].Group != board.Review { // peeked at, or mine: not leaving
		return
	}
	r := m.rows[i]
	if m.lingers == nil {
		m.lingers = map[string]time.Time{}
	}
	m.lingers[key] = m.now
	if m.keep != nil {
		m.keep(strings.TrimPrefix(key, "pr:"), true, sectionOf(r) == board.Mine)
	}
	if r.Leaving > 0 { // reviewed again
		r.Leaving = lingerFor
	}
}

// withLingers: the time left told on those kept in rows
func (m *model) withLingers(rows []*board.Row) []*board.Row {
	left, listed := map[string]time.Duration{}, map[string]bool{}
	for _, r := range m.rows {
		if r.Leaving > 0 {
			left[r.Key] = r.Leaving
		}
	}
	for _, r := range rows {
		if !r.Kept {
			listed[r.Key] = true
			continue
		}
		r.Leaving = cmp.Or(left[r.Key], lingerFor)
		if _, ok := m.lingers[r.Key]; !ok { // over: loaded before it was let go
			r.Leaving = overdue
		}
	}
	for key, at := range m.lingers {
		if m.now.Sub(at) > lingerWait && (listed[key] || left[key] == 0) {
			m.letGo(key)
		}
	}
	return rows
}

func (m *model) letGo(key string) {
	delete(m.lingers, key)
	if m.keep != nil {
		m.keep(strings.TrimPrefix(key, "pr:"), false, false)
	}
}

func (m *model) cursorOn(r *board.Row) bool {
	return m.cursor >= 0 && m.cursor < len(m.visible) && m.visible[m.cursor].Key == r.Key
}

// runLingers: each second. One over is there until the board reloads without
// it: what hangs from it goes back to rows of its own then, never unseen
func (m *model) runLingers() tea.Cmd {
	since := min(m.now.Sub(m.lingeredAt), 2*time.Second) // the laptop asleep meanwhile: not counted
	m.lingeredAt = m.now
	over := false
	for _, r := range m.rows {
		if _, ok := m.lingers[r.Key]; !ok || r.Leaving == 0 || m.cursorOn(r) {
			continue
		}
		if r.Leaving -= since; r.Leaving <= 0 {
			r.Leaving, over = overdue, true
			m.letGo(r.Key)
		}
	}
	if !over {
		return nil
	}
	return m.reload
}

func timeLeft(d time.Duration) string {
	return itoa(int((d+time.Second-1)/time.Second)) + "s"
}
