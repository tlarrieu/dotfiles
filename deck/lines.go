package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Line mode: c on a pull request's Code tab, full screen, a file shown (a
// file at a time, see focus.go): a cursor on its code's lines, from the
// marked hunk's first (the one in sight else, see hunkShown), to comment
// on one, or a range (v), as a draft of my pending review (v off the
// mode submits them). j k a line down, up (the
// view following), h l the old code's side, the new's (split, see
// split.go); þ ß the next hunk's first line, the previous one's; ctrl+n
// ctrl+p the next file, the previous one (as ever), on its first line; k
// over its first line, its head: the whole file's (a comment on it, as
// GitHub has them, no range from there, see onFile). j k onto the
// comments under a line too, each in turn (framed, as comment mode's, see
// talk.go): c on one answered (mine: edited, see answerStop), x its thread
// resolved, it hidden, my draft deleted (see talkX). v a range from the
// line (across hunks, sides: GitHub takes both; j k over its
// lines alone), v again to drop it; c on a line, a range: a new comment
// on them, its box right under the line (the range's last, see
// talkbox.go), sent as a draft of my pending review (see draftLines); esc:
// the range dropped, else the mode left

// lineRef: a line of the diff as GitHub has it: its side (LEFT: the old
// code's, a removed line; RIGHT: the new code's, added or kept), its
// number there
type lineRef struct {
	side string
	num  int
}

// codeRow: a row of a diff's code, as its tab has it: its line there (see
// diffMarks.codes), its file, its hunk (among the tab's), its lines: the
// old code's on its left, the new's on its right (unified: one of them,
// the whole row's; split: either, both). Its file's head (file): the whole
// file's, no lines (its ref: none), no hunk (-1)
type codeRow struct {
	at, hunk    int
	path        string
	split, file bool
	left, right lineRef
	texts       []rowText // as searched (see searchdiff.go), till they're its marks'
}

// ref: c's line on its right (the new code's), else its left; the other
// when that one's blank
func (c codeRow) ref(right bool) lineRef {
	if right && c.right.side != "" || c.left.side == "" {
		return c.right
	}
	return c.left
}

// lineCursor: line mode's cursor, on the row's tab, the file at path: the
// code's row it's on (among paneCodes; on a comment under it: that's key,
// see stop.key), on its right (split), the range's other end (-1: none),
// its side; to scroll to, as drawn next
type lineCursor struct {
	row, path   string
	tab, at     int
	stop        string
	right       bool
	anchor      int
	anchorRight bool
	follow      bool
}

// lineOn: whether line mode's on, its cursor on the file shown (another
// one since, ctrl+n say: its first line); off once its row, its tab, a
// file at a time are no more
func (m *model) lineOn() bool {
	c := m.lines
	if c == nil {
		return false
	}
	r := m.selected()
	if r == nil || r.Key != c.row || m.shownTab() != c.tab || !m.focused() || m.peekOn != nil || m.focusAt < 0 {
		m.lines = nil
		return false
	}
	if path := m.focusSpans[m.focusAt].path; path != c.path {
		c.path, c.at, c.anchor, c.follow, c.stop = path, firstCode(m.paneCodes), -1, true, ""
	}
	if len(m.paneCodes) == 0 {
		return false
	}
	c.at = max(min(c.at, len(m.paneCodes)-1), 0)
	c.anchor = min(c.anchor, len(m.paneCodes)-1)
	return true
}

// lineStop: the comment the cursor's on (ok false: a line; its comment
// gone since, the line it was under)
func (m *model) lineStop() (stop, bool) {
	c := m.lines
	if c.stop == "" {
		return stop{}, false
	}
	for _, s := range m.paneStops {
		if s.key == c.stop {
			return s, true
		}
	}
	c.stop = ""
	return stop{}, false
}

// lineStep: the cursor on what's next down (dir 1), up (-1): a line, a
// comment under one (a range's: lines alone), whichever's nearest; at an
// end, where it is
func (m *model) lineStep(dir int) {
	c := m.lines
	here := m.paneCodes[c.at].at
	if s, ok := m.lineStop(); ok {
		here = s.from
	}
	best, row, key := -1, -1, ""
	nearer := func(at int) bool {
		return (at-here)*dir > 0 && (best < 0 || (at-here)*dir < (best-here)*dir)
	}
	for i, code := range m.paneCodes {
		if nearer(code.at) {
			best, row, key = code.at, i, ""
		}
	}
	if c.anchor < 0 {
		for _, s := range m.paneStops {
			if s.key != "" && nearer(s.from) {
				best, row, key = s.from, -1, s.key
			}
		}
	}
	switch {
	case best < 0:
		return
	case row >= 0:
		c.at, c.stop = row, ""
	default: // (on a comment: the line it's under, the last over it)
		c.stop = key
		for i, code := range m.paneCodes {
			if code.at < best {
				c.at = i
			}
		}
	}
	c.follow = true
}

