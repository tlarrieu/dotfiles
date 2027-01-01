package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Counted once due; not while neovim runs, anew once it's over
func TestDirty(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	bottom := func() string { return ansi.Strip(m.viewBottom()) }
	count := func(files string) {
		t.Helper()
		s.replies["work_uncommitted"] = files
		m.dirty.next = time.Time{}
		cmd := m.countDirty()
		if cmd == nil || m.countDirty() != nil {
			t.Fatal("not counted, or twice at once")
		}
		m.Update(cmd())
	}
	count(`{"Files":2,"Added":12,"Changed":3,"Removed":5}`)
	if s.lastOf("work_uncommitted") != "work_uncommitted "+dir || !strings.Contains(bottom(), glyphs.SepRight+" +12 ~3 -5 ") {
		t.Errorf("ran %q: %s", s.lastOf("work_uncommitted"), bottom())
	}
	if m.countDirty() != nil {
		t.Error("counted again at once")
	}
	count("!not a git repository")
	if !strings.Contains(bottom(), " +12 ~3 -5 ") {
		t.Errorf("one count failed: not as last counted: %s", bottom())
	}
	count(`{"Files":1,"Added":2}`)
	if v := bottom(); !strings.Contains(v, " +2 ") || strings.Contains(v, "~") {
		t.Errorf("none changed: %s", v)
	}
	m.say("a note")
	if v := bottom(); !strings.Contains(v, " +2 "+glyphs.SepThin+" a note") {
		t.Errorf("a note told: %s", v)
	}
	m.note = ""
	count(`{"Files":1}`)
	if v := bottom(); !strings.Contains(v, glyphs.ChangesLocal+" 1 ") {
		t.Errorf("no line changed: %s", v)
	}
	m.nvimUp, m.dirty.next = true, time.Time{}
	if m.countDirty() != nil {
		t.Error("counted behind neovim")
	}
	s.replies["work_uncommitted"] = `{"Files":0}`
	_, cmd := m.Update(nvimOver{})
	drain(m, cmd)
	if strings.ContainsAny(bottom(), "+~"+glyphs.ChangesLocal) {
		t.Errorf("committed in neovim: %s", bottom())
	}

	count(`{"Files":1,"Added":2}`)
	r := m.selected()
	m.dirty.key = "another"
	if strings.ContainsAny(bottom(), "+~"+glyphs.ChangesLocal) {
		t.Errorf("another row's: %s", bottom())
	}
	if m.countDirty() == nil || m.dirty.key != r.Key {
		t.Error("just selected: not counted")
	}
}

// A row's changes show as the bottom line's; an agent on them dims them.
// With no lines counted, its files are counted instead.
func TestRowChanges(t *testing.T) {
	colorsOn(t, termenv.ANSI)
	r := &board.Row{Changed: 2, Lines: board.Lines{Added: 12, Removed: 5}}
	drawn := func() string { return indicators(r, false, 0, "", false, false, "", plainly, 0) }
	if got, want := drawn(), theme.Green.Render("+12 ")+theme.Red.Render("-5 "); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	r.Tended = true
	if got, want := drawn(), theme.Green.Faint(true).Render("+12 ")+theme.Red.Faint(true).Render("-5 "); got != want {
		t.Errorf("an agent on them: %q, want %q", got, want)
	}
	r.Lines = board.Lines{Added: 1234, Changed: 999}
	if got := ansi.Strip(drawn()); got != "+1k ~999 " {
		t.Errorf("many: %q", got)
	}
	r.Lines = board.Lines{}
	if got := ansi.Strip(drawn()); got != glyphs.ChangesLocal+" 2 " {
		t.Errorf("no lines: %q", got)
	}
}

