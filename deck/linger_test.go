package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/board"
)

const reviewedKey = "pr:acme/api#4120"

// reviewDone: 4120 approved from its row, then the board as its rerun leaves
// it: kept there, what's under it too (see board.Loader)
func reviewDone(t *testing.T) (*model, *stubs, func() []*board.Row) {
	t.Helper()
	m, s := demoModel(t)
	m.keep = func(pr string, on, bench bool) { s.kept = append(s.kept, fmt.Sprint(pr, " ", on, " ", bench)) }
	resize(m, 160, 50)
	pickKey(t, m, reviewedKey)
	press(m, "v", "enter", "enter")
	return m, s, func() []*board.Row {
		rows := slices.Clone(m.rows)
		i := slices.IndexFunc(rows, func(r *board.Row) bool { return r.Key == reviewedKey })
		was, now := rows[i], *rows[i]
		now.Kept, now.NeedsMe, now.Leaving = true, false, 0
		rows[i] = &now
		for j, r := range rows {
			if r.Parent == was {
				c := *r
				c.Parent = &now
				rows[j] = &c
			}
		}
		return rows
	}
}

func withoutReviewed(rows []*board.Row) []*board.Row {
	return slices.DeleteFunc(slices.Clone(rows), func(r *board.Row) bool {
		return r.Key == reviewedKey || r.Parent != nil && r.Parent.Key == reviewedKey
	})
}

// What hangs from it stays there while its timer runs
func TestLingerAttached(t *testing.T) {
	m, _, rest := reviewDone(t)
	tickFor(m, 1)
	m.setRows(rest(), m.status, true)
	m.move(0)
	tickFor(m, 10)
	i := m.visibleAt("sentry:102")
	if at := m.visibleAt(reviewedKey); i != at+1 || m.treeOver(m.visible[i]) != m.visible[at] {
		t.Errorf("at %d, its issue at %d", at, i)
	}
	wantIn(t, rowLine(m, reviewedKey), gLeaving+" 20s")
}

func tickFor(m *model, seconds int) {
	for range seconds {
		m.Update(clockMsg(m.now.Add(time.Second)))
	}
}

func rowLine(m *model, key string) string {
	i := m.visibleAt(key)
	if i < 0 {
		return ""
	}
	return m.row(m.visible[i], m.measure(), 100, false)
}

// Paused while the cursor's on it, running once away, back to where it was
func TestLinger(t *testing.T) {
	m, s, rest := reviewDone(t)
	tickFor(m, 1)
	at, sec := m.visibleAt(reviewedKey), m.sectionKey(m.selected())
	m.setRows(rest(), m.status, true)
	tickFor(m, 100)
	if m.selected().Key != reviewedKey || m.visibleAt(reviewedKey) != at || m.sectionKey(m.selected()) != sec {
		t.Fatalf("on it: gone, or moved: on %s", m.selected().Key)
	}
	wantIn(t, rowLine(m, reviewedKey), gPaused+" 30s")
	to := at - 1
	m.move(to)
	next := m.selected().Key
	if m.sectionKey(m.visible[m.visibleAt(reviewedKey)]) != sec {
		t.Error("moved off: in another section")
	}
	tickFor(m, 10)
	wantIn(t, rowLine(m, reviewedKey), gLeaving+" 20s")
	m.setRows(rest(), m.status, true) // a reload: its timer goes on
	pickKey(t, m, reviewedKey)
	tickFor(m, 60)
	wantIn(t, rowLine(m, reviewedKey), gPaused+" 20s")
	pickKey(t, m, next)
	tickFor(m, 19)
	if m.visibleAt(reviewedKey) < 0 {
		t.Fatal("gone too soon")
	}
	m.now = m.now.Add(time.Second)
	if m.runLingers() == nil {
		t.Error("time over: not reloaded")
	}
	if m.visibleAt(reviewedKey) < 0 || len(m.lingers) != 0 || !slices.Equal(s.kept, []string{"acme/api#4120 true false", "acme/api#4120 false false"}) {
		t.Errorf("time over: listed at %d, %v, %v", m.visibleAt(reviewedKey), m.lingers, s.kept)
	}
	m.setRows(rest(), m.status, true) // loaded before it was let go
	m.now = m.now.Add(5 * time.Second)
	if l := rowLine(m, reviewedKey); m.runLingers() != nil || !strings.Contains(l, gLeaving+" 1s") {
		t.Errorf("over, listed still: %q, or reloaded each second", l)
	}
	m.setRows(withoutReviewed(m.rows), m.status, true)
	if m.visibleAt(reviewedKey) >= 0 || m.selected().Key != next {
		t.Errorf("reloaded: listed at %d, on %s", m.visibleAt(reviewedKey), m.selected().Key)
	}
}

// Still listed (another of my teams asked, say): no timer; long after, it
// leaves as any other
func TestLingerListed(t *testing.T) {
	m, _, _ := reviewDone(t)
	m.setRows(m.rows, m.status, true)
	m.move(0)
	tickFor(m, 60)
	if l := rowLine(m, reviewedKey); l == "" || strings.Contains(l, gLeaving) {
		t.Errorf("listed: %q", l)
	}
	m.now = m.now.Add(lingerWait)
	m.setRows(m.rows, m.status, true)
	m.setRows(withoutReviewed(m.rows), m.status, true)
	if m.visibleAt(reviewedKey) >= 0 {
		t.Error("kept long after")
	}
	if len(m.lingers) != 0 {
		t.Errorf("not let go: %v", m.lingers)
	}
}

// The focus view keeps it too, needing me no more
func TestLingerFocusView(t *testing.T) {
	m, _, rest := reviewDone(t)
	m.mode = nextMode
	m.refilter()
	if pickKey(t, m, reviewedKey) < 0 {
		return
	}
	m.setRows(rest(), m.status, true)
	m.move(len(m.visible) - 1)
	if m.selected().Key == reviewedKey {
		m.move(0)
	}
	wantIn(t, rowLine(m, reviewedKey), gLeaving+" 30s")
	if slices.ContainsFunc(m.ranking(), func(r *board.Row) bool { return r.Key == reviewedKey }) {
		t.Error("still needs me")
	}
}

// Asleep for an hour: its time isn't over as deck wakes up
func TestLingerAsleep(t *testing.T) {
	m, _, rest := reviewDone(t)
	m.setRows(rest(), m.status, true)
	m.move(0)
	tickFor(m, 1)
	m.Update(clockMsg(m.now.Add(time.Hour)))
	if m.visibleAt(reviewedKey) < 0 {
		t.Error("gone")
	}
}

// Not sent: nothing kept
func TestLingerFailed(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, reviewedKey)
	s.replies["github_submit_review"] = "!Pushed to since"
	press(m, "v", "enter", "enter")
	if len(m.lingers) != 0 {
		t.Errorf("%v", m.lingers)
	}
}