// firstCode: the first of codes on a line (past its file's head; none:
// the head)
func firstCode(codes []codeRow) int {
	for i, c := range codes {
		if !c.file {
			return i
		}
	}
	return 0
}

// enterLines: c on a pull request's Code tab, full screen: line mode on,
// on the marked hunk's first line (else the first in sight)
func (m *model) enterLines(r *board.Row) tea.Cmd {
	if !m.focused() || !m.linesHere(r) {
		return nil
	}
	if m.focusAt < 0 || len(m.paneCodes) == 0 {
		m.say("No lines to comment on here")
		return nil
	}
	at, from := -1, m.paneFrom+m.paneDrop
	if h := m.hunkShown(m.paneFrom, m.paneTo); h >= 0 {
		from = h + m.paneDrop
	}
	if s := &m.search; s.query != "" && s.at >= 0 && s.at < len(s.hits) { // (on the match I'm on, in sight)
		if at := s.hits[s.at].spans[0].line; at >= m.paneFrom && at < m.paneTo {
			from = at + m.paneDrop
		}
	}
	for i, c := range m.paneCodes {
		if c.at >= from && !c.file {
			at = i
			break
		}
	}
	if at < 0 {
		at = firstCode(m.paneCodes)
	}
	m.talk = nil
	m.lines = &lineCursor{row: r.Key, tab: m.shownTab(), path: m.focusSpans[m.focusAt].path, at: at,
		right: true, anchor: -1, follow: true}
	return nil
}

// lineKey: a key in line mode (ok: taken)
func (m *model) lineKey(k string) (tea.Cmd, bool) {
	if !m.lineOn() {
		return nil, false
	}
	if tabOfKey(k) >= 0 { // (a tab by its kind: the mode left, see showTabKind)
		return nil, false
	}
	c, codes := m.lines, m.paneCodes
	on, onStop := m.lineStop()
	switch k {
	case "é", "?", "n", "N": // (searched: the cursor on the match, see cursorTo)
		return nil, false
	case "ctrl+d", "ctrl+u", "h", "left", "l", "right", "þ", "ß": // (from the line it's under)
		c.stop = ""
	}
	switch k {
	case "esc":
		if c.anchor >= 0 {
			c.anchor = -1
		} else {
			m.lines = nil
		}
	case "G": // the last line (gg the first row, its file's head: see model's chords); a range's end along
		c.at, c.stop, c.follow = len(codes)-1, "", true
	case "j", "down":
		m.lineStep(1)
	case "k", "up":
		m.lineStep(-1)
	case "ctrl+d", "ctrl+u": // as in vim: the code half a page on, the cursor as many lines (to a line of code there)
		dir := map[string]int{"ctrl+d": 1, "ctrl+u": -1}[k]
		half := max(m.listHeight()/2, 1)
		m.scroll = max(m.scroll+dir*half, 0)
		c.at, c.follow = halfLines(codes, c.at, dir*half), true
	case "h", "left":
		c.right = false
	case "l", "right":
		c.right = true
	case "þ", "ß": // (the next hunk's first line, the previous one's)
		hunk := codes[c.at].hunk
		to := c.at
		if k == "þ" {
			for i := c.at; i < len(codes); i++ {
				if codes[i].hunk != hunk {
					to = i
					break
				}
			}
		} else {
			first := c.at
			for first > 0 && codes[first-1].hunk == hunk {
				first--
			}
			to = first
			if first == c.at && first > 0 { // (on its first: the previous one's)
				to = first - 1
				for to > 0 && codes[to-1].hunk == codes[first-1].hunk {
					to--
				}
			}
		}
		c.at, c.follow = to, true
	case "v":
		if c.anchor >= 0 {
			c.anchor = -1
		} else if onStop {
			m.say("A comment: no range from it")
		} else if codes[c.at].file {
			m.say("The whole file: no range from it")
		} else {
			c.anchor, c.anchorRight = c.at, c.right
		}
	case "c":
		r := m.selected()
		if r == nil || m.busyOn(r) {
			return nil, true
		}
		switch {
		case onStop && on.note > 0:
			return m.rewriteNote(r, on.note), true
		case onStop:
			return m.answerStop(r, on), true
		}
		return m.writeLines(r), true
	case "x":
		r := m.selected()
		switch {
		case r == nil || m.busyOn(r):
		case onStop && on.note > 0:
			m.dropNote(r, on.note)
		case onStop:
			return m.talkX(r, on), true
		default:
			m.say("x on a comment: j onto it")
		}
	case "i": // (my notes on a work, unsent: them sent, the mode left once they are; esc on its message, still on: see worknotes.go)
		r := m.selected()
		if r == nil || m.unsentNotes(r) == 0 || m.busyOn(r) {
			return nil, true
		}
		return m.sendNotes(r), true
	case "ctrl+n", "ctrl+p", "ctrl+t", "ctrl+k", "w": // (on to another file: its first line, see lineOn)
		return nil, false
	case "t": // (neovim on the cursor's line, see nvim.go)
		return nil, false
	case "g": // (gg's first: the first row, see model's chords)
		return nil, false
	default:
		return nil, !strings.HasPrefix(k, "ctrl+") && k != "tab" && k != "shift+tab" // (the pane's others: not in the mode)
	}
	if c.anchor >= 0 && codes[c.at].file { // (a range: of lines alone, its file's head left out)
		c.at = min(c.at+1, len(codes)-1)
	}
	return nil, true
}

