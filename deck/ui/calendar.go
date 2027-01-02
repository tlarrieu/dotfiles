package ui

import (
	"deck/theme"
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// calendar: a picker of a working day, from today on: a month, a cursor on a
// day. h j k l, H L (a month), t (today) move it.
type calendar struct {
	now   time.Time
	Day   time.Time // the cursor's, at midnight
	pick  func(day time.Time) tea.Cmd
	None  func() tea.Cmd // backspace: no day; nil: one it is
	After int            // the first day to pick, days from today
	// Where the days were drawn last, in the box: the first one's line and
	// column
	top, left int
}

func NewCalendar(title string, now, day time.Time, pick func(time.Time) tea.Cmd) *Picker {
	p := NewPicker(title, nil, false, nil)
	p.Cal = &calendar{now: now, pick: pick}
	p.Cal.To(day, -1)
	return p
}

func DayOf(t time.Time, days int) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+days, 0, 0, 0, 0, t.Location())
}

func weekend(day time.Time) bool {
	return day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
}

// DaysTo: rounded, a day the clocks change being 23 or 25 hours
func DaysTo(from, to time.Time) int {
	return int(math.Round(DayOf(to, 0).Sub(DayOf(from, 0)).Hours() / 24))
}

func (c *calendar) pickable(day time.Time) bool {
	return !weekend(day) && DaysTo(c.now, day) >= c.After
}

// To: day, a weekend's stepped over by dir (1, -1); the first one, before it
func (c *calendar) To(day time.Time, dir int) {
	day = DayOf(day, 0)
	for weekend(day) {
		day = DayOf(day, dir)
	}
	if DaysTo(c.now, day) < c.After {
		for day = DayOf(c.now, c.After); weekend(day); {
			day = DayOf(day, 1)
		}
	}
	c.Day = day
}

func (c *calendar) month(by int) {
	first := time.Date(c.Day.Year(), c.Day.Month()+time.Month(by), 1, 0, 0, 0, 0, c.Day.Location())
	last := first.AddDate(0, 1, -1).Day()
	day := DayOf(first, min(c.Day.Day(), last)-1)
	dir := -1
	if day.Day() <= 2 { // back would be the month before
		dir = 1
	}
	c.To(day, dir)
}

// first: the grid's first day, a Monday
func (c *calendar) first() time.Time {
	first := time.Date(c.Day.Year(), c.Day.Month(), 1, 0, 0, 0, 0, c.Day.Location())
	return DayOf(first, -(int(first.Weekday())+6)%7)
}

func (c *calendar) key(msg tea.KeyMsg) Outcome {
	switch msg.String() {
	case "esc", "q":
		return Outcome{Closed: true}
	case "enter":
		return c.pickDay(c.Day)
	case "backspace":
		if c.None != nil {
			return Outcome{Closed: true, Do: c.None}
		}
	case "left", "h":
		c.To(DayOf(c.Day, -1), -1)
	case "right", "l":
		c.To(DayOf(c.Day, 1), 1)
	case "up", "k", "ctrl+p":
		if day := DayOf(c.Day, -7); c.pickable(day) {
			c.Day = day
		}
	case "down", "j", "ctrl+n":
		c.To(DayOf(c.Day, 7), 1)
	case "pgup", "H":
		c.month(-1)
	case "pgdown", "L":
		c.month(1)
	case "t":
		c.To(c.now, 1)
	}
	return Outcome{}
}

func (c *calendar) pickDay(day time.Time) Outcome {
	return Outcome{Closed: true, Do: func() tea.Cmd { return c.pick(day) }}
}

func inDays(n int) string {
	switch n {
	case 0:
		return "today"
	case 1:
		return "tomorrow"
	}
	if n%7 == 0 {
		return "in " + Plural(n/7, "week")
	}
	return fmt.Sprintf("in %d days", n)
}

const calendarCell = 4

func (p *Picker) viewCalendar(width int) string {
	c := p.Cal
	inner := max(min(PickerMin, width-8), 1)
	center := func(s string) string { return strings.Repeat(" ", max((inner-Width(s))/2, 0)) + s }
	margin := strings.Repeat(" ", max((inner-7*calendarCell)/2, 0))
	lines := []string{"", center(p.Title), "", center(theme.Bold.Render(c.Day.Format("January 2006"))),
		margin + theme.Dim.Render(" Mo  Tu  We  Th  Fr  Sa  Su ")}
	c.top, c.left = len(lines), 1+Width(margin) // past the box's margin
	day := c.first()
	for range 6 { // whatever the month: it stays put
		line := margin
		for range 7 {
			cell := fmt.Sprintf(" %2d ", day.Day())
			switch {
			case DaysTo(c.Day, day) == 0:
				cell = theme.Band.Render(cell)
			case !c.pickable(day):
				cell = theme.Dim.Render(cell)
			case DaysTo(c.now, day) == 0:
				cell = theme.Accent.Render(cell)
			case day.Month() != c.Day.Month():
				cell = theme.Muted.Render(cell)
			}
			line += cell
			day = DayOf(day, 1)
		}
		lines = append(lines, line)
	}
	keys := [][2]string{{"h/l", "day"}, {"j/k", "week"}, {"H/L", "month"}, {"t", "today"}}
	if c.None != nil {
		keys = append(keys, [2]string{"⌫", "none"})
	}
	told := c.Day.Format("Mon 2 Jan") + theme.Dim.Render(" · "+inDays(DaysTo(c.now, c.Day)))
	lines = append(lines, "", center(told), "", center(KeyHints(keys, inner)), "")
	var out []string
	for _, l := range lines {
		out = append(out, Shade(Pad(" "+Cut(l, inner), inner+2), inner+2, theme.Prompt))
	}
	return strings.Join(out, "\n")
}

// click: at x, y in the box: picks the day there
func (c *calendar) click(x, y int) Outcome {
	x, y = x-c.left, y-c.top
	if x < 0 || y < 0 || x >= 7*calendarCell || y >= 6 {
		return Outcome{}
	}
	day := DayOf(c.first(), 7*y+x/calendarCell)
	if !c.pickable(day) {
		return Outcome{}
	}
	return c.pickDay(day)
}

// Friday: this week's, today maybe; a weekend's: the next one
func Friday(now time.Time) time.Time {
	return DayOf(now, (int(time.Friday)-int(now.Weekday())+7)%7)
}
