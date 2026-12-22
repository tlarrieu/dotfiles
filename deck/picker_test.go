package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// screenRow: the line of deck's screen holding text, -1 none
func screenRow(m *model, text string) int {
	for y, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		if strings.Contains(l, text) {
			return y
		}
	}
	return -1
}

// mouse: a press of button on deck's screen, at its line y
func mouse(m *model, button tea.MouseButton, y int) {
	m.View() // (drawn as it is, as the terminal shows it)
	_, cmd := m.Update(tea.MouseMsg{X: m.width / 2, Y: y, Button: button, Action: tea.MouseActionPress})
	drain(m, cmd)
}

// An item clicked in a picker of one: picked, as enter on it; a click
// beside its items (its title, its filter, deck beside it): nothing; a right click: closed
func TestPickerClick(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	n := len(s.called)
	mouse(m, tea.MouseButtonLeft, screenRow(m, "assign to"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gTelescope))
	m.Update(tea.MouseMsg{X: 0, Y: screenRow(m, "Bob Durand"), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}) // (its row, beside it: deck's, under it)
	if m.picker == nil || len(s.called) != n {
		t.Fatalf("a click off its items: closed, or saved %q", s.called[n:])
	}
	mouse(m, tea.MouseButtonLeft, screenRow(m, "Bob Durand"))
	if m.picker != nil || s.lastOf("linear_save") != `linear_save INV-33 {"assignee":"u2"}` {
		t.Fatalf("Bob clicked: not picked %q", s.called[n:])
	}
	press(m, "a")
	mouse(m, tea.MouseButtonRight, screenRow(m, "No one"))
	if m.picker != nil {
		t.Error("a right click: not closed")
	}
}

// The wheel on a picker: its cursor moved, its items in sight following it
// (back up: they stay put, the cursor in sight)
func TestPickerWheel(t *testing.T) {
	m, s := demoModel(t)
	var members strings.Builder
	for i := range 20 {
		fmt.Fprintf(&members, "u%d\tPerson %02d\t-\n", i, i)
	}
	s.replies["linear_members"] = members.String()
	press(m, "b", "z", "a")
	pickKey(t, m, "space:INV-33")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	for range 14 {
		mouse(m, tea.MouseButtonWheelDown, screenRow(m, "assign to"))
	}
	if got := picked(m); got != "Person 13" { // (No one first)
		t.Fatalf("the wheel: on %q", got)
	}
	if screenRow(m, "Person 13") < 0 || screenRow(m, "Person 01") >= 0 {
		t.Fatalf("not scrolled with it:\n%s", ansi.Strip(m.View()))
	}
	mouse(m, tea.MouseButtonWheelUp, screenRow(m, "assign to"))
	if got := picked(m); got != "Person 12" || screenRow(m, "Person 04") < 0 || screenRow(m, "Person 13") < 0 {
		t.Errorf("wheel up: on %q, or scrolled back:\n%s", got, ansi.Strip(m.View()))
	}
}

// A multi picker clicked: each item clicked checked, unchecked (as tab), the
// picker left open; enter applying them
func TestPickerClickMulti(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_people"] = "team\tinvoicing\tInvoicing\tmine\n" +
		"user\tme1\tMe Myself\tme\t-\nuser\tbob\tBob\tteammate\t-\nuser\trobo\trobo\tteammate\tbot\n"
	s.replies["github_review_requests"] = "user:bob\n"
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	mouse(m, tea.MouseButtonLeft, screenRow(m, gHexagonChecked+" Bob"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gHexagon+" robo"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gHexagon+" Invoicing"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gHexagonChecked+" Invoicing"))
	frame := ansi.Strip(m.View())
	if m.picker == nil || !strings.Contains(frame, gHexagon+" Bob") || !strings.Contains(frame, gHexagonChecked+" robo") ||
		!strings.Contains(frame, gHexagon+" Invoicing") {
		t.Fatalf("not toggled clicked:\n%s", frame)
	}
	press(m, "enter")
	if got := s.last(s.called); got != "github_request_reviews acme/api 4127 user:robo user:bob" {
		t.Errorf("not applied: %q", s.called)
	}
}

// Its count, how many match of all, at its bar's end: only when they
// don't all fit at once (see pickerRows)
func TestPickerCount(t *testing.T) {
	m, _ := demoModel(t)
	items := func(n int) []pickItem {
		var out []pickItem
		for i := range n {
			out = append(out, pickItem{label: fmt.Sprintf("item %d", i), value: itoa(i)})
		}
		return out
	}
	m.picker = newPicker(nil, "x: pick", items(pickerRows), false, nil)
	if view := ansi.Strip(m.viewPicker(120)); strings.Contains(view, " / ") {
		t.Errorf("a count, all of them in sight:\n%s", view)
	}
	m.picker = newPicker(nil, "x: pick", items(pickerRows+2), false, nil)
	if view := ansi.Strip(m.viewPicker(120)); !strings.Contains(view, "12 / 12") {
		t.Errorf("no count:\n%s", view)
	}
	typed(m, "item 1")
	if view := ansi.Strip(m.viewPicker(120)); !strings.Contains(view, "3 / 12") { // (1, 10, 11)
		t.Errorf("not those matching:\n%s", view)
	}
}

