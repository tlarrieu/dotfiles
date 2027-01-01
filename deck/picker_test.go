package main

import (
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// screenRow: the line of deck's screen holding text, -1 none
func screenRow(m *model, text string) int {
	return lineOf(strings.Split(screen(m), "\n"), text)
}

func mouse(m *model, button tea.MouseButton, y int) {
	m.View()
	_, cmd := m.Update(tea.MouseMsg{X: m.width / 2, Y: y, Button: button, Action: tea.MouseActionPress})
	drain(m, cmd)
}

// Beside the items: nothing; a right click closes it
func TestPickerClick(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	alicesTicket(t, m)
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	n := len(s.called)
	mouse(m, tea.MouseButtonLeft, screenRow(m, "assign to"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, glyphs.Telescope))
	m.Update(tea.MouseMsg{X: 0, Y: screenRow(m, "Bob Durand"), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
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

// The wheel moves a picker's cursor, the items in sight following it;
// wheeling back up, they stay put while the cursor is in sight.
func TestPickerWheel(t *testing.T) {
	m, s := demoModel(t)
	var members strings.Builder
	for i := range 20 {
		fmt.Fprintf(&members, "u%d\tPerson %02d\t-\n", i, i)
	}
	s.replies["linear_members"] = members.String()
	alicesTicket(t, m)
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	for range 14 {
		mouse(m, tea.MouseButtonWheelDown, screenRow(m, "assign to"))
	}
	if got := picked(m); got != "Person 13" {
		t.Fatalf("the wheel: on %q", got)
	}
	if screenRow(m, "Person 13") < 0 || screenRow(m, "Person 01") >= 0 {
		t.Fatalf("not scrolled with it:\n%s", screen(m))
	}
	mouse(m, tea.MouseButtonWheelUp, screenRow(m, "assign to"))
	if got := picked(m); got != "Person 12" || screenRow(m, "Person 04") < 0 || screenRow(m, "Person 13") < 0 {
		t.Errorf("wheel up: on %q, or scrolled back:\n%s", got, screen(m))
	}
}

// A click checks or unchecks an item of a multi picker, as tab does, leaving
// it open; enter applies them.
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
	mouse(m, tea.MouseButtonLeft, screenRow(m, glyphs.HexagonChecked+" Bob"))
	wantIn(t, screen(m), "reviewers on acme/api#4127 · pick several")
	mouse(m, tea.MouseButtonLeft, screenRow(m, glyphs.Hexagon+" robo"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, glyphs.Hexagon+" Invoicing"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, glyphs.HexagonChecked+" Invoicing"))
	frame := screen(m)
	if m.picker == nil || !strings.Contains(frame, glyphs.Hexagon+" Bob") || !strings.Contains(frame, glyphs.HexagonChecked+" robo") ||
		!strings.Contains(frame, glyphs.Hexagon+" Invoicing") {
		t.Fatalf("not toggled clicked:\n%s", frame)
	}
	press(m, "enter")
	if got := s.last(s.called); got != "github_request_reviews acme/api 4127 user:robo user:bob" {
		t.Errorf("not applied: %q", s.called)
	}
}

// The count of matches out of all shows at the bar's end, only when they
// don't all fit at once.
func TestPickerCount(t *testing.T) {
	m, _ := demoModel(t)
	items := func(n int) []ui.PickItem {
		var out []ui.PickItem
		for i := range n {
			out = append(out, ui.PickItem{Label: fmt.Sprintf("item %d", i), Value: itoa(i)})
		}
		return out
	}
	m.picker = newPicker(nil, "x: pick", items(ui.PickerRows), false, nil)
	if view := ansi.Strip(m.viewPicker(120)); strings.Contains(view, "pick several") {
		t.Errorf("a single picker told as a multi one:\n%s", view)
	}
	if view := ansi.Strip(m.viewPicker(120)); strings.Contains(view, " / ") {
		t.Errorf("a count, all of them in sight:\n%s", view)
	}
	m.picker = newPicker(nil, "x: pick", items(ui.PickerRows+2), false, nil)
	if view := ansi.Strip(m.viewPicker(120)); !strings.Contains(view, "12 / 12") {
		t.Errorf("no count:\n%s", view)
	}
	typed(m, "item 1")
	if view := ansi.Strip(m.viewPicker(120)); !strings.Contains(view, "3 / 12") {
		t.Errorf("not those matching:\n%s", view)
	}
}

// Its bold parts bold still once dimmed: faint set again after each
func TestPickerTitle(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	m, _ := demoModel(t)
	m.picker = newPicker(nil, theme.Bold.Render("INV-31")+": priority", []ui.PickItem{{Label: "High"}}, false, nil)
	view := m.viewPicker(120)
	lines := strings.Split(ansi.Strip(view), "\n")
	at, bar := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "INV-31: priority") {
			at = i
		}
		if strings.Contains(l, glyphs.Telescope) {
			bar = i
		}
	}
	if at < 0 || bar < 0 || at != bar+3 || strings.TrimSpace(lines[at-1]+lines[at+1]) != "" || !strings.Contains(lines[at+2], "High") {
		t.Fatalf("not between the bar and its items, a blank line around it (title %d, bar %d):\n%s", at, bar, ansi.Strip(view))
	}
	col := func(l, text string) int { return ui.Width(l[:strings.Index(l, text)]) }
	if col(lines[at], "INV-31") != 1+(ui.PickerMin-ui.Width("INV-31: priority"))/2 {
		t.Errorf("not centered:\n%s", ansi.Strip(view))
	}
	if got := ui.Width(lines[bar]); got < ui.PickerMin {
		t.Errorf("%d wide, under pickerMin:\n%s", got, ansi.Strip(view))
	}
	m.picker.FixedChoices()
	small := strings.Split(ansi.Strip(m.viewPicker(120)), "\n")
	if strings.TrimSpace(small[0]+small[2]) != "" || !strings.Contains(small[1], "INV-31") || !strings.Contains(small[3], "High") {
		t.Errorf("no filter: no blank line around it:\n%s", strings.Join(small, "\n"))
	}
	got := ui.Dimmed(theme.Bold.Render("INV-31") + ": priority")
	if !strings.Contains(got, "\x1b[1m") || !strings.Contains(got, "\x1b[0m\x1b[2m: priority") || !strings.HasPrefix(got, "\x1b[2m") {
		t.Errorf("not dimmed, its bold kept: %q", got)
	}
}

// No filter; q closes, a click still picks
func TestPickerFixedChoices(t *testing.T) {
	m, _ := demoModel(t)
	var got string
	items := []ui.PickItem{{Label: "Low"}, {Label: "Medium"}, {Label: "High"}}
	m.picker = newPicker(nil, headed("priority on ", "INV-1"), items, false, func(c []ui.PickItem) tea.Cmd {
		got = c[0].Label
		return nil
	}).FixedChoices()
	v := screen(m)
	if strings.Contains(v, glyphs.Telescope) || !strings.Contains(v, "priority on INV-1") || !strings.Contains(v, ui.PickDigits[2].Glyph+" "+glyphs.Hexagon+" High") {
		t.Fatalf("a filter, no title, or not numbered:\n%s", v)
	}
	press(m, "h", "i", "j")
	if m.picker.Filter.Value() != "" || m.picker.Sel != 1 {
		t.Fatalf("typed %q, on %d", m.picker.Filter.Value(), m.picker.Sel)
	}
	press(m, "k", "j", "j", "enter")
	if got != "High" || m.picker != nil {
		t.Fatalf("picked %q", got)
	}
	for _, k := range []string{"2", "«"} { // its digit; bépo's, unshifted
		got = ""
		m.picker = newPicker(nil, "", items, false, func(c []ui.PickItem) tea.Cmd { got = c[0].Label; return nil }).FixedChoices()
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		if got != "Medium" || m.picker != nil {
			t.Errorf("%s: picked %q", k, got)
		}
	}
	m.picker = newPicker(nil, "", items, false, func([]ui.PickItem) tea.Cmd { return nil }).FixedChoices()
	press(m, "q")
	if m.picker != nil {
		t.Fatal("q: still open")
	}
	m.picker = newPicker(nil, "", items, false, func(c []ui.PickItem) tea.Cmd { got = c[0].Label; return nil }).FixedChoices()
	mouse(m, tea.MouseButtonLeft, screenRow(m, "Medium"))
	if got != "Medium" {
		t.Errorf("clicked: %q", got)
	}
}

// A picker's last line is its list's, right over the bottom line; with a few
// fixed choices, a blank line sits under them, as over their title.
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
	lines := strings.Split(screen(m), "\n")
	if at := len(lines) - 2; !strings.Contains(lines[at], "20 more below") {
		t.Errorf("not right over the bottom line:\n%s", strings.Join(lines[at-3:], "\n"))
	}
	m.picker = newPicker(nil, "state", []ui.PickItem{{Label: "one"}, {Label: "two"}}, false, nil).FixedChoices()
	if got := last(); got != "" {
		t.Errorf("fixed choices: %q right at the edge", got)
	}
}

