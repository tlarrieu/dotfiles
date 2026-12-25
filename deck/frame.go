package main

import (
	"reflect"
	"slices"
	"strings"

	"deck/board"
)

// Bubble Tea asks for a frame after each message. Most of them change
// nothing, so the last frame is shown again: drawing one is most of deck's
// work.

type pulse struct{ label, hint, drawn string }

// quiet: msg changes nothing shown, but the Thinking label's color.
func (m *model) quiet(msg any) bool {
	switch msg := msg.(type) {
	case pollMsg:
		return true
	case glowMsg:
		return !slices.ContainsFunc(m.visible, func(r *board.Row) bool { return r.Blink })
	case transcriptMsg:
		if msg.size != -1 || msg.err != "" || !reflect.DeepEqual(msg.crew, m.crews[msg.session]) {
			return false
		}
		if l := m.live; l != nil && l.session == msg.session { // what it asks: told by the daemon
			return !l.over || len(l.said) == 0
		}
		return reflect.DeepEqual(msg.request, m.requests[msg.session])
	}
	return false
}

// reused: the last frame, when only the Thinking label's color changed. The
// label must still be in it, else draw.
func (m *model) reused() (string, bool) {
	if !m.reuse {
		return "", false
	}
	m.reuse = false
	if m.pulse.label == "" {
		return m.frame, true
	}
	now := m.pulsed(m.pulse.label, m.pulse.hint)
	if now == m.pulse.drawn {
		return m.frame, true
	}
	if strings.Count(m.frame, m.pulse.drawn) != 1 {
		return "", false
	}
	m.frame, m.pulse.drawn = strings.Replace(m.frame, m.pulse.drawn, now, 1), now
	return m.frame, true
}
