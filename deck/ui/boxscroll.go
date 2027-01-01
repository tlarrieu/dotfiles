package ui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The mouse in the text box typed in: a click moves its cursor, the wheel its
// text and cursor. The textarea tells neither where it's scrolled to nor where
// it's drawn: it's always as tall as its text, and shown PromptLines rows
// of it at most.

// PromptLines: a box's rows at most, more of them scrolled
const PromptLines = 10

type BoxScroll struct {
	top, rows int
	Gutter    int // the cells before its text, its prompt's
}

// AllRows: a height nothing typed gets to: past its height, an update would
// scroll the textarea itself
const AllRows = 1 << 20

// BoxMark: where each of its rows starts. As CursorMark, no cell
const BoxMark = "\x1b_deck-box\x1b\\"

func (s *BoxScroll) Shown(in *textarea.Model) []string {
	rows := strings.Split(in.View(), "\n")
	s.rows, s.Gutter = len(rows), Width(rows[0])-in.Width()
	if at := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, CursorMark) }); at >= 0 {
		s.top = min(max(s.top, at-PromptLines+1), at)
	}
	s.top = min(max(s.top, 0), max(len(rows)-PromptLines, 0))
	rows = slices.Clone(rows[s.top:min(s.top+PromptLines, len(rows))])
	for i := range rows {
		rows[i] = BoxMark + rows[i]
	}
	return rows
}

// BoxSpot: the box's lines on screen (to: past the last; 0: none), and the
// column they start at
type BoxSpot struct{ From, to, X int }

func UnmarkBox(frame string) (string, BoxSpot) {
	var at BoxSpot
	if !strings.Contains(frame, BoxMark) {
		return frame, at
	}
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		before, _, ok := strings.Cut(l, BoxMark)
		if !ok {
			continue
		}
		if at.to == 0 {
			at.From, at.X = i, ansi.StringWidth(before)
		}
		lines[i], at.to = strings.ReplaceAll(l, BoxMark, ""), i+1
	}
	return strings.Join(lines, "\n"), at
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
	for n < most && Width(string(line[at.StartColumn:at.StartColumn+n+1])) <= cell {
		n++
	}
	in.SetCursor(at.StartColumn + n)
}

// Mouse: a click or the wheel on the box, drawn at at; false: not its own. At
// its ends too, the wheel is its own: what's behind doesn't scroll in its place
func (s *BoxScroll) Mouse(in *textarea.Model, at BoxSpot, msg tea.MouseMsg, wheelLines int) bool {
	x := msg.X - at.X
	if msg.Action != tea.MouseActionPress || msg.Shift || msg.Y < at.From || msg.Y >= at.to || x < 0 || x >= s.Gutter+in.Width() {
		return false
	}
	switch msg.Button {
	case tea.MouseButtonLeft:
		cursorTo(in, s.top+msg.Y-at.From, x-s.Gutter)
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		if s.rows <= PromptLines {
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