// !word leaves out what has it, alone or with others; a "!" alone, nothing
func TestPickerNegativeFilter(t *testing.T) {
	p := newPicker(nil, "file", []ui.PickItem{
		{Label: "user.rb", Find: "app/models/user.rb"},
		{Label: "user_spec.rb", Find: "spec/models/user_spec.rb"},
		{Label: "bill.rb", Find: "app/models/bill.rb\nviewed"},
		{Label: "users.yml", Find: "config/users.yml", Rare: true},
	}, false, nil)
	for typed, want := range map[string]string{
		"":              "user.rb user_spec.rb bill.rb",
		"!":             "user.rb user_spec.rb bill.rb",
		"!spec":         "user.rb bill.rb", // the rare one: still to be typed for
		"!SPEC !viewed": "user.rb",
		"user !":        "user.rb user_spec.rb users.yml",
		"user !spec":    "user.rb users.yml",
		"!spec user":    "user.rb users.yml",
		"!rb":           "",
		".rb$ !_spec.":  "user.rb bill.rb",
		"!.rb$ yml":     "users.yml",
		"^app/":         "user.rb bill.rb",
		"!^app/":        "user_spec.rb",
	} {
		p.Filter.SetValue(typed)
		var got []string
		for _, i := range p.Shown() {
			got = append(got, p.Items[i].Label)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
}