// halfLines: the row among codes lines (on screen) from at's, as far
// as goes without going past them (a row on at least, the ends kept)
func halfLines(codes []codeRow, at, lines int) int {
	from, target := at, codes[at].at+lines
	if lines > 0 {
		for to := at + 1; to < len(codes) && (to == from+1 || codes[to].at <= target); to++ {
			at = to
		}
	} else {
		for to := at - 1; to >= 0 && (to == from-1 || codes[to].at >= target); to-- {
			at = to
		}
	}
	return at
}

// lineRange: the cursor's lines: its row's, else the range's from first
// to last (rows among paneCodes; their sides' lines)
func (m *model) lineRange() (from, to int, first, last lineRef) {
	c := m.lines
	from, to = c.at, c.at
	fromRight, toRight := c.right, c.right
	if c.anchor >= 0 {
		if c.anchor < c.at {
			from, fromRight = c.anchor, c.anchorRight
		} else {
			to, toRight = c.anchor, c.anchorRight
		}
	}
	return from, to, m.paneCodes[from].ref(fromRight), m.paneCodes[to].ref(toRight)
}

// linesSaid: lines first to last as a heading tells them (the old code's
// told so)
func linesSaid(first, last lineRef) string {
	if last.side == "" {
		return "the whole file"
	}
	at := func(l lineRef) string {
		if l.side == "LEFT" {
			return itoa(l.num) + " (old)"
		}
		return itoa(l.num)
	}
	if first == last {
		return "line " + at(first)
	}
	return "lines " + at(first) + " to " + at(last)
}

// writeLines: c on a line in line mode (a range): a new comment on its
// lines, its box right under the line (the range's last, see talkbox.go;
// @-mentions too), sent as a draft (see draftLines); one not taken before
// on them back in it
func (m *model) writeLines(r *board.Row) tea.Cmd {
	_, to, first, last := m.lineRange()
	return m.linesBox(r, m.lines.path, to, first, last)
}