// Agents' rows count their checkouts' changes, one at a time, kept across
// board reloads; a failing count keeps the last one.
func TestAgentsCounted(t *testing.T) {
	m, s, dir, agent := projectModel(t)
	m.rows = nil
	a, b := agent("a", time.Now()), agent("b", time.Now())
	ticket := &board.Row{Key: "ticket", Session: "a", Ticket: &board.Ticket{}, Dir: dir}
	m.setRows([]*board.Row{ticket, a, b}, board.Status{}, false)
	s.replies["work_uncommitted"] = `{"Files":2,"Added":12,"Changed":3}`
	cmd := m.countAgents()
	if cmd == nil || m.countAgents() != nil {
		t.Fatal("not counted, or twice at once")
	}
	_, next := m.Update(cmd())
	want := board.Lines{Added: 12, Changed: 3}
	if a.Lines != want || b.Lines != want || a.Changed != 2 || ticket.Changed != 0 {
		t.Errorf("counted: %+v, %+v, its ticket's %+v", a.Lines, b.Lines, ticket.Lines)
	}
	if next != nil && m.counting {
		t.Error("the same checkout counted again at once")
	}
	a = agent("a", time.Now())
	m.setRows([]*board.Row{a}, board.Status{}, true)
	if a.Lines != want {
		t.Errorf("reloaded: %+v", a.Lines)
	}

	recount := func(reply string) {
		t.Helper()
		s.replies["work_uncommitted"] = reply
		m.counts[dir] = dirCount{dir: dir, changes: m.counts[dir].changes}
		m.Update(m.countAgents()())
	}
	recount("!git failed")
	if a.Lines != want {
		t.Errorf("failed: %+v", a.Lines)
	}
	recount(`{"Files":0}`)
	if a.Changed != 0 || a.Lines != (board.Lines{}) {
		t.Errorf("committed: %+v", a.Lines)
	}
	recount(`{"Files":0,"Ahead":33}`)
	if a.Ahead != 33 || !strings.Contains(ansi.Strip(m.View()), glyphs.Unpushed+" 33 ") {
		t.Errorf("commits to push: %d, %s", a.Ahead, ansi.Strip(m.View()))
	}
	recount(`{"Files":0}`)
	if a.Ahead != 0 {
		t.Errorf("pushed: %d", a.Ahead)
	}
	pr := &board.Row{Key: "pr:o/r#1", Session: "a", Dir: dir, Ahead: 2}
	m.setRows([]*board.Row{pr}, board.Status{}, false)
	if pr.Ahead != 2 {
		t.Errorf("a pull request's: %d, not as local-work has it", pr.Ahead)
	}
	m.setRows([]*board.Row{a}, board.Status{}, false)
	m.nvimUp = true
	delete(m.counts, dir)
	if m.countAgents() != nil {
		t.Error("counted behind neovim")
	}
	m.nvimUp = false
	pickKey(t, m, a.Key)
	s.replies["work_uncommitted"] = `{"Files":1,"Removed":4}`
	m.dirty = dirty{}
	m.Update(m.countDirty()())
	if a.Lines.Removed != 4 || !strings.Contains(ansi.Strip(m.viewBottom()), " -4 ") {
		t.Errorf("selected: %+v, %s", a.Lines, ansi.Strip(m.viewBottom()))
	}
}

// Nothing new in a checkout no agent works in: counted less and less often, as
// before once something is
func TestCountsBackOff(t *testing.T) {
	c := dirCount{ended: time.Now(), took: 300 * time.Millisecond}
	usual := dirtyShare * c.took
	for same, want := range map[int]time.Duration{0: usual, 1: 2 * usual, 2: 4 * usual, 3: idleEvery, 40: idleEvery} {
		c.same = same
		if got := c.due(false).Sub(c.ended); got != min(want, idleEvery) {
			t.Errorf("same %d: %v, want %v", same, got, want)
		}
		if got := c.due(true).Sub(c.ended); got != usual {
			t.Errorf("an agent at work, same %d: %v", same, got)
		}
	}
	if c.took = 2 * time.Second; c.due(false).Sub(c.ended) != 90*time.Second {
		t.Error("a long count: sooner than its share")
	}

	m, s := linesModel(t, 150)
	checkedOut(t, m)
	m.selected().Agent = "idle"
	s.replies["work_uncommitted"] = `{"Files":1,"Added":2}`
	for range 4 {
		m.dirty.next = time.Time{}
		m.Update(m.countDirty()())
	}
	if m.dirty.same != 3 || time.Until(m.dirty.next) < 10*time.Second {
		t.Fatalf("same %d, next in %v", m.dirty.same, time.Until(m.dirty.next))
	}
	m.dirty.wake()
	if m.dirty.same != 0 || time.Until(m.dirty.next) > dirtyEvery {
		t.Errorf("something changed: next in %v", time.Until(m.dirty.next))
	}
	m.dirty.same, m.dirty.next = 3, time.Now().Add(time.Minute)
	m.selected().Agent = "running"
	if m.countDirty(); time.Until(m.dirty.next) > dirtyEvery {
		t.Error("an agent at work: as seldom")
	}
}
