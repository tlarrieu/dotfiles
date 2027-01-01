package main

import (
	"deck/archive"
	"deck/board"
	"deck/files"
	"deck/theme"
	"deck/ui"
	"os"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// b: a row archived for a time: back then too, whatever happens

// snoozeTime: value: as kept for the next time (snoozeFile)
type snoozeTime struct {
	label, value string
	at           time.Time
}

func snoozeTimes(now time.Time) []snoozeTime {
	monday := ui.DayOf(now, (int(time.Monday)-int(now.Weekday())+6)%7+1) // today one: the next
	return []snoozeTime{
		{"1 hour", "1h", now.Add(time.Hour)},
		{"3 hours", "3h", now.Add(3 * time.Hour)},
		{"Next morning", "morning", archive.Morning(now)},
		{"Next week", "week", archive.MorningOf(monday)},
	}
}

// snooze: one put away already: its time changed
func (m *model) snooze(r *board.Row) tea.Cmd {
	put := m.put(r) || m.mode == archiveMode
	if !put {
		if rows, ok := m.toPutAway(r); !ok || len(rows) == 0 {
			return nil
		}
	}
	title := headed("snooze ", r.Label(), theme.Dim.Render(" until"))
	var items []ui.PickItem
	at := map[string]time.Time{}
	for _, s := range snoozeTimes(m.now) {
		at[s.value] = s.at
		items = append(items, ui.PickItem{Label: s.label, Value: s.value, Note: wakes(m.now, s.at)})
	}
	items = append(items, ui.PickItem{Label: "Pick a date", Value: pickDate})
	key := r.Key
	until := func(choice string, at time.Time) tea.Cmd {
		i := slices.IndexFunc(m.rows, func(x *board.Row) bool { return x.Key == key }) // read again meanwhile
		if i < 0 {
			m.say("%s: listed no more", r.Label())
			return nil
		}
		m.keepSnooze(choice)
		if !put {
			return m.putAway(m.rows[i], at)
		}
		m.resnooze(m.rows[i], at)
		return nil
	}
	p := newPicker(r, title, items, false, func(chosen []ui.PickItem) tea.Cmd {
		choice := chosen[0].Value
		if choice != pickDate {
			return until(choice, at[choice])
		}
		m.picker = ui.NewCalendar(title, m.now, ui.DayOf(m.now, 1), func(day time.Time) tea.Cmd {
			return until(choice, archive.MorningOf(day))
		})
		m.picker.About = rowKey(r)
		m.picker.Cal.After = 1 // its morning may be over
		m.picker.Cal.To(ui.DayOf(m.now, 1), 1)
		return nil
	}).FixedChoices()
	p.Sel = max(slices.IndexFunc(items, func(it ui.PickItem) bool { return it.Value == m.lastSnooze() }), 0)
	m.picker = p
	return nil
}

// resnooze: r's whole group
func (m *model) resnooze(r *board.Row, until time.Time) {
	with := m.groupOf(tie(m.rows), r)
	if with == "" {
		m.say("%s: back on the list meanwhile", r.Label())
		return
	}
	for key, e := range m.archived {
		if e.With == with {
			e.Until = until
			m.archived[key] = e
		}
	}
	m.keepArchive()
	m.relist()
	m.say("%s snoozed till %s", r.Label(), wakes(m.now, until))
}

// lastSnooze: "": none yet
func (m *model) lastSnooze() string {
	if m.snoozeFile != "" { // another deck's too
		if data, err := os.ReadFile(m.snoozeFile); err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	return m.snoozed
}

func (m *model) keepSnooze(choice string) {
	m.snoozed = choice
	if m.snoozeFile != "" {
		_ = files.Write(m.snoozeFile, []byte(choice+"\n"), 0o600)
	}
}

// wakes: when a snoozed row is back
func wakes(now, at time.Time) string {
	clock := at.Format("15:04")
	switch n := ui.DaysTo(now, at); {
	case n == 0:
		return clock
	case n == 1:
		return "tomorrow " + clock
	case n < 7: // further, its day's name would be today's
		return at.Format("Mon") + " " + clock
	}
	return at.Format("Mon 2 Jan") + " " + clock
}
