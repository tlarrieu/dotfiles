package main

import (
	"reflect"
	"slices"
	"strings"

	"deck/board"
)

// Bubble Tea asks for a frame after each message. Most of those coming on
// their own, an agent at work, change nothing in it (its transcript looked
// at, three times a second) or a label's color (its glow, twelve times):
// the last frame again, drawing one being all of deck's work. Any other
// message draws it anew, the clock's each second: at worst, a second late

// pulse: the Thinking label drawn last (see workingCard), its color aside
// and with it
type pulse struct{ label, drawn string }

// quiet: whether msg changes nothing the frame shows, but its Thinking
// label's color (told before it's taken)
func (m *model) quiet(msg any) bool {
	switch msg := msg.(type) {
	case pollMsg: // (its answer: the next one)
		return true
	case glowMsg: // (a ticket's row glowing too: in the list, drawn)
		return !slices.ContainsFunc(m.visible, func(r *board.Row) bool { return r.Blink })
	case transcriptMsg:
		if msg.size != -1 || msg.err != "" || !reflect.DeepEqual(msg.crew, m.crews[msg.session]) {
			return false
		}
		if l := m.live; l != nil && l.session == msg.session { // (what it asks: told by the daemon)
			return !l.over || len(l.said) == 0 // (else it goes: see liveRead)
		}
		return reflect.DeepEqual(msg.request, m.requests[msg.session])
	}
	return false
}

// reused: the last frame, its Thinking label in its color now, nothing
// else changed since (see quiet); false: to draw. The label not found in it
// as it was drawn (scrolled out, cut, something over it): to draw too
func (m *model) reused() (string, bool) {
	if !m.reuse {
		return "", false
	}
	m.reuse = false
	if m.pulse.label == "" {
		return m.frame, true
	}
	now := m.thinkingStyle().Render(m.pulse.label)
	if now == m.pulse.drawn {
		return m.frame, true
	}
	if strings.Count(m.frame, m.pulse.drawn) != 1 {
		return "", false
	}
	m.frame, m.pulse.drawn = strings.Replace(m.frame, m.pulse.drawn, now, 1), now
	return m.frame, true
}
