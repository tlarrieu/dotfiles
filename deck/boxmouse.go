package main

import (
	"deck/ui"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

// inBox: the box typed in; nil: none
func (m *model) inBox() (*ui.BoxScroll, *textarea.Model) {
	switch {
	case m.ask != nil:
		return &m.ask.BoxScroll, &m.ask.input
	case m.answer != nil && m.answer.typing:
		return &m.answer.BoxScroll, &m.answer.text
	}
	return nil, nil
}

func (m *model) boxMouse(msg tea.MouseMsg) bool {
	if m.help || m.confirm != nil || m.picker != nil {
		return false
	}
	s, in := m.inBox()
	return s != nil && s.Mouse(in, m.boxAt, msg, wheelLines)
}
