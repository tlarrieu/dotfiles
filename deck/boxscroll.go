package main

import (
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The mouse in the text box typed in: a click moves its cursor, the wheel its
// text and cursor. The textarea tells neither where it's scrolled to nor where
// it's drawn: it's always as tall as its text, and deck shows promptLines rows
// of it at most.

type boxScroll struct {
	top, rows int
	gutter    int // the cells before its text, its prompt's
}

// allRows: a height nothing typed gets to: past its height, an update would
// scroll the textarea itself
const allRows = 1 << 20

// boxMark: where each of its rows starts. As cursorMark, no cell
const boxMark = "\x1b_deck-box\x1b\\"

func (s *boxScroll) shown(in *textarea.Model) []string {
	rows := strings.Split(in.View(), "\n")
	s.rows, s.gutter = len(rows), w(rows[0])-in.Width()
	if at := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, cursorMark) }); at >= 0 {
		s.top = min(max(s.top, at-promptLines+1), at)
	}
	s.top = min(max(s.top, 0), max(len(rows)-promptLines, 0))
	rows = slices.Clone(rows[s.top:min(s.top+promptLines, len(rows))])
	for i := range rows {
		rows[i] = boxMark + rows[i]
	}
	return rows
}

// boxSpot: the box's lines on screen (to: past the last; 0: none), and the
// column they start at
type boxSpot struct{ from, to, x int }

func unmarkBox(frame string) (string, boxSpot) {
	var at boxSpot
	if !strings.Contains(frame, boxMark) {
		return frame, at
	}
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		before, _, ok := strings.Cut(l, boxMark)
		if !ok {
			continue
		}
		if at.to == 0 {
			at.from, at.x = i, ansi.StringWidth(before)
		}
		lines[i], at.to = strings.ReplaceAll(l, boxMark, ""), i+1
	}
	return strings.Join(lines, "\n"), at
}

// inBox: the box typed in; nil: none
func (m *model) inBox() (*boxScroll, *textarea.Model) {
	switch {
	case m.ask != nil:
		return &m.ask.boxScroll, &m.ask.input
	case m.answer != nil && m.answer.typing:
		return &m.answer.boxScroll, &m.answer.text
	}
	return nil, nil
}

// boxMouse: a click or the wheel on the box. At its ends too, the wheel is its
// own: what's behind doesn't scroll in its place
func (m *model) boxMouse(msg tea.MouseMsg) bool {
	if msg.Action != tea.MouseActionPress || msg.Shift || msg.Y < m.boxAt.from || msg.Y >= m.boxAt.to || m.help || m.confirm != nil || m.picker != nil {
		return false
	}
	s, in := m.inBox()
	x := msg.X - m.boxAt.x
	if s == nil || x < 0 || x >= s.gutter+in.Width() {
		return false
	}
	switch msg.Button {
	case tea.MouseButtonLeft:
		cursorTo(in, s.top+msg.Y-m.boxAt.from, x-s.gutter)
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		if s.rows <= promptLines {
			return false
		}
		move, by := in.CursorDown, wheelLines
		if msg.Button == tea.MouseButtonWheelUp {
			move, by = in.CursorUp, -wheelLines
		}
		for range wheelLines {
			move()
		}
		s.top += by
	default:
		return false
	}
	return true
}

// cursorTo: in's cursor at a row, as wrapped, and a cell of it: past its end,
// at its end
func cursorTo(in *textarea.Model, row, cell int) {
	in.CursorStart()
	for in.Line() > 0 {
		in.CursorUp()
	}
	in.CursorStart()
	for range row {
		in.CursorDown()
	}
	at := in.LineInfo()
	line := []rune(strings.Split(in.Value(), "\n")[in.Line()])
	most := len(line) - at.StartColumn
	if at.RowOffset+1 < at.Height { // past its last, it's on the next row
		most = min(most, at.Width-1)
	}
	n := 0
	for n < most && w(string(line[at.StartColumn:at.StartColumn+n+1])) <= cell {
		n++
	}
	in.SetCursor(at.StartColumn + n)
}
