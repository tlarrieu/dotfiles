package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"deck/board"
)

const reviewedKey = "pr:acme/api#4120"

// reviewDone: 4120 approved from its row, then the board as its rerun leaves
// it: without it
func reviewDone(t *testing.T) (*model, *stubs, []*board.Row) {
	t.Helper()
	m, s := demoModel(t)
	resize(m, 160, 50)
	pickKey(t, m, reviewedKey)
	press(m, "v", "enter", "enter")
	rest := slices.DeleteFunc(slices.Clone(m.rows), func(r *board.Row) bool {
		return r.Key == reviewedKey || r.Parent != nil && r.Parent.Key == reviewedKey
	})
	return m, s, rest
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
	m, _, rest := reviewDone(t)
	tickFor(m, 1)
	at, sec := m.visibleAt(reviewedKey), m.sectionKey(m.selected())
	m.setRows(rest, m.status, true)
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
	m.setRows(rest, m.status, true) // a reload: its timer goes on
	pickKey(t, m, reviewedKey)
	tickFor(m, 60)
	wantIn(t, rowLine(m, reviewedKey), gPaused+" 20s")
	pickKey(t, m, next)
	tickFor(m, 19)
	if m.visibleAt(reviewedKey) < 0 {
		t.Fatal("gone too soon")
	}
	tickFor(m, 1)
	if m.visibleAt(reviewedKey) >= 0 || m.selected().Key != next || len(m.lingers) != 0 {
		t.Errorf("time over: listed at %d, on %s, %v", m.visibleAt(reviewedKey), m.selected().Key, m.lingers)
	}
	m.setRows(rest, m.status, true)
	if m.visibleAt(reviewedKey) >= 0 {
		t.Error("back")
	}
}

// Still listed (another of my teams asked, say): no timer; long after, it
// leaves as any other
func TestLingerListed(t *testing.T) {
	m, _, rest := reviewDone(t)
	m.setRows(m.rows, m.status, true)
	m.move(0)
	tickFor(m, 60)
	if l := rowLine(m, reviewedKey); l == "" || strings.Contains(l, gLeaving) {
		t.Errorf("listed: %q", l)
	}
	m.now = m.now.Add(lingerWait)
	m.setRows(m.rows, m.status, true)
	m.setRows(rest, m.status, true)
	if m.visibleAt(reviewedKey) >= 0 {
		t.Error("kept long after")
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
	m.setRows(rest, m.status, true)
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
	m.setRows(rest, m.status, true)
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
