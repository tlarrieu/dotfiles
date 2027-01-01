package main

import (
	"deck/ui"
	"math"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The mouse's selection, in the Agent tab: within the card it starts in (a
// code block, its lines alone), copied as the button is let go.

// spot: a line of the tab's, a column of the pane's
type spot struct{ line, col int }

type selection struct {
	of       selectedIn
	from, to spot // to: under the mouse; both included
	press    tea.MouseMsg
	mouse    tea.MouseMsg
	dragging bool
	moved    bool
	whole    bool // a word, a line: as clicked, wherever the mouse goes
	edge     int  // held past the window's edge, more of the card there: -1 up, 1 down
	ticking  bool
	scroll   int // as it started
	scrolled bool
}

// selectedIn: a tab as drawn: another one, its lines are no longer where they
// were
type selectedIn struct {
	session      string
	width, first int
	whole        bool
	view         turnsView
}

// selectPane: the Agent tab as last drawn: its lines, those shown (from, on
// rows top and on), how many of its first rows hold its pinned prompt, which
// lines these are (-1: none); above, below: some hidden there
type selectPane struct {
	of           selectedIn
	lines        []string
	top, from, n int
	pinned       []int
	above, below bool
}

const (
	clickAgain = 400 * time.Millisecond
	edgeEvery  = 40 * time.Millisecond
)

type edgeMsg struct{}

func (m *model) dragging() bool { return m.picking != nil && m.picking.dragging }

func (m *model) selectingIn(session string) selectedIn {
	log := m.logs[session]
	if log == nil {
		return selectedIn{}
	}
	return selectedIn{session, log.width, log.first, log.whole, log.view}
}

// selectMouse: handled: the mouse's selecting, nothing else of its own
func (m *model) selectMouse(msg tea.MouseMsg) (cmd tea.Cmd, handled bool) {
	s := m.picking
	switch {
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.picking = nil
		return nil, m.startPicking(msg)
	case s == nil || !s.dragging:
		return nil, false
	case msg.Action == tea.MouseActionMotion:
		s.mouse = msg
		m.follow(s)
		if s.edge != 0 && !s.ticking {
			s.ticking = true
			return edgeTick(), true
		}
		return nil, true
	case msg.Action == tea.MouseActionRelease:
		s.mouse = msg
		m.follow(s)
		s.dragging = false
		if !s.scrolled && s.scroll <= 0 { // held in place the while: back to its end
			m.scroll = s.scroll
		}
		if !s.moved { // a click
			m.picking = nil
			return m.clickPic(s.press), true
		}
		return m.copyPicked(), true
	}
	return nil, false
}

func edgeTick() tea.Cmd { return tea.Tick(edgeEvery, func(time.Time) tea.Msg { return edgeMsg{} }) }

// atEdge: a line more, while the mouse is held past the window's edge
func (m *model) atEdge() tea.Cmd {
	s := m.picking
	if s == nil || !s.ticking {
		return nil
	}
	if !s.dragging || s.edge == 0 {
		s.ticking = false
		return nil
	}
	m.detailScroll(s.edge < 0, 1)
	s.scrolled = true
	return edgeTick()
}

func (m *model) startPicking(msg tea.MouseMsg) bool {
	r := m.selected()
	if m.help || m.confirm != nil || m.picker != nil || m.pool != nil || m.ask != nil && !m.ask.pane || r == nil || m.shownTab() != tabAgent || m.agentPane.of.session != r.Session || !m.detailShown() {
		return false
	}
	at, ok := m.spotAt(msg)
	if !ok || !strings.HasPrefix(ansi.Strip(m.agentPane.lines[at.line]), "│") {
		return false
	}
	s := &selection{of: m.agentPane.of, from: at, to: at, press: msg, mouse: msg, dragging: true, scroll: m.scroll}
	m.picking = s
	c := &m.clicked
	if now := time.Now(); now.Sub(c.at) < clickAgain && c.x == msg.X && c.y == msg.Y {
		c.at, c.n = now, c.n%3+1
	} else {
		c.at, c.x, c.y, c.n = now, msg.X, msg.Y, 1
	}
	switch c.n {
	case 2:
		s.from, s.to, s.whole = m.wordAt(at)
	case 3:
		s.from, s.to, s.whole = m.lineAt(at)
	}
	s.moved = s.whole
	return true
}

// spotAt: false: out of the lines shown
func (m *model) spotAt(msg tea.MouseMsg) (spot, bool) {
	listW, _ := m.panes()
	p, row, col := m.agentPane, msg.Y-m.agentPane.top, msg.X-listW-detailInset
	if row < 0 || row >= p.n || col < 0 {
		return spot{}, false
	}
	line := p.from + row
	if row < len(p.pinned) {
		line = p.pinned[row]
	} else if row == 0 && p.above || row == p.n-1 && p.below { // told there: how many are hidden
		return spot{}, false
	}
	return spot{line, col}, line >= 0 && line < len(p.lines)
}

// bounds: the first and last lines a selection from line can have
func (p selectPane) bounds(line int) (first, last int) {
	first, last = line, line
	if c := ui.CopiedOf(p.lines[line]); c.Code() {
		for first > 0 && ui.CopiedOf(p.lines[first]).Kind == ui.CopyCode {
			first--
		}
		for last+1 < len(p.lines) && ui.CopiedOf(p.lines[last+1]).Kind == ui.CopyCode {
			last++
		}
		return first, last
	}
	in := func(i int) bool {
		if i < 0 || i >= len(p.lines) {
			return false
		}
		l := ansi.Strip(p.lines[i])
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

// follow: the selection up to the mouse, within its bounds
func (m *model) follow(s *selection) {
	p := m.agentPane
	if s.edge = 0; s.whole || s.from.line >= len(p.lines) || p.n == 0 {
		return
	}
	first, last := p.bounds(s.from.line)
	listW, _ := m.panes()
	row, col := s.mouse.Y-p.top, s.mouse.X-listW-detailInset
	// the rows whose lines are seen
	low, high := max(len(p.pinned), b2i(p.above)), p.n-1-b2i(p.below)
	to := spot{p.from + row, col}
	pinned := func(line int) bool {
		for _, l := range p.pinned {
			if l == line {
				return true
			}
		}
		return false
	}
	switch {
	case row >= 0 && row < len(p.pinned) && p.pinned[row] >= 0 && pinned(s.from.line):
		to.line = p.pinned[row]
	case row < low:
		to = spot{p.from + low, 0}
		s.edge = -b2i(first < to.line)
	case row > high:
		to = spot{p.from + high, math.MaxInt32}
		s.edge = b2i(last > to.line)
	}
	switch {
	case to.line < first:
		to = spot{first, 0}
	case to.line > last:
		to = spot{last, math.MaxInt32}
	}
	s.to = to
	s.moved = s.moved || s.mouse.X != s.press.X || s.mouse.Y != s.press.Y
}

// litPicking: the tab's lines, the selection lit; as drawn from line from, n of
// them on rows top and on
func (m *model) litPicking(session string, lines []string, top, from, n, below int) []string {
	m.agentPane = selectPane{of: m.selectingIn(session), lines: lines, top: top, from: from, n: n, above: from > 0, below: below > 0, pinned: m.agentPane.pinned}
	s := m.picking
	if s == nil {
		return lines
	}
	if s.of != m.agentPane.of || s.from.line >= len(lines) || s.to.line >= len(lines) {
		m.picking = nil
		return lines
	}
	if s.dragging {
		m.follow(s)
	}
	if !s.moved {
		return lines
	}
	out := append([]string{}, lines...)
	a, b := s.ends()
	for i := a.line; i <= b.line; i++ {
		c := ui.CopiedOf(lines[i])
		from, to := 0, math.MaxInt32
		if i == a.line {
			from = a.col
		}
		if i == b.line {
			to = b.col
		}
		start := c.Own
		if c.Kind == ui.CopyStart { // its bullet, as it's copied
			start = max(2, c.At-ui.Width(strings.TrimLeft(c.Payload, " ")))
		}
		from, to = max(from, start), min(to, c.End)
		marks, col := []ui.Lighting(nil), 0
		for _, r := range ui.ShownRunes(lines[i]) {
			lit := ui.Lighting(0)
			if col >= from && col < to {
				lit = ui.LitPicked
			}
			marks, col = append(marks, lit), col+ui.Width(string(r))
		}
		if from < to {
			out[i] = ui.Light(lines[i], marks, "")
		}
	}
	return out
}

// ends: where it starts; where it stops, its column excluded
func (s *selection) ends() (a, b spot) {
	a, b = s.from, s.to
	if b.line < a.line || b.line == a.line && b.col < a.col {
		a, b = b, a
	}
	b.col++
	return a, b
}

func (m *model) copyPicked() tea.Cmd {
	text := m.agentPane.text(m.picking.ends())
	if text == "" {
		m.picking = nil
		return nil
	}
	clip, said := m.clip, "Copied "+ui.Plural(len([]rune(text)), "character")
	if n := strings.Count(text, "\n"); n > 0 {
		said = "Copied " + ui.Plural(n+1, "line")
	}
	return func() tea.Msg {
		if err := clip(text); err != nil {
			return noteMsg{"Could not copy it: " + err.Error(), true}
		}
		return noteMsg{said, false}
	}
}

// text: from a to b, as copied: unwrapped, deck's own drawing left out
func (p selectPane) text(a, b spot) string {
	var out strings.Builder
	for i := a.line; i <= b.line && i < len(p.lines); i++ {
		if strings.Contains(p.lines[i], "\x1b_deck-pic;") {
			continue
		}
		c := ui.CopiedOf(p.lines[i])
		from, to := 0, math.MaxInt32
		if i == a.line {
			from = a.col
		}
		if i == b.line {
			to = b.col
		}
		if i > a.line {
			if c.Kind == ui.CopyMore {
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
	return strings.Join(ui.TrimBlank(lines), "\n")
}

// wordAt: the word at, a path or a URL whole, over the lines it's wrapped on
func (m *model) wordAt(at spot) (from, to spot, ok bool) {
	word := func(i, col int) bool {
		c := ui.CopiedOf(m.agentPane.lines[i])
		if col < c.At || col >= c.End {
			return false
		}
		r := []rune(ansi.Cut(c.Shown, col, col+1))
		return len(r) == 0 || unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]) || strings.ContainsRune("@-./_~?&=%+#:", r[0]) // (none: a wide one's second cell)
	}
	if !word(at.line, at.col) {
		return at, at, false
	}
	joined := func(i int) bool { // to the line above
		if i >= len(m.agentPane.lines) {
			return false
		}
		c := ui.CopiedOf(m.agentPane.lines[i])
		return c.Kind == ui.CopyMore && c.Payload == ""
	}
	from, to = at, at
	for {
		if word(from.line, from.col-1) {
			from.col--
		} else if prev := from.line - 1; joined(from.line) && from.col == ui.CopiedOf(m.agentPane.lines[from.line]).At && word(prev, ui.CopiedOf(m.agentPane.lines[prev]).End-1) {
			from = spot{prev, ui.CopiedOf(m.agentPane.lines[prev]).End - 1}
		} else {
			break
		}
	}
	for {
		if word(to.line, to.col+1) {
			to.col++
		} else if next := to.line + 1; joined(next) && to.col == ui.CopiedOf(m.agentPane.lines[to.line]).End-1 && word(next, ui.CopiedOf(m.agentPane.lines[next]).At) {
			to = spot{next, ui.CopiedOf(m.agentPane.lines[next]).At}
		} else {
			break
		}
	}
	for from != to { // a sentence's end: none of it
		c := ui.CopiedOf(m.agentPane.lines[to.line])
		if !strings.ContainsAny(ansi.Cut(c.Shown, to.col, to.col+1), ".:?") {
			break
		}
		if to.col--; to.col < c.At {
			to = spot{to.line - 1, ui.CopiedOf(m.agentPane.lines[to.line-1]).End - 1}
		}
	}
	return from, to, true
}

// lineAt: the line at, unwrapped: a paragraph, an item
func (m *model) lineAt(at spot) (from, to spot, ok bool) {
	first, last := at.line, at.line
	for first > 0 && ui.CopiedOf(m.agentPane.lines[first]).Kind == ui.CopyMore {
		first--
	}
	for last+1 < len(m.agentPane.lines) && ui.CopiedOf(m.agentPane.lines[last+1]).Kind == ui.CopyMore {
		last++
	}
	return spot{first, 0}, spot{last, math.MaxInt32 - 1}, true
}
