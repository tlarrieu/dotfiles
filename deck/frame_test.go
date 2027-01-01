package main

import (
	"deck/agentd/wire"
	"deck/board"
	"deck/theme"
	"deck/transcript"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// noTones: as without the theme's colors for the rows
func noTones(t *testing.T) {
	t.Helper()
	tones := theme.GlowTones
	theme.GlowTones = nil
	t.Cleanup(func() { theme.GlowTones = tones })
}

// glowing: a live agent at work, its Thinking label glowing in color
func glowingModel(t *testing.T) *model {
	t.Helper()
	lipgloss.SetColorProfile(termenv.TrueColor)
	noTones(t) // rows don't pulse: the label alone
	from, to := theme.GlowFrom, theme.GlowTo
	theme.GlowFrom, theme.GlowTo = "#101010", "#4060ff"
	t.Cleanup(func() { theme.GlowFrom, theme.GlowTo = from, to; lipgloss.SetColorProfile(termenv.Ascii) })
	m, _, l := liveModel(t)
	for range 40 {
		m.logs["1"].entries = append(m.logs["1"].entries, transcript.Entry{Kind: transcript.Text, Text: "So it goes"})
	}
	events(m, l, wire.Event{Kind: wire.State, State: "running"})
	m.selected().Agent = "running"
	if !m.glowing() {
		t.Fatal("not glowing")
	}
	return m
}

// When only the glow changes, on its own, the last frame is reused, with its
// label and its rows in their colors now, the details not drawn again.
func TestFrameReused(t *testing.T) {
	unread := transcriptMsg{session: "1", size: -1}
	for name, set := range map[string]func(m *model){
		"at its end":  func(*model) {},
		"scrolled up": func(m *model) { m.detailUp(); m.detailUp() },
		"help":        func(m *model) { press(m, "g", "?") },
		"a picker":    func(m *model) { press(m, "p") },
		"a note":      func(m *model) { m.say("something") },
		"a ticket's":  func(m *model) { m.visible[0].Blink = true; theme.GlowTones = map[string]string{"": "#ffffff"} },
		"a picker over it": func(m *model) {
			m.visible[0].Blink = true
			theme.GlowTones = map[string]string{"": "#ffffff"}
			press(m, "p")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := glowingModel(t)
			set(m)
			m.Update(noteMsg{"x", false})
			m.View()
			reused := 0
			at := time.Now().Truncate(theme.GlowPeriod) // at the glow's peak, two frames may look the same
			for i := range 20 {
				at = at.Add(83 * time.Millisecond)
				for _, msg := range []any{glowMsg(at), pollMsg{}, unread} {
					before := m.View()
					m.Update(msg)
					m.tabSpots = nil // the details drawn: noted again
					got := m.View()
					was := m.tabSpots == nil
					if whole := m.View(); got != whole {
						t.Fatalf("%d, %T: not as drawn whole\n%q\nwant\n%q", i, msg, got, whole)
					}
					if was {
						reused++
					}
					if _, glow := msg.(glowMsg); glow && (name == "at its end" || name == "a ticket's") && i == 3 && got == before {
						t.Error("its label not glowing")
					}
				}
			}
			if name == "at its end" && reused != 60 {
				t.Errorf("%d reused", reused)
			}
			if name == "a ticket's" && reused != 60 {
				t.Errorf("its row: %d reused", reused)
			}
		})
	}
}

func TestFrameDrawn(t *testing.T) {
	quiet := func(m *model, msg any) bool { m.Update(msg); return m.reuse }
	unread := transcriptMsg{session: "1", size: -1}
	m := glowingModel(t)
	m.View()
	if !quiet(m, unread) {
		t.Fatal("nothing read: drawn")
	}
	m.View()
	m.Update(noteMsg{"told", false})
	if quiet(m, pollMsg{}) {
		t.Error("a note since, never drawn")
	}
	m.View()
	crew := unread
	crew.crew = transcript.Crew{Subagents: []transcript.Subagent{{ID: "a", About: "look around"}}}
	if quiet(m, crew) {
		t.Error("its subagent's not drawn")
	}
	m.View()
	if !quiet(m, crew) {
		t.Error("the same subagent: drawn")
	}
	m.View()
	if m.live = nil; quiet(m, transcriptMsg{session: "1", size: -1, crew: crew.crew, request: &agentRequest{ID: "q"}}) {
		t.Error("what it asks not drawn")
	}
	m.View()
	if quiet(m, transcriptMsg{session: "1", size: 12}) || quiet(m, clockMsg(time.Now())) || quiet(m, boardMsg{rows: []*board.Row{}}) {
		t.Error("something new: not drawn")
	}
}

// Rows glowing drawn again alone, as the whole list would; none for a poll
func TestRowsRelit(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	tones, from, to := theme.GlowTones, theme.GlowFrom, theme.GlowTo
	theme.GlowTones, theme.GlowFrom, theme.GlowTo = map[string]string{"": "#ffffff"}, "#101010", "#4060ff"
	t.Cleanup(func() { theme.GlowTones, theme.GlowFrom, theme.GlowTo = tones, from, to })
	m, _ := demoModel(t)
	for _, height := range []int{36, 9} { // scrolled, a header stuck on top
		resize(m, 170, height)
		for range len(m.visible) {
			press(m, "j")
			m.View()
			drawn := 0
			for i, draw := range m.glowRows {
				m.glowRows[i] = func() string { drawn++; return draw() }
			}
			rows := len(m.glowRows)
			m.Update(pollMsg{})
			if m.View(); drawn != 0 {
				t.Fatalf("a poll: %d rows drawn", drawn)
			}
			m.Update(glowMsg(m.now.Add(700 * time.Millisecond)))
			got := m.View()
			if drawn != rows {
				t.Errorf("%d rows drawn, of %d glowing", drawn, rows)
			}
			if whole := m.View(); got != whole {
				t.Fatalf("on %s: not as drawn whole", m.selected().Key)
			}
		}
	}
}
