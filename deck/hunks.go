package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// þ, ß move between hunks on a diff's tab; the arrow on the hunk stays until
// scrolled off.

// jumpHunk: dir 1 on, -1 back; 2, -2: the last, the first. Within a file:
// ctrl+n, ctrl+p go file to file.
func (m *model) jumpHunk(dir int) {
	if t := m.shownTab(); t != tabDiff && t != tabPending {
		return
	}
	m.hunkJump = dir
}

// hunkTop: rows atop the window over a jumped-to hunk: its file's head.
const hunkTop = 3

// landHunk: scrolls to the hunk, atop under its file's head as far as it
// goes; none: left as it was.
func (m *model) landHunk(n, room int) bool {
	dir := m.hunkJump
	m.hunkJump = 0
	if h := m.paneHunks; len(h) > 0 && (dir == 2 || dir == -2) {
		to, scroll := h[0], 0
		if dir == 2 {
			to, scroll = h[len(h)-1], max(n-room, 0)
		}
		m.scroll = scroll
		m.hunkScroll, m.hunkWas, m.hunkOn = m.scroll, to, m.hunkTab()
		return true
	}
	from := m.scroll + hunkTop
	if at := m.hunkAt(); at >= 0 {
		from = at
	}
	to := -1
	for _, h := range m.paneHunks {
		if dir > 0 && h > from {
			to = h
			break
		}
		if dir < 0 && h < from {
			to = h
		}
	}
	if to < 0 {
		return false
	}
	m.scroll = max(min(to-hunkTop, n-room), 0)
	m.hunkScroll, m.hunkWas, m.hunkOn = m.scroll, to, m.hunkTab()
	return true
}

// shiftedLines, shiftedFiles: hunks and files a line up; the top border is
// dropped as drawn.
func shiftedLines(hunks []int) []int       { return diffMarks{hunks: hunks}.shifted(-1).hunks }
func shiftedFiles(f []fileSpan) []fileSpan { return diffMarks{files: f}.shifted(-1).files }

func (m *model) hunkTab() string {
	if r := m.selected(); r != nil {
		return r.Key + "\x00" + itoa(m.shownTab())
	}
	return ""
}

// hunkAt: the line of the hunk jumped to last; -1 once scrolled, or on
// another tab.
func (m *model) hunkAt() int {
	if m.hunkOn == "" || m.hunkOn != m.hunkTab() || m.scroll != m.hunkScroll {
		return -1
	}
	return m.hunkWas
}

// hunkShown: the hunk the arrow's on: the one jumped to last, else the first
// in sight, not under a pinned file head. -1: none.
func (m *model) hunkShown(from, to int) int {
	if at := m.hunkAt(); at >= 0 {
		return at
	}
	for _, h := range m.paneHunks {
		if h >= to {
			break
		}
		if h >= from && (from == 0 || h-from >= hunkTop) {
			return h
		}
	}
	return -1
}

// hunkArrow: a copy, so the tab's built lines are left alone; an arrow over
// the card's left border.
func hunkArrow(lines []string, start, at int) []string {
	i := at - start
	if at < 0 || i < 0 || i >= len(lines) || start > 0 && i < 3 || !strings.HasPrefix(ansi.Strip(lines[i]), "│") {
		return lines
	}
	lines = append([]string(nil), lines...)
	lines[i] = accent.Render(gHunk) + ansi.Cut(lines[i], 1, w(lines[i]))
	return lines
}

// diffBuilt: built again only when what it's drawn from changes: a large one
// takes 100ms, held j would pile up.
func (m *model) diffBuilt(r *board.Row, tab, width int, d *rowDiff, threads []thread, view codeView) []string {
	k := tabKey{gen: m.paints, tab: tab, width: width, row: r.Key, minute: m.now.Unix() / 60, full: m.full(),
		diff: d, drawn: diffDrawn(d, threads, m.lookSince, view)}
	lines, stops := m.builtOn(k, func() ([]string, []stop) {
		lines, stops, marks := diffTabHunks(d, threads, width, m.now, m.lookSince, view)
		m.tabCache.marks = marks
		return lines, stops
	})
	if tab == tabDiff || tab == tabPending { // the Pending tab's: notes
		m.paneStops = stops
	}
	marks := m.tabCache.marks
	m.paneHunks, m.paneFiles = marks.hunks, marks.files
	m.focusSwitch(r, tab)
	if m.full() {
		lines = m.focusOn(r, tab, lines, stops, marks, width)
	} else {
		m.focusTab, m.drawnSpans, m.drawnHunks, m.drawnNoise = "", marks.files, marks.hunks, marks.hidden
	}
	if m.filePick != "" && m.filePick == m.hunkTab() { // ctrl+t off it: its files to pick, now known
		m.filePick = ""
		m.pickFile(r)
	}
	return lines
}

// diffDrawn: the key of what diffTabHunks draws d from: its threads, its
// files as view lays them out, its width, the time and the colors.
func diffDrawn(d *rowDiff, threads []thread, seen time.Time, view codeView) string {
	entries, hidden := codeLayout(d, threads, view)
	return fmt.Sprintf("%#v %v %v %v %v %v %v %d %v %v", threads, entries, hidden, view.hideNoise, view.focus,
		view.noise != nil, view.specs != nil, seen.UnixNano(), view.marked, view.slid)
}
