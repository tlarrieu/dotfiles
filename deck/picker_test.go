package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
// beside its items (its title, its filter): nothing; a right click: closed
func TestPickerClick(t *testing.T) {
	m, s := demoModel(t)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	press(m, "$", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	n := len(s.called)
	mouse(m, tea.MouseButtonLeft, screenRow(m, "assign to"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, "type to filter"))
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
	press(m, "$", "z", "a")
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
	mouse(m, tea.MouseButtonLeft, screenRow(m, gChecked+" Bob"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gUnchecked+" robo"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gUnchecked+" Invoicing"))
	mouse(m, tea.MouseButtonLeft, screenRow(m, gChecked+" Invoicing"))
	frame := ansi.Strip(m.View())
	if m.picker == nil || !strings.Contains(frame, gUnchecked+" Bob") || !strings.Contains(frame, gChecked+" robo") ||
		!strings.Contains(frame, gUnchecked+" Invoicing") {
		t.Fatalf("not toggled clicked:\n%s", frame)
	}
	press(m, "enter")
	if got := s.last(s.called); got != "github_request_reviews acme/api 4127 user:robo user:bob" {
		t.Errorf("not applied: %q", s.called)
	}
}
