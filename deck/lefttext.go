package main

import (
	"slices"
	"strings"
)

// leftText: typed in a dialog and left (esc), or sent and not taken. was:
// what its box opened on, which may have changed by the time I'm back.
type leftText struct {
	text, was string
	images    []string
}

// backTo: the open dialog's text kept by key from now on, what was left there
// back in it. Under what it opens on, if changed since: neither is lost.
func (m *model) backTo(key string) {
	a := m.ask
	a.leftKey, a.was = key, a.Input.Value()
	d, ok := m.leftTexts[key]
	if !ok {
		return
	}
	if strings.TrimSpace(a.was) != strings.TrimSpace(d.was) && strings.TrimSpace(a.was) != "" {
		d.text = strings.TrimRight(a.was, "\n") + "\n\n" + d.text
	}
	a.Images = slices.Clone(d.images)
	a.Input.SetValue(d.text)
}

// workNoteKey: a work note's leftKey, before its id
const workNoteKey = "work note\x00"

func (m *model) keepLeft(a *ask) {
	if a.leftKey == "" || a.box() != nil {
		return
	}
	text := a.Input.Value()
	if s := strings.TrimSpace(text); s == "" || s == strings.TrimSpace(a.was) {
		delete(m.leftTexts, a.leftKey)
		return
	}
	m.leave(a.leftKey, leftText{text, a.was, a.Images})
}

func (m *model) leave(key string, d leftText) {
	if m.leftTexts == nil {
		m.leftTexts = map[string]leftText{}
	}
	m.leftTexts[key] = d
}
