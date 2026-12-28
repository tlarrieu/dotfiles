package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/settings"
)

// gd: on duty, until when picked; on already: off
func (m *model) toggleDuty() tea.Cmd {
	s := settings.Load()
	if s.OnDuty(m.now).On() {
		m.say("Off duty")
		return m.setDuty("")
	}
	if len(s.Linear.Duty) == 0 {
		return m.pickDuty(m.askDuty)
	}
	m.askDuty()
	return nil
}

// gD. then: once some are picked (nil: nothing)
func (m *model) pickDuty(then func()) tea.Cmd {
	return m.pickSpaces("duty projects", settings.Load().Linear.Duty, func(duty []string) tea.Cmd {
		if then != nil && len(duty) > 0 {
			then()
		}
		return m.thenReload(m.saveSetting("Duty projects", ".linear.duty", duty))
	})
}

const pickDate = "date"

func (m *model) askDuty() {
	title := headed("on duty until", "")
	var items []pickItem
	for _, e := range dutyEnds(m.now) {
		items = append(items, pickItem{label: e.label, value: e.at.Format(time.RFC3339), note: e.at.Format("Mon 2 Jan")})
	}
	items = append(items, pickItem{label: "Pick a date", value: pickDate}, pickItem{label: "No end date", value: settings.Forever})
	on := func(until string) tea.Cmd {
		m.say("On duty")
		return m.setDuty(until)
	}
	m.picker = newPicker(nil, title, items, false, func(chosen []pickItem) tea.Cmd {
		if chosen[0].value != pickDate {
			return on(chosen[0].value)
		}
		// From the first Friday the list hasn't
		m.picker = newCalendar(title, m.now, dayOf(friday(m.now), 14), func(day time.Time) tea.Cmd {
			return on(endOf(day).Format(time.RFC3339))
		})
		return nil
	}).fixedChoices()
}

func (m *model) setDuty(until string) tea.Cmd {
	return m.thenReload(m.saveSetting("Duty", ".linear.duty_until", until))
}

func (m *model) thenReload(save tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		if failed := save(); failed != nil {
			return failed
		}
		return m.reload()
	}
}

type dutyEnd struct {
	label string
	at    time.Time
}

func endOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, day.Location())
}

// friday: this week's, today maybe; a weekend's: the next one
func friday(now time.Time) time.Time {
	return dayOf(now, (int(time.Friday)-int(now.Weekday())+7)%7)
}

func dutyEnds(now time.Time) []dutyEnd {
	this := friday(now)
	ends := []dutyEnd{{"Today", endOf(now)}}
	if now.Weekday() != time.Friday { // today already
		ends = append(ends, dutyEnd{"This Friday", endOf(this)})
	}
	return append(ends, dutyEnd{"Next Friday", endOf(dayOf(this, 7))})
}

// dutyOver: past its end while deck runs: the board without it at once
func (m *model) dutyOver() tea.Cmd {
	d := m.status.Duty
	if !d.On() || d.Until.IsZero() || m.now.Before(d.Until) {
		return nil
	}
	m.status.Duty = settings.Duty{} // once
	m.say("Off duty")
	return m.reload
}

func (m *model) dutyMark() string {
	d := m.status.Duty
	if !d.On() {
		return ""
	}
	if d.Until.IsZero() {
		return gDuty
	}
	day := d.Until.Format("2 Jan")
	switch n := daysTo(m.now, d.Until); {
	case n == 0:
		day = "today"
	case n < 7: // further, its day's name would be today's
		day = d.Until.Format("Mon")
	}
	if at := d.Until.Format("15:04"); at != "23:59" { // the settings' own
		day += " " + at
	}
	return gDuty + " " + day
}
