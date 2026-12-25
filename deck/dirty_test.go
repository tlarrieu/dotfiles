package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/board"
)

// The selected row's uncommitted lines, beside its branch in the bottom
// line: counted once due, gone once committed; another row's at once; none
// behind neovim, anew once it's over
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
	if s.lastOf("work_uncommitted") != "work_uncommitted "+dir || !strings.Contains(bottom(), sepRight+" +12 ~3 -5 ") {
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
	if v := bottom(); !strings.Contains(v, " +2 "+sepThin+" a note") {
		t.Errorf("a note told: %s", v)
	}
	m.note = ""
	count(`{"Files":1}`)
	if v := bottom(); !strings.Contains(v, gChangesLocal+" 1 ") {
		t.Errorf("no line changed: %s", v)
	}
	m.nvimUp, m.dirty.next = true, time.Time{}
	if m.countDirty() != nil {
		t.Error("counted behind neovim")
	}
	s.replies["work_uncommitted"] = `{"Files":0}`
	_, cmd := m.Update(nvimOver{})
	drain(m, cmd)
	if strings.ContainsAny(bottom(), "+~"+gChangesLocal) {
		t.Errorf("committed in neovim: %s", bottom())
	}

	count(`{"Files":1,"Added":2}`)
	r := m.selected()
	m.dirty.key = "another"
	if strings.ContainsAny(bottom(), "+~"+gChangesLocal) {
		t.Errorf("another row's: %s", bottom())
	}
	if m.countDirty() == nil || m.dirty.key != r.Key {
		t.Error("just selected: not counted")
	}
}

// A row's changes, as the bottom line's; an agent on them: dimmed; no lines
// told: its files
func TestRowChanges(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	r := &board.Row{Changed: 2, Lines: board.Lines{Added: 12, Removed: 5}}
	drawn := func() string { return indicators(r, false, 0, false, false, false, 0) }
	if got, want := drawn(), green.Render("+12 ")+red.Render("-5 "); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	r.Tended = true
	if got, want := drawn(), green.Faint(true).Render("+12 ")+red.Faint(true).Render("-5 "); got != want {
		t.Errorf("an agent on them: %q, want %q", got, want)
	}
	r.Lines = board.Lines{Added: 1234, Changed: 999}
	if got := ansi.Strip(drawn()); got != "+1k ~999 " {
		t.Errorf("many: %q", got)
	}
	r.Lines = board.Lines{}
	if got := ansi.Strip(drawn()); got != gChangesLocal+" 2 " {
		t.Errorf("no lines: %q", got)
	}
}

// Agents' rows: their checkouts' changes counted here, one at a time, kept
// as the board reloads, the selected row's as the bottom line's; one failing:
// as last counted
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