// Its title right under the filter's bar, its items right under it; it
// dimmed whole, its bold parts bold still (colors on: faint set again
// after each), centered. Short items: pickerMin wide still
func TestPickerTitle(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	m, _ := demoModel(t)
	m.picker = newPicker(nil, bold.Render("INV-31")+": priority", []pickItem{{label: "High"}}, false, nil)
	view := m.viewPicker(120)
	lines := strings.Split(ansi.Strip(view), "\n")
	at, bar := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "INV-31: priority") {
			at = i
		}
		if strings.Contains(l, gTelescope) {
			bar = i
		}
	}
	if at < 0 || bar < 0 || at != bar+2 || !strings.Contains(lines[at+1], "High") {
		t.Fatalf("not right under the bar, over its items (title %d, bar %d):\n%s", at, bar, ansi.Strip(view))
	}
	col := func(l, text string) int { return w(l[:strings.Index(l, text)]) }
	if col(lines[at], "INV-31") != 1+(pickerMin-w("INV-31: priority"))/2 { // (past the panel's cell)
		t.Errorf("not centered:\n%s", ansi.Strip(view))
	}
	if got := w(lines[bar]); got < pickerMin {
		t.Errorf("%d wide, under pickerMin:\n%s", got, ansi.Strip(view))
	}
	got := dimmed(bold.Render("INV-31") + ": priority")
	if !strings.Contains(got, "\x1b[1m") || !strings.Contains(got, "\x1b[0m\x1b[2m: priority") || !strings.HasPrefix(got, "\x1b[2m") {
		t.Errorf("not dimmed, its bold kept: %q", got)
	}
}

// A few fixed choices: no filter (no telescope, what's typed nothing),
// its title atop; j, k moving its cursor, q closing it; a click still
// picking (its lines where they're drawn)
func TestPickerFixedChoices(t *testing.T) {
	m, _ := demoModel(t)
	var got string
	items := []pickItem{{label: "Low"}, {label: "Medium"}, {label: "High"}}
	m.picker = newPicker(nil, headed("priority on ", "INV-1"), items, false, func(c []pickItem) tea.Cmd {
		got = c[0].label
		return nil
	}).fixedChoices()
	v := ansi.Strip(m.View())
	if strings.Contains(v, gTelescope) || !strings.Contains(v, "priority on INV-1") || !strings.Contains(v, pickDigits[2].glyph+" "+gHexagon+" High") {
		t.Fatalf("a filter, no title, or not numbered:\n%s", v)
	}
	press(m, "h", "i", "j")
	if m.picker.filter.Value() != "" || m.picker.sel != 1 {
		t.Fatalf("typed %q, on %d", m.picker.filter.Value(), m.picker.sel)
	}
	press(m, "k", "j", "j", "enter")
	if got != "High" || m.picker != nil {
		t.Fatalf("picked %q", got)
	}
	for _, k := range []string{"2", "«"} { // (its digit; bépo's, unshifted)
		got = ""
		m.picker = newPicker(nil, "", items, false, func(c []pickItem) tea.Cmd { got = c[0].label; return nil }).fixedChoices()
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		if got != "Medium" || m.picker != nil {
			t.Errorf("%s: picked %q", k, got)
		}
	}
	m.picker = newPicker(nil, "", items, false, func([]pickItem) tea.Cmd { return nil }).fixedChoices()
	press(m, "q")
	if m.picker != nil {
		t.Fatal("q: still open")
	}
	m.picker = newPicker(nil, "", items, false, func(c []pickItem) tea.Cmd { got = c[0].label; return nil }).fixedChoices()
	mouse(m, tea.MouseButtonLeft, screenRow(m, "Medium"))
	if got != "Medium" {
		t.Errorf("clicked: %q", got)
	}
}

// Its last line its list's, right over the bottom line; a few fixed
// choices: a blank one under them, as over their title
func TestPickerNoBlankUnder(t *testing.T) {
	m, _ := focusModel(t, longDiff(30, 3))
	last := func() string {
		_ = m.View()
		box := strings.Split(ansi.Strip(m.viewPicker(m.width)), "\n")
		return strings.TrimSpace(box[len(box)-1])
	}
	press(m, "ctrl+t")
	if got := last(); got != "20 more below" {
		t.Errorf("its last line: %q", got)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if at := len(lines) - 2; !strings.Contains(lines[at], "20 more below") {
		t.Errorf("not right over the bottom line:\n%s", strings.Join(lines[at-3:], "\n"))
	}
	m.picker = newPicker(nil, "state", []pickItem{{label: "one"}, {label: "two"}}, false, nil).fixedChoices()
	if got := last(); got != "" {
		t.Errorf("fixed choices: %q right at the edge", got)
	}
}
