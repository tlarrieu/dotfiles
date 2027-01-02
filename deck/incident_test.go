package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestIncident(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	bar := func() string { return ansi.Strip(m.viewBottom()) }
	if strings.Contains(bar(), gIncident) {
		t.Errorf("none: %q", bar())
	}
	press(m, "g", "s")
	if !strings.Contains(m.note, "No incident") {
		t.Errorf("gs, none: %q", m.note)
	}
	m.note = ""

	github := board.Incident{Service: "GitHub", Parts: "Actions, webhooks", Title: "Late runs", URL: "https://a.example", Since: m.now}
	linear := board.Incident{Service: "Linear", Title: "Slow to connect", URL: "https://b.example", Since: m.now, Serious: true}
	m.status.Incidents = []board.Incident{github}
	for m.width = 200; m.width >= 24; m.width-- {
		if got := bar(); ui.Width(got) != m.width {
			t.Fatalf("%d wide: %d: %q", m.width, ui.Width(got), got)
		}
	}
	m.width = 160
	if !strings.Contains(bar(), gIncident+" GitHub "+glyphs.SepThinRight+" "+glyphs.Updated) || strings.Contains(bar(), "Actions") {
		t.Errorf("one, its service alone, in the age's block: %q", bar())
	}
	colorsOn(t, termenv.TrueColor)
	lit := func(tone string) bool {
		return strings.Contains(m.viewBottom(), theme.Tones(theme.Legible(tone, theme.Bar.Ink, theme.Bar.Mid), theme.Bar.Mid).Render(" "+gIncident+" ")+theme.Tones(theme.Bar.Ink, theme.Bar.Mid).Render("GitHub "+glyphs.SepThinRight+" "+glyphs.Updated+" "+updatedAgo(m.now.Sub(m.loadedAt))+" "))
	}
	if !lit(theme.Bar.Stale) {
		t.Errorf("not its glyph alone colored: %q", m.viewBottom())
	}
	m.status.Incidents[0].Serious = true
	if !lit(theme.Bar.Fail) {
		t.Errorf("serious: %q", m.viewBottom())
	}
	press(m, "g", "s")
	if got := s.last(s.ran); !strings.Contains(got, "browser-kiosk https://a.example") {
		t.Errorf("gs: ran %q", s.ran)
	}

	m.status.Incidents = []board.Incident{linear, github}
	if _, serious := m.incidentMark(); !strings.Contains(bar(), gIncident+" Linear, GitHub ") || !serious {
		t.Errorf("two: %q", bar())
	}
	press(m, "g", "s")
	if m.picker == nil {
		t.Fatal("two: not asked which")
	}
	press(m, "down", "enter")
	if got := s.last(s.ran); !strings.Contains(got, "https://a.example") {
		t.Errorf("second picked: ran %q", s.ran)
	}
}

// A service unanswering: told for as long, not only as it starts
func TestFailingTold(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	m.refreshing = false
	bar := func() string { return ansi.Strip(m.viewBottom()) }
	m.status.LinearStale = "gone wrong"
	m.status.Failing = map[string]time.Time{"Linear": m.now.Add(-time.Minute)}
	if strings.Contains(bar(), glyphs.Failure) {
		t.Errorf("a passing one: %q", bar())
	}
	m.status.Failing["Linear"] = m.now.Add(-25 * time.Minute)
	if !strings.Contains(bar(), glyphs.Failure+" Linear 25m ") || !strings.Contains(bar(), glyphs.Updated) {
		t.Errorf("lasting: %q", bar())
	}
	for m.width = 200; m.width >= 24; m.width-- {
		if got := bar(); ui.Width(got) != m.width {
			t.Fatalf("%d wide: %d: %q", m.width, ui.Width(got), got)
		}
	}
	press(m, "g", "s")
	if m.note != "Linear: gone wrong" {
		t.Errorf("gs: %q", m.note)
	}
	m.width, m.status = 160, board.Status{LinearOut: "not signed in"}
	if got := bar(); !strings.Contains(got, glyphs.SignedOut+" Linear ") || strings.Contains(got, glyphs.Failure) {
		t.Errorf("signed out: %q", got)
	}
	m.status.Failing = map[string]time.Time{"Sentry": m.now.Add(-25 * time.Minute)}
	if got := bar(); !strings.Contains(got, glyphs.Failure+" Sentry 25m "+glyphs.SignedOut+" Linear ") {
		t.Errorf("failing and signed out: %q", got)
	}
}
