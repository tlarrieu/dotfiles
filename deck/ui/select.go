package ui

import (
	"math"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The mouse's selection in lines drawn: within the card it starts in (a code
// block, its lines alone), copied unwrapped, without the drawing

const (
	clickAgain = 400 * time.Millisecond
	edgeEvery  = 40 * time.Millisecond
)

// Spot: a line of the tab's, a column of the pane's
type Spot struct{ Line, Col int }

type Selection struct {
	Of       any  // what it's in, as drawn (comparable): another one, its lines are no longer where they were
	From, To Spot // to: under the mouse; both included
	Press    tea.MouseMsg
	Mouse    tea.MouseMsg
	Dragging bool
	Moved    bool
	whole    bool // a word, a line: as clicked, wherever the mouse goes
	Edge     int  // held past the window's edge, more of the card there: -1 up, 1 down
	Ticking  bool
	Scroll   int // as it started
	Scrolled bool
}

// SelectPane: what's selected in, as last drawn: its lines, those shown (from, on
// rows top and on), how many of its first rows hold its pinned prompt, which
// lines these are (-1: none); above, below: some hidden there
type SelectPane struct {
	Of           any
	Lines        []string
	Top, From, N int
	Pinned       []int
	Above, Below bool
}

// Clicks: the last click, and how many there in a row
type Clicks struct {
	At      time.Time
	x, y, n int
}

// press: how many there, this one too: 1 to 3, then over again
func (c *Clicks) press(msg tea.MouseMsg) int {
	if now := time.Now(); now.Sub(c.At) < clickAgain && c.x == msg.X && c.y == msg.Y {
		c.At, c.n = now, c.n%3+1
	} else {
		c.At, c.x, c.y, c.n = now, msg.X, msg.Y, 1
	}
	return c.n
}

// Start: a selection begun where msg is, a word's at the second click, a
// line's at the third; nil: not in a card. left: the column p starts at
func (p SelectPane) Start(msg tea.MouseMsg, left int, c *Clicks) *Selection {
	at, ok := p.SpotAt(msg.X-left, msg.Y)
	if !ok || !strings.HasPrefix(ansi.Strip(p.Lines[at.Line]), "│") {
		return nil
	}
	s := &Selection{Of: p.Of, From: at, To: at, Press: msg, Mouse: msg, Dragging: true}
	switch c.press(msg) {
	case 2:
		s.From, s.To, s.whole = p.WordAt(at)
	case 3:
		s.From, s.To, s.whole = p.lineAt(at)
	}
	s.Moved = s.whole
	return s
}

type EdgeMsg struct{}

func EdgeTick() tea.Cmd { return tea.Tick(edgeEvery, func(time.Time) tea.Msg { return EdgeMsg{} }) }

// SpotAt: at x in it, y on screen; false: out of the lines shown
func (p SelectPane) SpotAt(x, y int) (Spot, bool) {
	row, col := y-p.Top, x
	if row < 0 || row >= p.N || col < 0 {
		return Spot{}, false
	}
	line := p.From + row
	if row < len(p.Pinned) {
		line = p.Pinned[row]
	} else if row == 0 && p.Above || row == p.N-1 && p.Below { // told there: how many are hidden
		return Spot{}, false
	}
	return Spot{line, col}, line >= 0 && line < len(p.Lines)
}

// bounds: the first and last lines a selection from line can have
func (p SelectPane) bounds(line int) (first, last int) {
	first, last = line, line
	if c := CopiedOf(p.Lines[line]); c.Code() {
		for first > 0 && CopiedOf(p.Lines[first]).Kind == CopyCode {
			first--
		}
		for last+1 < len(p.Lines) && CopiedOf(p.Lines[last+1]).Kind == CopyCode {
			last++
		}
		return first, last
	}
	in := func(i int) bool {
		if i < 0 || i >= len(p.Lines) {
			return false
		}
		l := ansi.Strip(p.Lines[i])
		return strings.HasPrefix(l, "│") || strings.HasPrefix(l, "├")
	}
	for in(first - 1) {
		first--
	}
	for in(last + 1) {
		last++
	}
	return first, last
}

// Follow: the selection up to the mouse, within its bounds; left: the column p starts at
func (s *Selection) Follow(p SelectPane, left int) {
	if s.Edge = 0; s.whole || s.From.Line >= len(p.Lines) || p.N == 0 {
		return
	}
	first, last := p.bounds(s.From.Line)
	row, col := s.Mouse.Y-p.Top, s.Mouse.X-left
	// the rows whose lines are seen
	low, high := max(len(p.Pinned), B2i(p.Above)), p.N-1-B2i(p.Below)
	to := Spot{p.From + row, col}
	pinned := func(line int) bool {
		for _, l := range p.Pinned {
			if l == line {
				return true
			}
		}
		return false
	}
	switch {
	case row >= 0 && row < len(p.Pinned) && p.Pinned[row] >= 0 && pinned(s.From.Line):
		to.Line = p.Pinned[row]
	case row < low:
		to = Spot{p.From + low, 0}
		s.Edge = -B2i(first < to.Line)
	case row > high:
		to = Spot{p.From + high, math.MaxInt32}
		s.Edge = B2i(last > to.Line)
	}
	switch {
	case to.Line < first:
		to = Spot{first, 0}
	case to.Line > last:
		to = Spot{last, math.MaxInt32}
	}
	s.To = to
	s.Moved = s.Moved || s.Mouse.X != s.Press.X || s.Mouse.Y != s.Press.Y
}

// Lit: lines, the selection lit in them
func (s *Selection) Lit(lines []string) []string {
	out := append([]string{}, lines...)
	a, b := s.Ends()
	for i := a.Line; i <= b.Line; i++ {
		c := CopiedOf(lines[i])
		from, to := 0, math.MaxInt32
		if i == a.Line {
			from = a.Col
		}
		if i == b.Line {
			to = b.Col
		}
		start := c.Own
		if c.Kind == CopyStart { // its bullet, as it's copied
			start = max(2, c.At-Width(strings.TrimLeft(c.Payload, " ")))
		}
		from, to = max(from, start), min(to, c.End)
		marks, col := []Lighting(nil), 0
		for _, r := range ShownRunes(lines[i]) {
			lit := Lighting(0)
			if col >= from && col < to {
				lit = LitPicked
			}
			marks, col = append(marks, lit), col+Width(string(r))
		}
		if from < to {
			out[i] = Light(lines[i], marks, "")
		}
	}
	return out
}

// Ends: where it starts; where it stops, its column excluded
func (s *Selection) Ends() (a, b Spot) {
	a, b = s.From, s.To
	if b.Line < a.Line || b.Line == a.Line && b.Col < a.Col {
		a, b = b, a
	}
	b.Col++
	return a, b
}

// Text: from a to b, as copied: unwrapped, the drawing left out
func (p SelectPane) Text(a, b Spot) string {
	var out strings.Builder
	for i := a.Line; i <= b.Line && i < len(p.Lines); i++ {
		if strings.Contains(p.Lines[i], "\x1b_deck-pic;") {
			continue
		}
		c := CopiedOf(p.Lines[i])
		from, to := 0, math.MaxInt32
		if i == a.Line {
			from = a.Col
		}
		if i == b.Line {
			to = b.Col
		}
		if i > a.Line {
			if c.Kind == CopyMore {
				out.WriteString(c.Payload)
			} else {
				out.WriteString("\n")
			}
		}
		out.WriteString(c.Text(from, to))
	}
	lines := strings.Split(out.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(TrimBlank(lines), "\n")
}

// WordAt: the word at, a path or a URL whole, over the lines it's wrapped on
func (p SelectPane) WordAt(at Spot) (from, to Spot, ok bool) {
	word := func(i, col int) bool {
		c := CopiedOf(p.Lines[i])
		if col < c.At || col >= c.End {
			return false
		}
		r := []rune(ansi.Cut(c.Shown, col, col+1))
		return len(r) == 0 || unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]) || strings.ContainsRune("@-./_~?&=%+#:", r[0]) // (none: a wide one's second cell)
	}
	if !word(at.Line, at.Col) {
		return at, at, false
	}
	joined := func(i int) bool { // to the line above
		if i >= len(p.Lines) {
			return false
		}
		c := CopiedOf(p.Lines[i])
		return c.Kind == CopyMore && c.Payload == ""
	}
	from, to = at, at
	for {
		if word(from.Line, from.Col-1) {
			from.Col--
		} else if prev := from.Line - 1; joined(from.Line) && from.Col == CopiedOf(p.Lines[from.Line]).At && word(prev, CopiedOf(p.Lines[prev]).End-1) {
			from = Spot{prev, CopiedOf(p.Lines[prev]).End - 1}
		} else {
			break
		}
	}
	for {
		if word(to.Line, to.Col+1) {
			to.Col++
		} else if next := to.Line + 1; joined(next) && to.Col == CopiedOf(p.Lines[to.Line]).End-1 && word(next, CopiedOf(p.Lines[next]).At) {
			to = Spot{next, CopiedOf(p.Lines[next]).At}
		} else {
			break
		}
	}
	for from != to { // a sentence's end: none of it
		c := CopiedOf(p.Lines[to.Line])
		if !strings.ContainsAny(ansi.Cut(c.Shown, to.Col, to.Col+1), ".:?") {
			break
		}
		if to.Col--; to.Col < c.At {
			to = Spot{to.Line - 1, CopiedOf(p.Lines[to.Line-1]).End - 1}
		}
	}
	return from, to, true
}

// lineAt: the line at, unwrapped: a paragraph, an item
func (p SelectPane) lineAt(at Spot) (from, to Spot, ok bool) {
	first, last := at.Line, at.Line
	for first > 0 && CopiedOf(p.Lines[first]).Kind == CopyMore {
		first--
	}
	for last+1 < len(p.Lines) && CopiedOf(p.Lines[last+1]).Kind == CopyMore {
		last++
	}
	return Spot{first, 0}, Spot{last, math.MaxInt32 - 1}, true
}
