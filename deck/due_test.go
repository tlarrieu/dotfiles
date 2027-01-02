package main

import (
	"strings"
	"testing"

	"deck/ui"
)

// D on a ticket: the calendar alone; its day saved, on its row at once; the
// same one: nothing saved; backspace: none
func TestSetDue(t *testing.T) {
	m, s := demoModel(t)
	alicesTicket(t, m)
	press(m, "D")
	wantIn(t, screen(m), "due date of INV-33", "Mo  Tu  We")
	if strings.Contains(screen(m), "⌫") {
		t.Error("none offered, none set")
	}
	today := ui.NewCalendar("", m.now, m.now, nil).Cal.Day // (a weekend's: the Monday after)
	if got := m.picker.Cal.Day; !got.Equal(today) {
		t.Errorf("opened on %v, want %v", got, today)
	}
	m.picker.Cal.To(ui.DayOf(ui.Friday(m.now), 7), 1)
	day := m.picker.Cal.Day
	press(m, "enter")
	if want := `linear_save INV-33 {"dueDate":"` + day.Format("2006-01-02") + `"}`; s.lastOf("linear_save") != want || !m.selected().Ticket.Due.Equal(day) {
		t.Fatalf("ran %q, want %q: %v", s.lastOf("linear_save"), want, m.selected().Ticket.Due)
	}
	wantIn(t, screen(m), day.Format("Jan 2"))
	n := s.times("linear_save")
	if press(m, "D", "enter"); s.times("linear_save") != n {
		t.Error("the same day, saved again")
	}
	press(m, "D")
	wantIn(t, screen(m), "t today · ⌫ none")
	press(m, "backspace")
	if s.lastOf("linear_save") != `linear_save INV-33 {"dueDate":null}` || !m.selected().Ticket.Due.IsZero() {
		t.Errorf("not unset: %q %v", s.lastOf("linear_save"), m.selected().Ticket.Due)
	}
}
