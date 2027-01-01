package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A picker as wide as its widest item, as high as it opened: it filters
// in place, centered (its frame's margins even)
func TestPickerStaysPut(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	alicesTicket(t, m)
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	box := m.viewPicker(m.width)
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	if bw >= 76 {
		t.Errorf("as wide as before: %d", bw)
	}
	for _, typed := range []string{"b", "bob", "nope"} {
		for range typed {
			press(m, "backspace")
		}
		for _, k := range typed {
			press(m, string(k))
		}
		if got := m.viewPicker(m.width); lipgloss.Width(got) != bw || lipgloss.Height(got) != bh {
			t.Errorf("%q: %dx%d, opened %dx%d", typed, lipgloss.Width(got), lipgloss.Height(got), bw, bh)
		}
	}
	if !strings.Contains(ansi.Strip(m.viewPicker(m.width)), "Nothing matches “nope”") {
		t.Errorf("nothing matching: not told what:\n%s", ansi.Strip(m.viewPicker(m.width)))
	}
	// Centered, right over the bottom line, over deck (the list beside
	// it, the rows under it: still there)
	frame := screen(m)
	lines := strings.Split(frame, "\n")
	found := false
	for n, l := range lines {
		if i := strings.Index(l, glyphs.Telescope); i >= 0 { // its bar's: two spaces in
			found = true
			if left := ui.Width(l[:i]) - 2; left != m.width-left-bw && left != m.width-left-bw-1 {
				t.Errorf("not centered: %d left of %d, in %d", left, bw, m.width)
			}
			if n != len(lines)-1-lipgloss.Height(m.viewPicker(m.width))+1 { // the bar's middle line
				t.Errorf("on line %d, not right over the bottom line", n)
			}
		}
	}
	if !found || !strings.Contains(frame, "E-invoicing") || !strings.Contains(frame, "Rename the invoices index") {
		t.Errorf("not over deck:\n%s", frame)
	}
}

// As high as it opened, its skills told yet or not, listed or not
func TestPromptStaysPut(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	var skills skillsMsg
	for _, n := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight"} {
		skills = append(skills, ui.Command{Name: n, About: "the " + n})
	}
	opened := lipgloss.Height(m.viewAsk(m.width, m.listHeight())) // its skills not told yet
	m.Update(askMsg{m.ask, skills})
	if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != opened {
		t.Errorf("its skills told: %d lines, opened %d", got, opened)
	}
	// Opened there again: its skills listed at once
	press(m, "esc", "i")
	if len(m.ask.skills) != len(skills) {
		t.Errorf("opened again: %d skills at once", len(m.ask.skills))
	}
	if view := ansi.Strip(m.viewAsk(m.width, m.listHeight())); strings.Contains(view, "/one") || strings.Contains(view, "enter: send") {
		t.Errorf("listed before /, or its keys told:\n%s", view)
	}
	typed(m, "/")
	view := ansi.Strip(m.viewAsk(m.width, m.listHeight()))
	if !strings.Contains(view, "/six") || strings.Contains(view, "/seven") {
		t.Errorf("not 6 skills listed:\n%s", view)
	}
	press(m, "down", "down", "down", "down", "down", "down", "down", "down") // from none picked
	if view := ansi.Strip(m.viewAsk(m.width, m.listHeight())); !strings.Contains(view, "/eight") || strings.Contains(view, "/one") {
		t.Errorf("the one picked not in sight:\n%s", view)
	}
	press(m, "up", "up", "up", "up", "up", "up", "up", "up")
	h := lipgloss.Height(m.viewAsk(m.width, m.listHeight()))
	for _, k := range "tw" {
		press(m, string(k))
		if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != h {
			t.Errorf("typed %q: %d lines, opened %d", m.ask.Input.Value(), got, h)
		}
	}
	typed(m, "x hello")
	if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != h {
		t.Errorf("no skill listed: %d lines, opened %d", got, h)
	}
}

