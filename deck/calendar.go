package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// calendar: a picker of a working day, from today on: a month, a cursor on a
// day. h j k l, H L (a month), t (this Friday) move it.
type calendar struct {
	now   time.Time
	day   time.Time // the cursor's, at midnight
	pick  func(day time.Time) tea.Cmd
	after int // the first day to pick, days from today
	// Where the days were drawn last, in the box: the first one's line and
	// column
	top, left int
}

func newCalendar(title string, now, day time.Time, pick func(time.Time) tea.Cmd) *picker {
	p := newPicker(nil, title, nil, false, nil)
	p.cal = &calendar{now: now, pick: pick}
	p.cal.to(day, -1)
	return p
}

func dayOf(t time.Time, days int) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+days, 0, 0, 0, 0, t.Location())
}

func weekend(day time.Time) bool {
	return day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
}

// daysTo: rounded, a day the clocks change being 23 or 25 hours
func daysTo(from, to time.Time) int {
	return int(math.Round(dayOf(to, 0).Sub(dayOf(from, 0)).Hours() / 24))
}

func (c *calendar) pickable(day time.Time) bool {
	return !weekend(day) && daysTo(c.now, day) >= c.after
}

// to: day, a weekend's stepped over by dir (1, -1); the first one, before it
func (c *calendar) to(day time.Time, dir int) {
	day = dayOf(day, 0)
	for weekend(day) {
		day = dayOf(day, dir)
	}
	if daysTo(c.now, day) < c.after {
		for day = dayOf(c.now, c.after); weekend(day); {
			day = dayOf(day, 1)
		}
	}
	c.day = day
}

func (c *calendar) month(by int) {
	first := time.Date(c.day.Year(), c.day.Month()+time.Month(by), 1, 0, 0, 0, 0, c.day.Location())
	last := first.AddDate(0, 1, -1).Day()
	day := dayOf(first, min(c.day.Day(), last)-1)
	dir := -1
	if day.Day() <= 2 { // back would be the month before
		dir = 1
	}
	c.to(day, dir)
}

// first: the grid's first day, a Monday
func (c *calendar) first() time.Time {
	first := time.Date(c.day.Year(), c.day.Month(), 1, 0, 0, 0, 0, c.day.Location())
	return dayOf(first, -(int(first.Weekday())+6)%7)
}

func (m *model) calendarKey(msg tea.KeyMsg) tea.Cmd {
	c := m.picker.cal
	switch msg.String() {
	case "esc", "q":
		m.picker = nil
		return nil
	case "enter":
		m.picker = nil
		return c.pick(c.day)
	case "left", "h":
		c.to(dayOf(c.day, -1), -1)
	case "right", "l":
		c.to(dayOf(c.day, 1), 1)
	case "up", "k", "ctrl+p":
		if day := dayOf(c.day, -7); c.pickable(day) {
			c.day = day
		}
	case "down", "j", "ctrl+n":
		c.to(dayOf(c.day, 7), 1)
	case "pgup", "H":
		c.month(-1)
	case "pgdown", "L":
		c.month(1)
	case "t":
		c.to(friday(c.now), 1)
	}
	return nil
}

func inDays(n int) string {
	switch n {
	case 0:
		return "today"
	case 1:
		return "tomorrow"
	}
	if n%7 == 0 {
		return "in " + plural(n/7, "week")
	}
	return fmt.Sprintf("in %d days", n)
}

const calendarCell = 4

func (m *model) viewCalendar(width int) string {
	p := m.picker
	c := p.cal
	inner := max(min(pickerMin, width-8), 1)
	center := func(s string) string { return strings.Repeat(" ", max((inner-w(s))/2, 0)) + s }
	margin := strings.Repeat(" ", max((inner-7*calendarCell)/2, 0))
	lines := []string{"", center(p.title), "", center(bold.Render(c.day.Format("January 2006"))),
		margin + dim.Render(" Mo  Tu  We  Th  Fr  Sa  Su ")}
	c.top, c.left = len(lines), 1+w(margin) // past the box's margin
	day := c.first()
	for range 6 { // whatever the month: it stays put
		line := margin
		for range 7 {
			cell := fmt.Sprintf(" %2d ", day.Day())
			switch {
			case daysTo(c.day, day) == 0:
				cell = band.Render(cell)
			case !c.pickable(day):
				cell = dim.Render(cell)
			case daysTo(c.now, day) == 0:
				cell = accent.Render(cell)
			case day.Month() != c.day.Month():
				cell = muted.Render(cell)
			}
			line += cell
			day = dayOf(day, 1)
		}
		lines = append(lines, line)
	}
	told := c.day.Format("Mon 2 Jan") + dim.Render(" · "+inDays(daysTo(c.now, c.day)))
	lines = append(lines, "", center(told), "", center(keyHints([][2]string{{"h/l", "day"}, {"j/k", "week"}, {"H/L", "month"}, {"t", "this Friday"}}, inner)), "")
	var out []string
	for _, l := range lines {
		out = append(out, shade(pad(" "+cut(l, inner), inner+2), inner+2, prompt))
	}
	return strings.Join(out, "\n")
}

// calendarClick: at x, y in the box: picks the day there
func (m *model) calendarClick(x, y int) tea.Cmd {
	c := m.picker.cal
	x, y = x-c.left, y-c.top
	if x < 0 || y < 0 || x >= 7*calendarCell || y >= 6 {
		return nil
	}
	day := dayOf(c.first(), 7*y+x/calendarCell)
	if !c.pickable(day) {
		return nil
	}
	m.picker = nil
	return c.pick(day)
}
