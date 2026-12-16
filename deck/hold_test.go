package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// heldRows: n rows, all blocked (the focus view lists them all), their
// titles row0, row1...
func heldRows(n int, level func(i int) board.Level) []*board.Row {
	var rows []*board.Row
	for i := range n {
		r := &board.Row{Key: fmt.Sprintf("k%d", i), Group: board.Mine, Title: fmt.Sprintf("row%d", i)}
		r.SetLevel(level(i))
		rows = append(rows, r)
	}
	return rows
}

func blocked(int) board.Level { return board.Blocked }

func keys(m *model) []string {
	var out []string
	for _, r := range m.visible {
		out = append(out, r.Key)
	}
	return out
}

// The focus view: the row selected, prompted (needing me no longer), then
// done, stays where it was, under its level, faded, the cursor on it; moved
// off: under Done (needing me, done), the cursor on the row moved to
func TestHeldPrompted(t *testing.T) {
	m := newModel(heldRows(4, blocked), board.Status{}, "")
	m.mode = nextMode
	m.refilter()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.move(1)
	before := strings.Join(keys(m), " ")
	for _, l := range []board.Level{board.None, board.Done} {
		m.setRows(heldRows(4, func(i int) board.Level {
			if i == 1 {
				return l
			}
			return board.Blocked
		}), board.Status{}, false)
		if got := strings.Join(keys(m), " "); got != before || m.cursor != 1 {
			t.Fatalf("%s: listed %s, on %d; want %s, on 1", l, got, m.cursor, before)
		}
		if m.sectionKey(m.selected()) != levelFaces[board.Blocked].word || m.held == nil || !m.held.stray {
			t.Errorf("%s: in %q, held %+v", l, m.sectionKey(m.selected()), m.held)
		}
		m.View()
	}
	press(m, "j")
	if got := strings.Join(keys(m), " "); got != "k0 k2 k3 k1" || m.selected().Key != "k2" {
		t.Errorf("moved off: listed %s, on %s", got, m.selected().Key)
	}
}

// The stages' view: a row moving to another stage (but the Outbox) stays
// in its own till I move off it
func TestHeldStage(t *testing.T) {
	rows := func(g board.Group) []*board.Row {
		rs := heldRows(3, blocked)
		rs[1].Group = g
		return rs
	}
	m := newModel(rows(board.Mine), board.Status{}, "")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.move(1)
	m.setRows(rows(board.Iterate), board.Status{}, false)
	if m.selected().Key != "k1" || m.sectionKey(m.selected()) != groupNames[board.Mine] {
		t.Fatalf("on %s, in %q", m.selected().Key, m.sectionKey(m.selected()))
	}
	m.move(2)
	if m.selected().Key != "k2" || m.sectionKey(m.rows[1]) != groupNames[board.Iterate] {
		t.Errorf("moved off: on %s, k1 in %q", m.selected().Key, m.sectionKey(m.rows[1]))
	}
}

// The stages' view: the row selected moving to the Outbox (merged, say):
// there at once, its checkout with it, the cursor on its line, on the row
// after (I go on down the list); the next one shipped too: the same
func TestShippedNotHeld(t *testing.T) {
	rows := func(shipped ...int) []*board.Row {
		rs := heldRows(4, blocked)
		for _, i := range shipped {
			rs[i].Group = board.Shipping
		}
		kid := &board.Row{Key: "kid", Group: rs[1].Group, Title: "its checkout", Child: true, Parent: rs[1]}
		return append(rs[:2], append([]*board.Row{kid}, rs[2:]...)...)
	}
	m := newModel(rows(), board.Status{}, "")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.move(1)
	m.setRows(rows(1), board.Status{}, false)
	if got := strings.Join(keys(m), " "); got != "k0 k2 k3 k1 kid" || m.selected().Key != "k2" || m.held != nil {
		t.Fatalf("listed %s, on %s, held %+v", got, m.selected().Key, m.held)
	}
	if v := ansi.Strip(m.View()); strings.Index(v, "Outbox") > strings.Index(v, "row1") {
		t.Errorf("not in the Outbox:\n%s", v)
	}
	m.setRows(rows(1, 2), board.Status{}, false)
	if got := strings.Join(keys(m), " "); got != "k0 k3 k1 kid k2" || m.selected().Key != "k3" {
		t.Errorf("the next one shipped: listed %s, on %s", got, m.selected().Key)
	}
}

// Rows gone above the selected one: it stays on its line on screen
func TestHeldLine(t *testing.T) {
	m := newModel(heldRows(40, blocked), board.Status{}, "")
	m.mode = nextMode
	m.refilter()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m.move(30)
	line := func() int {
		for i, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(l, "row30") {
				return i
			}
		}
		return -1
	}
	at := line()
	if at < 0 {
		t.Fatal("row30 not shown")
	}
	m.setRows(heldRows(40, blocked)[5:], board.Status{}, false)
	if got := line(); got != at {
		t.Errorf("row30 on line %d, was on %d", got, at)
	}
}

// The stages' view: a row moving to another stage held in its own, the
// rows under it with it (its checkout, there with it), faded too
func TestHeldWithChildren(t *testing.T) {
	rows := func(g board.Group) []*board.Row {
		rs := heldRows(3, blocked)
		rs[1].Group = g
		kid := &board.Row{Key: "kid", Group: g, Title: "its checkout", Child: true, Parent: rs[1]}
		return append(rs[:2], append([]*board.Row{kid}, rs[2:]...)...)
	}
	m := newModel(rows(board.Mine), board.Status{}, "")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.move(1)
	m.setRows(rows(board.Iterate), board.Status{}, false)
	if got := strings.Join(keys(m), " "); got != "k0 k1 kid k2" {
		t.Fatalf("listed %s", got)
	}
	kid := m.visible[2]
	if m.sectionKey(kid) != groupNames[board.Mine] || !m.underHeld(kid) {
		t.Errorf("its checkout in %q", m.sectionKey(kid))
	}
	if v := ansi.Strip(m.View()); strings.Index(v, "its checkout") < strings.Index(v, "row1") || strings.Contains(v, "Audit") {
		t.Errorf("not under it, in its stage:\n%s", v)
	}
	m.move(3)
	if m.sectionKey(m.rows[1]) != groupNames[board.Iterate] || m.underHeld(kid) {
		t.Error("moved off: still held")
	}
}
