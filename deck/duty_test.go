package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/settings"
	"deck/ui"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// dutyModel: the demo, its settings written for real, reloaded: the status
// they tell
func dutyModel(t *testing.T, conf string) *model {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.MkdirAll(filepath.Join(dir, "deck"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "deck", "settings.json"), []byte(conf), 0o600)
	m, _ := demoModel(t)
	m.width, m.height = 200, 40
	sh := m.sh
	m.sh = func(fn string, args ...string) (string, error) {
		if fn == "deck_set_setting" {
			return "", settings.Set(args[0], json.RawMessage(args[1]))
		}
		return sh(fn, args...)
	}
	m.reload = func() tea.Msg {
		d := settings.Load().OnDuty(time.Now())
		return boardMsg{m.rows, board.Status{Spaces: board.OrderSpaces(m.status.Spaces, nil, d.Projects, nil), Duty: d}}
	}
	return m
}

func TestDutyToggled(t *testing.T) {
	m := dutyModel(t, `{"linear": {}}`)
	last := m.status.Spaces[len(m.status.Spaces)-1].Name
	press(m, "g", "d") // none marked: which, first
	if m.picker == nil || !m.picker.Multi {
		t.Fatal("no projects to pick")
	}
	for i := range m.picker.Items {
		m.picker.Items[i].Checked = m.picker.Items[i].Label == last
	}
	press(m, "enter")
	if m.picker == nil || len(m.picker.Items) < 4 || m.status.Duty.On() {
		t.Fatalf("not asked until when: %+v", m.picker)
	}
	for i, it := range m.picker.Items {
		if it.Value == pickDate {
			press(m, itoa(i+1))
		}
	}
	if m.picker == nil || m.picker.Cal == nil {
		t.Fatal("no calendar")
	}
	press(m, "j", "enter")
	if d := m.status.Duty; !d.On() || d.Projects[0] != last || ui.DaysTo(m.now, d.Until) < 21 || m.status.Spaces[0].Name != last {
		t.Fatalf("not on duty: %+v", d)
	}
	if got := ansi.Strip(m.viewBottom()); !strings.Contains(got, gDuty+" "+m.status.Duty.Until.Format("2 Jan")) {
		t.Errorf("bar: %q", got)
	}
	press(m, "g", "b")
	if !strings.Contains(m.View(), gDuty+" ") {
		t.Error("its glyph not in the projects' view")
	}
	press(m, "g", "d")
	if m.picker != nil || m.status.Duty.On() || strings.Contains(m.viewBottom(), gDuty) {
		t.Errorf("not off duty: %+v", m.status.Duty)
	}
	if s := settings.Load().Linear; s.DutyUntil != "" || len(s.Duty) != 1 {
		t.Errorf("kept: %+v", s)
	}
}

func TestDutyProjectsUnpicked(t *testing.T) {
	m := dutyModel(t, `{"linear": {"duty": ["Gone since", "E-invoicing"], "duty_until": "forever"}}`)
	m.Update(m.reload())
	if got := ansi.Strip(m.dutyMark()); got != gDuty {
		t.Errorf("no end: %q", got)
	}
	press(m, "g", "D")
	for i := range m.picker.Items {
		m.picker.Items[i].Checked = false
	}
	press(m, "enter")
	if s := settings.Load().Linear; strings.Join(s.Duty, ",") != "Gone since" || s.DutyUntil != "forever" {
		t.Errorf("%+v", s) // one not listed now: kept
	}
}

func TestDutyOver(t *testing.T) {
	m := dutyModel(t, `{"linear": {"duty": ["E-invoicing"], "duty_until": "2026-01-01T00:00:00Z"}}`)
	m.status.Duty = settings.Duty{Projects: []string{"E-invoicing"}, Until: m.now.Add(time.Minute)}
	if m.dutyOver() != nil {
		t.Error("over before its end")
	}
	m.now = m.now.Add(time.Minute)
	if m.dutyOver() == nil || m.status.Duty.On() || m.dutyOver() != nil {
		t.Error("not over, once, at its end")
	}
}

func TestDutyEnds(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-28": "Today Mon 28, This Friday Fri 1, Next Friday Fri 8",
		"2027-01-01": "Today Fri 1, Next Friday Fri 8",
		"2027-01-02": "Today Sat 2, This Friday Fri 8, Next Friday Fri 15",
	} {
		var got []string
		for _, e := range dutyEnds(localDay(now)) {
			got = append(got, e.label+e.at.Format(" Mon 2"))
			if e.at.Format("15:04") != "23:59" {
				t.Errorf("%s: ends at %s", e.label, e.at)
			}
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("%s: %q, want %s", now, got, want)
		}
	}
}

func TestDutyMark(t *testing.T) {
	m := dutyModel(t, `{"linear": {}}`)
	m.now = localDay("2026-12-28")
	for until, want := range map[string]string{"2026-12-28 23:59": "today", "2027-01-01 23:59": "Fri", "2027-01-01 18:00": "Fri 18:00", "2027-01-04 23:59": "4 Jan"} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", until, time.Local)
		m.status.Duty = settings.Duty{Projects: []string{"E-invoicing"}, Until: at}
		if got := m.dutyMark(); got != gDuty+" "+want {
			t.Errorf("%s: %q, want %s", until, got, want)
		}
	}
}

// On the right, a thin slant from the age, as the left's; a block of its
// own beside another color; gone first when narrow
func TestDutyBar(t *testing.T) {
	m := dutyModel(t, `{"linear": {}}`)
	m.status.Duty = settings.Duty{Projects: []string{"E-invoicing"}}
	bar := func() string { return ansi.Strip(m.viewBottom()) }
	if got := bar(); !strings.Contains(got, glyphs.SepLeft+" "+gDuty+" "+glyphs.SepThinRight+" "+glyphs.Updated) || ui.Width(got) != m.width {
		t.Errorf("with the age: %q", got)
	}
	m.now = m.loadedAt.Add(2 * staleAfter)
	if got := bar(); !strings.Contains(got, glyphs.SepLeft+" "+gDuty+" "+glyphs.SepLeft+" "+glyphs.Updated) || ui.Width(got) != m.width {
		t.Errorf("stale: %q", got)
	}
	m.now = m.loadedAt
	for m.width = 200; strings.Contains(bar(), gDuty); m.width-- {
	}
	if got := bar(); !strings.Contains(got, glyphs.Updated) || !strings.Contains(got, barRow(m.selected(), m.shortNames)) {
		t.Errorf("narrow, at %d: %q", m.width, got)
	}
}
