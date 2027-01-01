package main

import (
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// listLines: the whole list, by line
type listLines struct {
	lines []string
	// Only the lines in sight are drawn: a row's lines are most of the
	// frame's work.
	drawn   map[int]func() string
	rowOf   map[int]int // its row in m.visible, doneLine or awayLine
	headers []int
	cursor  int // its row's
	// The cursor's row's top: its section's header's first line, the row
	// heading its section, else its own
	cursorTop int
	cursorEnd int // to have in sight with it: the list's end (-1: nothing)
}

func (m *model) viewList(width int) string {
	h := m.listHeight()
	l := m.layList(width, h)
	m.scrollList(l, h)
	return m.listWindow(l, width, h)
}

func (m *model) layList(width, h int) *listLines {
	l := &listLines{drawn: map[int]func() string{}, rowOf: map[int]int{}, cursorEnd: -1}
	c := m.settled(m.measure(), width)
	m.rowLines = m.rowLines[:0]
	for _, sec := range m.sections() {
		m.laySection(l, sec, c, width)
	}
	switch {
	case len(m.visible) == 0: // why is said
		l.lines = append(l.lines, m.emptyList(width, h)...)
	case h >= listGapMin:
		// The end clear of the bottom line, scrolled to with the last row:
		// sections without one may follow, no cursor to reach them. That row
		// still in sight, under its header
		if m.cursor == len(m.visible)-1 {
			l.cursorEnd = max(l.cursorEnd, min(len(l.lines), l.cursor+h-3))
		}
		l.lines = append(l.lines, "")
	}
	return l
}

// laySection: its header, then its rows
func (m *model) laySection(l *listLines, sec section, c columns, width int) {
	n, open, headed := m.tally(sec)
	told, on := m.hiddenIn(sec)
	if headed < 0 && (n == 0 && len(told) == 0 || m.mode == projectsMode) {
		return
	}
	if len(l.lines) > 0 {
		l.lines = append(l.lines, "")
	}
	top := len(l.lines)
	l.headers = append(l.headers, top)
	if headed >= 0 {
		m.rowLines = append(m.rowLines, top)
		on = headed
		if headed == m.cursor {
			l.cursor, l.cursorTop = top, top
		}
	}
	if headed >= 0 || len(told) > 0 {
		l.rowOf[top] = on
	}
	l.lines = append(l.lines, m.sectionBand(sec, headed, open, told, width))
	if n > 0 {
		l.lines = append(l.lines, "")
	}
	first := true
	for i, r := range m.visible {
		if r.Head != nil || m.sectionKey(r) != sec.key {
			continue
		}
		at := len(l.lines)
		if i == m.cursor {
			l.cursor, l.cursorTop = at, at
			if first {
				l.cursorTop = top
			}
		}
		first = false
		m.rowLines = append(m.rowLines, at)
		l.drawn[at] = func() string { return m.lit(m.row(r, c, width, i == m.cursor), i == m.cursor) }
		l.rowOf[at] = i
		l.lines = append(l.lines, "")
	}
}

// tally: n: its rows, counted; a closed ticket shown faded isn't open. headed:
// its own row (-1: none)
func (m *model) tally(sec section) (n, open, headed int) {
	headed = -1
	for i, r := range m.visible {
		if r.Head != nil {
			if r.Space == sec.key {
				headed = i
			}
			continue
		}
		if m.sectionKey(r) == sec.key && (m.flat() || m.mode == archiveMode && m.treeTop(r) || m.mode != archiveMode && m.parentOf(r) == nil) {
			n++
			if !closedTicket(r) {
				open++
			}
		}
	}
	return n, open, headed
}

// hiddenIn: its closed tickets hidden, others', a project's not mine: said so
// in its header. on: what a click there does
func (m *model) hiddenIn(sec section) (told []string, on int) {
	for _, c := range []struct {
		n    int
		what string
	}{{m.hiddenOpen[sec.key], "open"}, {m.hiddenDone[sec.key], "done"}, {m.hiddenTaken[sec.key], "taken"}} {
		if c.n > 0 {
			told = append(told, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	on = awayLine
	if len(told) > 0 {
		on = doneLine
	}
	if away := m.hiddenAway[sec.key]; away > 0 && m.mode != nextMode { // not counted there
		told = append(told, m.awayTold(away))
	}
	return told, on
}

// sectionBand: its header, on a band: glyph and name, what's hidden, then the
// count at the far right. Cut to fit: wrapped, it would take two lines.
func (m *model) sectionBand(sec section, headed, open int, told []string, width int) string {
	count := glyphs.Count(open) + " "
	name := sec.name
	if sec.glyph != "" {
		name = sec.glyph + " " + name
	}
	name = ui.Cut(name, max(width-2-ui.Width(count)-1, 1))
	room, facts := width-2-ui.Width(name)-ui.Width(count)-1, ""
	if headed >= 0 {
		facts = fitted(m.headFacts(m.visible[headed]), room-1)
		room -= ui.Width(facts)
	}
	hidden := ""
	if len(told) > 0 && room > 3 {
		hidden = ui.Cut(" · "+strings.Join(told, " · "), room)
	}
	gap := strings.Repeat(" ", max(width-2-ui.Width(name)-ui.Width(hidden)-ui.Width(facts)-ui.Width(count), 1))
	ink, faded, edge := theme.Band, theme.BandDim, theme.BandCap
	if headed >= 0 && headed == m.cursor {
		ink, faded, edge = theme.BandLit.Text, theme.BandLit.Dim, theme.BandLit.Cap
		facts = ansi.Strip(facts)
	}
	return edge.Render(glyphs.CapLeft) + ink.Bold(true).Render(name) + faded.Render(hidden+gap) + ui.Shade(facts, ui.Width(facts), faded) +
		ink.Bold(true).Render(count) + edge.Render(glyphs.CapRight)
}

func (m *model) emptyList(width, h int) []string {
	switch {
	case m.filter.Value() != "":
		hint := "esc clears the filter"
		if m.awayMatch > 0 {
			hint = m.awayTold(m.awayMatch) + " · ge: see them · " + hint
		}
		return ui.Empty(glyphs.NoMatch, "Nothing matches “"+m.filter.Value()+"”", hint, width, h)
	case m.mode == archiveMode:
		return ui.Empty(glyphs.Archive, "Nothing archived", "e on a row archives it, b snoozes it", width, h)
	case m.mode == nextMode:
		return ui.Empty(gNothing, "Nothing needs you", "", width, h)
	case m.mode == projectsMode && len(m.status.Spaces) > 0:
		return nil
	case m.mode == projectsMode:
		return ui.Empty(gNoProject, "No project under way", "", width, h)
	}
	return ui.Empty(gNothing, "All clear", "", width, h)
}

// scrollList: the selected row keeps its line as rows come and go around it,
// as far as the ends allow. Else it's kept in sight: its section's header with
// it, or two lines above.
func (m *model) scrollList(l *listLines, h int) {
	key := ""
	if r := m.selected(); r != nil {
		key = r.Key
	}
	if key != "" && key == m.pin.key && m.pin.line < h {
		want := max(l.cursor-m.pin.line, l.cursorEnd-h+1)
		m.offset = max(min(want, len(l.lines)-h), 0)
		if want > m.offset { // held back by the end: snapped again, else each redraw undoes it.
			m.snapList(l)
		}
	} else {
		top, end := l.cursorTop, max(l.cursorEnd, l.cursor)
		if m.cursor == 0 && h >= listGapMin { // the sections of no row above it, as many as fit
			top = min(top, max(l.cursor-h+2, 0))
		}
		if top = min(top, l.cursor-2); top < m.offset {
			m.offset = max(top, 0)
		}
		if end >= m.offset+h {
			m.offset = end - h + 1
		}
		m.offset = min(m.offset, max(len(l.lines)-h, 0))
		m.snapList(l)
	}
	m.pin.key, m.pin.line = key, l.cursor-m.offset
}

// snapList: the next header a line or two down: the list snaps up to it, not
// its section's last row on top, headless. Past the end if need be.
func (m *model) snapList(l *listLines) {
	for _, at := range l.headers {
		if at == m.offset {
			return
		}
		if at > m.offset && at <= m.offset+2 && at <= l.cursor {
			m.offset = at
			return
		}
	}
}

// listWindow: the lines in sight, drawn; what each is noted, for the mouse
// and the glow
func (m *model) listWindow(l *listLines, width, h int) string {
	sticky := stickyHeader(l.headers, m.offset, h)
	lines := slices.Clone(l.lines[m.offset:min(m.offset+h, len(l.lines))])
	clip := lipgloss.NewStyle().MaxWidth(width)
	fit := func(s string) string { return ui.Pad(clip.Render(s), width) }
	m.glowRows = map[int]func() string{}
	m.shownRows = make([]int, len(lines))
	for i := range lines {
		at := m.offset + i
		if i == 0 && sticky >= 0 {
			at = sticky
			lines[i] = l.lines[sticky]
		}
		row, ok := l.rowOf[at]
		if !ok {
			row = -1
		}
		m.shownRows[i] = row
		if draw := l.drawn[at]; draw != nil {
			lines[i] = draw()
			if theme.Glows() && (rowGlows(m.visible[row]) || m.verifyRuns(ownRow(m.visible[row]))) {
				m.glowRows[i] = func() string { return fit(draw()) }
			}
		}
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = fit(lines[i])
	}
	return strings.Join(lines, "\n")
}

// listGapMin: a list lower than it has no line to spare under its last row
const listGapMin = 5

// doneLine: in shownRows, a section's header saying tickets of its are
// hidden; a click shows them, as h does.
const doneLine = -2

// awayLine: telling its archived ones alone: a click goes there
const awayLine = -3

func (m *model) awayTold(n int) string {
	if m.filter.Value() == "" {
		return itoa(n) + " archived"
	} else if n == 1 {
		return "1 archived matches"
	}
	return itoa(n) + " archived match"
}

// stickyHeader: the header line pinned over the list's top (-1: none, also
// in a list too short to spare its top line).
func stickyHeader(headers []int, offset, h int) int {
	if h < 3 {
		return -1
	}
	sticky := -1
	for _, l := range headers {
		switch {
		case l < offset:
			sticky = l
		case l <= offset+2:
			return -1
		default:
			return sticky
		}
	}
	return sticky
}
