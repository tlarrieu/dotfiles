package main

import (
	"reflect"
	"strings"
)

// Bubble Tea asks for a frame after each message. Most of them change
// nothing, so the last frame is shown again: drawing one is most of deck's
// work.

type pulse struct{ label, hint, drawn string }

// quiet: msg changes nothing shown, but the colors of the Thinking label and
// of the rows glowing.
func (m *model) quiet(msg any) bool {
	switch msg := msg.(type) {
	case pollMsg:
		return true
	case glowMsg:
		return true // the label, the rows: colored in the last frame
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

// reused: the last frame, when only colors changed. The label, the rows must
// still be in it, else draw.
func (m *model) reused() (string, bool) {
	if !m.reuse {
		return "", false
	}
	m.reuse = false
	if !m.relit() {
		return "", false
	}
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

// relit: the rows glowing drawn again in the last frame, the list alone: the
// details are most of a frame. false: one's covered.
func (m *model) relit() bool {
	if m.listDrawn == "" || !m.rowsGlow() {
		return true
	}
	listW, _ := m.panes()
	now := m.viewList(listW)
	if now == m.listDrawn {
		return true
	}
	was, lit, frame := strings.Split(m.listDrawn, "\n"), strings.Split(now, "\n"), strings.Split(m.frame, "\n")
	if len(was) != len(lit) || len(frame) < len(lit) {
		return false
	}
	for i := range lit {
		if lit[i] == was[i] {
			continue
		}
		rest, ok := strings.CutPrefix(frame[i], narrowed(was[i]))
		if !ok {
			return false
		}
		frame[i] = narrowed(lit[i]) + rest
	}
	m.frame, m.listDrawn = strings.Join(frame, "\n"), now
	return true
}
