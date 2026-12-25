package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Hunk jumps: full screen (beside the list, þ, ß move from row to row
// needing me, or whose agent is idle), on a diff's tab (Code, Pending), þ the next hunk, ß the
// previous one, atop the window, under its file's head (gg, G: the
// first, the last, the window at its top, its end): the first one past
// the window's top, the last one before it (from the last one jumped to, nothing scrolled
// since: the window at the end, centering none), an arrow on it (the
// card's border, its first line) till scrolled off. Their lines as the tab
// was built (see diffTabHunks), the jump made as the pane is drawn next
// (see paneBody), the file's head pinned over it still

// jumpHunk: a hunk jump asked (dir: 1 on, -1 back; 2, -2: the last,
// the first), on a diff's tab. A file at a time (see focus.go): within
// it, none further: nothing (ctrl+n, ctrl+p go file to file)
func (m *model) jumpHunk(dir int) {
	if t := m.shownTab(); t != tabDiff && t != tabPending {
		return
	}
	m.hunkJump = dir
}

// hunkTop: the rows atop the window over a hunk jumped to: its file's
// head (its border, its name, its rule; pinned there, see stickyHead)
const hunkTop = 3

// landHunk: the jump asked made, in content n lines long shown room
// high: scrolled to its hunk, atop under its file's head (as far as it
// goes); none that way: left as it was
func (m *model) landHunk(n, room int) bool {
	dir := m.hunkJump
	m.hunkJump = 0
	if h := m.paneHunks; len(h) > 0 && (dir == 2 || dir == -2) { // (the window at its edge already, see detailEdge)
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

// shiftedLines, shiftedFiles: a diff's hunks, files, a line up (the
// tab's first, its top border, dropped as drawn: see paneBody)
func shiftedLines(hunks []int) []int       { return diffMarks{hunks: hunks}.shifted(-1).hunks }
func shiftedFiles(f []fileSpan) []fileSpan { return diffMarks{files: f}.shifted(-1).files }

// hunkTab: the tab shown, its row's, as a hunk jump keeps it
func (m *model) hunkTab() string {
	if r := m.selected(); r != nil {
		return r.Key + "\x00" + itoa(m.shownTab())
	}
	return ""
}

// hunkAt: the hunk jumped to last, its first line (-1: none, scrolled
// since, another tab)
func (m *model) hunkAt() int {
	if m.hunkOn == "" || m.hunkOn != m.hunkTab() || m.scroll != m.hunkScroll {
		return -1
	}
	return m.hunkWas
}

// hunkShown: the hunk the arrow's on, in the window (lines from, to):
// the one jumped to last (see hunkAt), else the window's first one in
// sight, not under a file's head pinned (-1: none in sight)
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

// hunkArrow: lines (content[start:], as shown), the line at, a card's, an
// arrow over its left border (see hunkAt; not shown, under a file's head
// pinned: as they are). A copy (lines: the tab's as built, maybe)
func hunkArrow(lines []string, start, at int) []string {
	i := at - start
	if at < 0 || i < 0 || i >= len(lines) || start > 0 && i < 3 || !strings.HasPrefix(ansi.Strip(lines[i]), "│") {
		return lines
	}
	lines = append([]string(nil), lines...)
	lines[i] = accent.Render(gHunk) + ansi.Cut(lines[i], 1, w(lines[i]))
	return lines
}

// diffBuilt: d's tab, its threads' on it, as view shows it (see
// diffTabHunks), its hunks kept with its lines (see paneHunks,
// paneFiles); full screen, a file of it (see focus.go). Built again only
// once what it's drawn from changed (not on each key, each message, as
// tabBuilt: a large one takes 100ms, j held piling up)
func (m *model) diffBuilt(r *board.Row, tab, width int, d *rowDiff, threads []thread, view codeView) []string {
	k := tabKey{gen: m.paints, tab: tab, width: width, row: r.Key, minute: m.now.Unix() / 60, full: m.full(),
		diff: d, drawn: diffDrawn(d, threads, m.lookSince, view)}
	lines, stops := m.builtOn(k, func() ([]string, []stop) {
		lines, stops, marks := diffTabHunks(d, threads, width, m.now, m.lookSince, view)
		m.tabCache.marks = marks
		return lines, stops
	})
	if tab == tabDiff || tab == tabPending { // (the Pending tab's: notes, see worknotes.go)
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
	if m.filePick != "" && m.filePick == m.hunkTab() { // (ctrl+t off it: its files to pick, now known)
		m.filePick = ""
		m.pickFile(r)
	}
	return lines
}

// diffDrawn: what diffTabHunks draws d from, but d, its width, the time
// and the colors (see model.paints), as a key: its threads, its files as
// view lays them out
func diffDrawn(d *rowDiff, threads []thread, seen time.Time, view codeView) string {
	entries, hidden := codeLayout(d, threads, view)
	return fmt.Sprintf("%#v %v %v %v %v %v %v %d %v %v", threads, entries, hidden, view.hideNoise, view.focus,
		view.noise != nil, view.specs != nil, seen.UnixNano(), view.marked, view.slid)
}
