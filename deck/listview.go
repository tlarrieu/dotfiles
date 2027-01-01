package main

import (
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) viewList(width int) string {
	h := m.listHeight()
	c := m.settled(m.measure(), width)
	var lines []string
	cursorLine := 0
	// The cursor's row's top: its section's header's first line, the row
	// heading its section, else its own
	cursorTop, blockTop := 0, -1
	cursorEnd := -1 // to have in sight with it: the list's end
	m.rowLines = m.rowLines[:0]
	var headers []int
	rowOf := map[int]int{}
	// Only the lines in sight are drawn: a row's lines are most of the
	// frame's work.
	drawn := map[int]func() string{}
	// With none at all: why is said.
	for _, sec := range m.sections() {
		// n: its rows, counted; a closed ticket shown faded isn't open.
		n, open := 0, 0
		headed := -1 // its own row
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
		// Its closed tickets hidden, others', a project's not mine: said so in
		// its header
		done, taken, folded := m.hiddenDone[sec.key], m.hiddenTaken[sec.key], m.hiddenOpen[sec.key]
		away := m.hiddenAway[sec.key]
		if m.mode == nextMode { // not counted there
			away = 0
		}
		if headed < 0 && (n == 0 && done+taken+folded+away == 0 || m.mode == projectsMode) {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		var told []string
		if folded > 0 {
			told = append(told, fmt.Sprintf("%d open", folded))
		}
		if done > 0 {
			told = append(told, fmt.Sprintf("%d done", done))
		}
		if taken > 0 {
			told = append(told, fmt.Sprintf("%d taken", taken))
		}
		on := awayLine
		if len(told) > 0 {
			on = doneLine
		}
		if away > 0 {
			told = append(told, m.awayTold(away))
		}
		// On a band: glyph and name, what's hidden, then the count at the far
		// right. Cut to fit: wrapped, the header would take two lines.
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
		blockTop = len(lines)
		headers = append(headers, len(lines))
		if headed >= 0 {
			m.rowLines = append(m.rowLines, len(lines))
			on = headed
			if headed == m.cursor {
				cursorLine, cursorTop = len(lines), len(lines)
				ink, faded, edge = theme.BandLit.Text, theme.BandLit.Dim, theme.BandLit.Cap
				facts = ansi.Strip(facts)
			}
		}
		if headed >= 0 || len(told) > 0 {
			rowOf[len(lines)] = on
		}
		lines = append(lines, edge.Render(glyphs.CapLeft)+ink.Bold(true).Render(name)+faded.Render(hidden+gap)+ui.Shade(facts, ui.Width(facts), faded)+ink.Bold(true).Render(count)+edge.Render(glyphs.CapRight))
		if n > 0 {
			lines = append(lines, "")
		}
		for i, r := range m.visible {
			if r.Head != nil || m.sectionKey(r) != sec.key {
				continue
			}
			if i == m.cursor {
				cursorLine, cursorTop = len(lines), len(lines)
				if blockTop >= 0 {
					cursorTop = blockTop
				}
			}
			blockTop = -1
			m.rowLines = append(m.rowLines, len(lines))
			drawn[len(lines)] = func() string { return m.lit(m.row(r, c, width, i == m.cursor), i == m.cursor) }
			lines = append(lines, "")
			rowOf[len(lines)-1] = i
		}
	}
	switch {
	case len(m.visible) > 0 && h >= listGapMin:
		// The end clear of the bottom line, scrolled to with the last row:
		// sections without one may follow, no cursor to reach them. That row
		// still in sight, under its header
		if m.cursor == len(m.visible)-1 {
			cursorEnd = max(cursorEnd, min(len(lines), cursorLine+h-3))
		}
		lines = append(lines, "")
	case len(m.visible) > 0:
	case m.filter.Value() != "":
		hint := "esc clears the filter"
		if m.awayMatch > 0 {
			hint = m.awayTold(m.awayMatch) + " · ge: see them · " + hint
		}
		lines = append(lines, ui.Empty(glyphs.NoMatch, "Nothing matches “"+m.filter.Value()+"”", hint, width, h)...)
	case m.mode == archiveMode:
		lines = append(lines, ui.Empty(glyphs.Archive, "Nothing archived", "e on a row archives it, b snoozes it", width, h)...)
	case m.mode == nextMode:
		lines = append(lines, ui.Empty(gNothing, "Nothing needs you", "", width, h)...)
	case m.mode == projectsMode && len(m.status.Spaces) > 0:
	case m.mode == projectsMode:
		lines = append(lines, ui.Empty(gNoProject, "No project under way", "", width, h)...)
	default:
		lines = append(lines, ui.Empty(gNothing, "All clear", "", width, h)...)
	}
	// The selected row keeps its line as rows come and go around it, as far
	// as the ends allow. Else it's kept in sight: its section's header with
	// it, or two lines above.
	key := ""
	if r := m.selected(); r != nil {
		key = r.Key
	}
	// The next header a line or two down: the list snaps up to it, not its
	// section's last row on top, headless. Past the end if need be.
	snap := func() {
		for _, l := range headers {
			if l == m.offset {
				return
			}
			if l > m.offset && l <= m.offset+2 && l <= cursorLine {
				m.offset = l
				return
			}
		}
	}
	if key != "" && key == m.pin.key && m.pin.line < h {
		want := max(cursorLine-m.pin.line, cursorEnd-h+1)
		m.offset = max(min(want, len(lines)-h), 0)
		if want > m.offset { // held back by the end: snapped again, else each redraw undoes it.
			snap()
		}
	} else {
		if m.cursor == 0 && h >= listGapMin { // the sections of no row above it, as many as fit
			cursorTop = min(cursorTop, max(cursorLine-h+2, 0))
		}
		if top := min(cursorTop, cursorLine-2); top < m.offset {
			m.offset = max(top, 0)
		}
		if cursorEnd = max(cursorEnd, cursorLine); cursorEnd >= m.offset+h {
			m.offset = cursorEnd - h + 1
		}
		m.offset = min(m.offset, max(len(lines)-h, 0))
		snap()
	}
	m.pin.key, m.pin.line = key, cursorLine-m.offset
	sticky := stickyHeader(headers, m.offset, h)
	stuck := ""
	if sticky >= 0 {
		stuck = lines[sticky]
	}
	lines = lines[m.offset:min(m.offset+h, len(lines))]
	clip := lipgloss.NewStyle().MaxWidth(width)
	fit := func(l string) string { return ui.Pad(clip.Render(l), width) }
	m.glowRows = map[int]func() string{}
	for i := range lines {
		if draw := drawn[m.offset+i]; draw != nil {
			lines[i] = draw()
			if at, ok := rowOf[m.offset+i]; ok && at >= 0 && (i > 0 || sticky < 0) && theme.Glows() && (rowGlows(m.visible[at]) || m.verifyRuns(ownRow(m.visible[at]))) {
				m.glowRows[i] = func() string { return fit(draw()) }
			}
		}
	}
	if sticky >= 0 {
		lines[0] = stuck
	}
	m.shownRows = make([]int, len(lines))
	for i := range lines {
		m.shownRows[i] = -1
		at := m.offset + i
		if i == 0 && sticky >= 0 {
			at = sticky
		}
		if r, ok := rowOf[at]; ok {
			m.shownRows[i] = r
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
