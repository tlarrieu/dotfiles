package main

import (
	"deck/ui"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func localDay(s string) time.Time {
	at, err := time.ParseInLocation("2006-01-02 15", s+" 10", time.Local)
	if err != nil {
		panic(err)
	}
	return at
}

func calendarModel(t *testing.T) (*model, *string) {
	m, _ := demoModel(t)
	m.width, m.height = 120, 40
	picked := ""
	m.picker = ui.NewCalendar("until", localDay("2026-12-28"), localDay("2027-01-15"), func(day time.Time) tea.Cmd {
		picked = day.Format("2006-01-02")
		return nil
	})
	return m, &picked
}

func TestCalendarKeys(t *testing.T) {
	for keys, want := range map[string]string{
		"":              "Fri 15 Jan",
		"l":             "Mon 18 Jan", // over the weekend
		"l h":           "Fri 15 Jan",
		"j":             "Fri 22 Jan",
		"k k":           "Fri 1 Jan",
		"k k k":         "Fri 1 Jan", // the week before: past
		"H":             "Mon 28 Dec",
		"k k h h h h h": "Mon 28 Dec",
		"L":             "Mon 15 Feb",
		"j j L":         "Fri 26 Feb", // 29 Jan: the 28th, a Sunday
		"L L t":         "Mon 28 Dec",
		"k k h h t":     "Mon 28 Dec",
		"3 w /":         "Fri 15 Jan", // no keys
	} {
		m, _ := calendarModel(t)
		press(m, strings.Fields(keys)...)
		if got := m.picker.Cal.Day.Format("Mon 2 Jan"); got != want {
			t.Errorf("%q: %s, want %s", keys, got, want)
		}
	}
	m, picked := calendarModel(t)
	if press(m, "l", "enter"); *picked != "2027-01-18" || m.picker != nil {
		t.Errorf("picked %q", *picked)
	}
	m, picked = calendarModel(t)
	if press(m, "esc"); *picked != "" || m.picker != nil {
		t.Errorf("esc: picked %q", *picked)
	}
}

// Each day clicked where it's drawn
func TestCalendarClicked(t *testing.T) {
	m, picked := calendarModel(t)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	click := func(day string) {
		t.Helper()
		for y, l := range lines {
			if at := strings.Index(l, day); at >= 0 {
				m.Update(tea.MouseMsg{X: ui.Width(l[:at]), Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				return
			}
		}
		t.Fatalf("no %q in\n%s", day, strings.Join(lines, "\n"))
	}
	if click("23  24"); m.picker == nil {
		t.Error("a Saturday, picked")
	}
	if click("20  21  22"); *picked != "2027-01-20" || m.picker != nil {
		t.Errorf("picked %q", *picked)
	}
}

// As high whatever the month, a narrow window too
func TestCalendarDrawn(t *testing.T) {
	m, _ := calendarModel(t)
	high := strings.Count(m.viewPicker(120), "\n")
	for range 14 {
		press(m, "L")
		for _, width := range []int{120, 30} {
			box := strings.Split(m.viewPicker(width), "\n")
			if len(box)-1 != high {
				t.Fatalf("%s: %d lines, not %d", m.picker.Cal.Day, len(box), high+1)
			}
			for _, l := range box {
				if ui.Width(l) != ui.Width(box[0]) {
					t.Fatalf("at %d: %q", width, ansi.Strip(l))
				}
			}
		}
	}
}