// A picker opened on a partial list (mine alone), the full one read
// behind: on it in place, what's checked, unchecked and typed kept
func TestPickerRefilled(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	mine := []string{"team\tinvoicing\tInvoicing\tmine", "user\tbob\tBob\tteammate\t-"}
	m.Update(reviewersMsg{row: r, org: "acme", now: []string{"user:bob"}, lines: mine, partial: true})
	if m.picker == nil {
		t.Fatal("no picker")
	}
	press(m, "tab")
	typed(m, "o")
	all := append(mine, "user\tzoe\tZoé Far\t-\t-", "team\tops\tOps\t-")
	m.Update(listMsg{kind: reviewersList, team: "acme", lines: all})
	p := m.picker
	if p == nil {
		t.Fatal("closed")
	}
	frame := screen(m)
	if p.Filter.Value() != "o" || !strings.Contains(frame, glyphs.HexagonChecked+" Invoicing") || !strings.Contains(frame, "Zoé Far") ||
		!strings.Contains(frame, "Ops") || !strings.Contains(frame, glyphs.HexagonChecked+" Bob") {
		t.Errorf("not refilled as it was (typed %q):\n%s", p.Filter.Value(), frame)
	}
}

// A confirmation, a picker about a row gone on a reload (merged, closed):
// closed, so told, y not acting on it; a prompt stays (what's typed kept)
func TestDialogsGoWithTheirRow(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = "Its CI fails"
	pickKey(t, m, "pr:acme/api#4127")
	pressMerge(m)
	if m.confirm == nil {
		t.Fatal("no confirmation")
	}
	without := func(key string) []*board.Row {
		var rows []*board.Row
		for _, r := range m.rows {
			if r.Key != key && (r.Parent == nil || r.Parent.Key != key) {
				rows = append(rows, r)
			}
		}
		return rows
	}
	all := m.rows
	m.Update(boardMsg{rows: without("pr:acme/api#4127")})
	n := len(s.called)
	press(m, "y")
	if m.confirm != nil || !strings.Contains(m.note, "gone meanwhile") || len(s.called) != n {
		t.Errorf("the confirmation kept, or acted on: %v %q %q", m.confirm != nil, m.note, s.called[n:])
	}
	m.Update(boardMsg{rows: all})
	m.openText("A comment on #4127", "", nil) // a prompt, whatever its row
	typed(m, "half typed")
	m.Update(boardMsg{rows: without("pr:acme/api#4127")})
	if m.ask == nil || m.ask.Input.Value() != "half typed" {
		t.Errorf("the prompt closed with its row")
	}
}

func TestBarMode(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 200, 40)
	pickKey(t, m, "pr:acme/api#4127")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeNormal+"  "+glyphs.SepRight) {
		t.Errorf("normal: %q", got)
	}
	press(m, "g")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeCommand+" g  "+glyphs.SepRight) || m.barModeOf() != theme.ModeCommand {
		t.Errorf("g: %q", got)
	}
	press(m, "z")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeNormal+"  ") {
		t.Errorf("gz, nothing: %q", got)
	}
	press(m, "ctrl+f")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeInsert+"  ") {
		t.Errorf("filtering: %q", got)
	}
	press(m, "esc", "esc")
	m.filtering = false
	showTab(m, tabActivity)
	m.View()
	talkIn(m)
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeLines+"  ") || !m.talkOn() { // a cursor's, as line mode's
		t.Errorf("comment mode: %q", got)
	}
}

// A ticket done but talked about since (Talk): not closed, shown without
// za to answer; done alone: closed
func TestClosedTicketTalked(t *testing.T) {
	done := &board.Row{Ticket: &board.Ticket{Type: "completed"}}
	talked := &board.Row{Ticket: &board.Ticket{Type: "completed", Talk: "c9"}}
	if !closedTicket(done) || closedTicket(talked) {
		t.Errorf("closed: %v (done), %v (talked about since)", closedTicket(done), closedTicket(talked))
	}
}