// linesBox: the box for a comment on path's lines first to last, under
// the tab's code row to (writeLines'; its draft's again, see reopenDraft)
func (m *model) linesBox(r *board.Row, path string, to int, first, last lineRef) tea.Cmd {
	said := linesSaid(first, last)
	if tab := m.shownTab(); m.notesHere(r, tab) { // (a work's: a note, kept here, see worknotes.go)
		b := &talkBox{row: r.Key, tab: tab, key: said, code: to, path: path, first: first, last: last, note: true}
		cmd := m.openText(path+", "+said, "a note for the agent, in markdown", func(text string) tea.Cmd {
			if strings.TrimSpace(text) != "" {
				m.saveNote(r, tab, path, first, last, text)
			}
			return nil
		})
		if m.ask != nil {
			m.ask.lead = dim.Render("note on ")
			m.boxIn(m.ask, b)
		}
		return cmd
	}
	b := &talkBox{row: r.Key, tab: m.shownTab(), key: said, code: to, path: path, first: first, last: last}
	cmd := m.openText(path+", "+said, "a comment, in markdown", func(text string) tea.Cmd {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return m.draftLines(r, path, first, last, text, *b)
	})
	if m.ask == nil {
		return cmd
	}
	m.ask.lead = dim.Render("comment on ")
	m.boxIn(m.ask, b)
	people, read := m.mentionsFor(r)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// draftLines: text, a comment on path's lines first to last, in my
// pending review (github_draft_comment, on the commit the diff is of: see
// rowDiff.head), shown at once as my drafts are; not taken (pushed to
// since, an older review pending): told why, taken back, kept to write
// again (its box's draft, see writeLines)
func (m *model) draftLines(r *board.Row, path string, first, last lineRef, text string, box talkBox) tea.Cmd {
	pr := detailRow(r)
	d := m.diffs[diffKey(r)]
	if d == nil || d.head == "" {
		m.warn("%s: its diff's commit not known: fetch it again (R)", pr.Label())
		m.keepUnsent(box, text)
		return nil
	}
	side, start, line := last.side, "", itoa(last.num)
	if last.side == "" { // (the whole file's, see onFile)
		line = ""
	}
	if first != last {
		start = itoa(first.num)
		if first.side != last.side {
			side = first.side + ":" + last.side
		}
	}
	t := thread{Path: path, Line: last.num, Side: last.side, Body: text, At: m.now, Draft: true, Mine: true,
		Author: m.myAuthor(r)}
	if first != last && first.side == last.side {
		t.Start = first.num
	}
	if m.lines != nil {
		m.lines.anchor = -1
	}
	return m.talkChange(r, func(d *detail) { d.Threads = append(d.Threads, t) }, func(d *detail) {
		for i := len(d.Threads) - 1; i >= 0; i-- {
			if d.Threads[i].Draft && d.Threads[i].Path == path && d.Threads[i].Body == text && d.Threads[i].ID == "" {
				d.Threads = append(d.Threads[:i], d.Threads[i+1:]...)
				break
			}
		}
		m.keepUnsent(box, text)
	}, "github_draft_comment", pr.Repo, itoa(pr.Number), d.head, path, side, start, line, text)
}

// myAuthor: how my comments on r's pull request are signed (a thread of
// mine's author), as its drafts show me
func (m *model) myAuthor(r *board.Row) string {
	if d := m.details[detailKey(r)]; d != nil {
		for _, t := range d.Threads {
			if t.Mine && t.Author != "" {
				return t.Author
			}
		}
	}
	return "me"
}

// lineFrame: content (the tab's, as the pane has it), the cursor's rows
// shaded (a split row's side alone, the range's ends; on its file's head,
// its name in the accent instead); the cursor's row
// to scroll to (-1: none)
func (m *model) lineFrame(content []string) ([]string, int) {
	if !m.lineOn() {
		return content, -1
	}
	c := m.lines
	out := append([]string(nil), content...)
	if s, ok := m.lineStop(); ok { // (on a comment: it framed, as comment mode's)
		framed(out, s)
		follow := -1
		if c.follow {
			c.follow, follow = false, s.from
		}
		return out, follow
	}
	from, to, _, _ := m.lineRange()
	back := sgrOf(cursorRow)
	for i := from; i <= to; i++ {
		row := m.paneCodes[i]
		if row.at < 0 || row.at >= len(out) {
			continue
		}
		line := out[row.at]
		if row.file { // (its head: its name in the accent, bold, the row as it is)
			if on := sgrOf(bold); on != "" {
				out[row.at] = strings.Replace(line, on, sgrOf(accent.Bold(true)), 1)
			}
			continue
		}
		width := w(line)
		inner := width - 4
		l, r := 2, 2+inner
		if row.split && row.left.side != "" && row.right.side != "" && (i == c.at || i == c.anchor) {
			right := c.right
			if i == c.anchor && i != c.at {
				right = c.anchorRight
			}
			lw := (inner - splitSepW) / 2
			if right {
				l = 2 + lw + splitSepW
			} else {
				r = 2 + lw
			}
		}
		out[row.at] = backCols(line, l, r, back)
	}
	follow := -1
	if c.follow {
		c.follow = false
		follow = m.paneCodes[c.at].at
	}
	return out, follow
}

// backCols: line, its columns from to on the background set (an SGR
// sequence: none, as it is), over its own (theirs set again after each
// of its sequences), their colors kept
func backCols(line string, from, to int, set string) string {
	width := w(line)
	to = min(to, width)
	if set == "" || from >= to {
		return line
	}
	mid := sgrSeq.ReplaceAllStringFunc(cutCols(line, from, to), func(s string) string { return s + set })
	return cutCols(line, 0, from) + set + mid + "\x1b[0m" + cutCols(line, to, width)
}

// lineScroll: the window's top (scroll, room high, top rows pinned over
// it), row in sight, a few lines from its edges
func lineScroll(scroll, row, room, top int) int {
	const margin = 2
	if row < scroll+top+margin {
		return max(row-top-margin, 0)
	}
	if row > scroll+room-1-margin {
		return row - room + 1 + margin
	}
	return scroll
}
