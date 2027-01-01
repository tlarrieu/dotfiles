package main

import (
	"deck/board"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// lineRef: a line as GitHub has it: side LEFT (old code) or RIGHT (new, kept
// or added).
type lineRef struct {
	side string
	num  int
}

// codeRow: a file's head has no lines, no ref, hunk -1.
type codeRow struct {
	at, hunk    int
	path        string
	split, file bool
	left, right lineRef
	texts       []ui.RowText
}

func (c codeRow) ref(right bool) lineRef {
	if right && c.right.side != "" || c.left.side == "" {
		return c.right
	}
	return c.left
}

// lineCursor: line mode's cursor: its row among paneCodes, its side in
// split, the range's other end (-1: none).
type lineCursor struct {
	row, path   string
	tab, at     int
	stop        string
	right       bool
	anchor      int
	anchorRight bool
	follow      bool
	agent       bool // c writes a note to the agent; else a comment on GitHub
}

// lineOn: whether line mode's on; off once its row, its tab or its file
// goes.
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

// lineStop: the comment the cursor's on; ok false: a line, or its comment
// gone since.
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

// lineStep: dir 1 down, -1 up, to the nearest line or comment; at an end, it
// stays.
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
	default:
		c.stop = key
		for i, code := range m.paneCodes {
			if code.at < best {
				c.at = i
			}
		}
	}
	c.follow = true
}

// firstCode: the first of codes past the file's head; the head if none.
func firstCode(codes []codeRow) int {
	for i, c := range codes {
		if !c.file {
			return i
		}
	}
	return 0
}

// linesTo: who c (other: C) starts talking to about r's code: about mine, its
// agent (GitHub); about someone else's, GitHub (an agent, once some of it is
// changed here). why: neither
func (m *model) linesTo(r *board.Row, other bool) (agent bool, why string) {
	pr, notes := diffPR(r), m.notesHere(r, m.shownTab())
	switch {
	case pr == nil && other:
		return false, "No pull request to comment on: c, a note to its agent"
	case pr == nil:
		return true, ""
	case !minePR(pr):
		return other && notes && m.checkedOut(r) != nil, ""
	case !other && !notes && m.notesKey(r) != "":
		return false, "Its checkout is behind GitHub: no notes for its agent (C: a comment on GitHub)"
	case !other && !notes:
		return false, "Checked out nowhere here: no notes for an agent (C: a comment on GitHub)"
	}
	return !other, ""
}

func (m *model) enterLines(r *board.Row, other bool) tea.Cmd {
	if !m.focused() || !m.linesHere(r) {
		return nil
	}
	agent, why := m.linesTo(r, other)
	if why != "" {
		m.say("%s", why)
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
	if s := &m.search; s.Query != "" && s.At >= 0 && s.At < len(s.Hits) {
		if at := s.Hits[s.At].Spans[0].Line; at >= m.paneFrom && at < m.paneTo {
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
		right: true, anchor: -1, follow: true, agent: agent}
	return nil
}

// lineKey: ok false: not line mode's key.
func (m *model) lineKey(k string) (tea.Cmd, bool) {
	if !m.lineOn() {
		return nil, false
	}
	if tabOfKey(k) >= 0 {
		return nil, false
	}
	c, codes := m.lines, m.paneCodes
	on, onStop := m.lineStop()
	switch k {
	case "é", "?", "n", "N":
		return nil, false
	case "ctrl+d", "ctrl+u", "h", "left", "l", "right", "þ", "ß":
		c.stop = ""
	}
	switch k {
	case "esc":
		if c.anchor >= 0 {
			c.anchor = -1
		} else {
			m.lines = nil
		}
	case "G": // G: the last line. gg: the first row, its file's head.
		c.at, c.stop, c.follow = len(codes)-1, "", true
	case "j", "down":
		m.lineStep(1)
	case "k", "up":
		m.lineStep(-1)
	case "ctrl+d", "ctrl+u":
		dir := map[string]int{"ctrl+d": 1, "ctrl+u": -1}[k]
		half := max(m.listHeight()/2, 1)
		m.scroll = max(m.scroll+dir*half, 0)
		c.at, c.follow = halfLines(codes, c.at, dir*half), true
	case "h", "left":
		c.right = false
	case "l", "right":
		c.right = true
	case "þ", "ß":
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
			if first == c.at && first > 0 {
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
	case "i": // the mode left once they're sent
		r := m.selected()
		if r == nil || m.unsentNotes(r) == 0 || m.busyOn(r) {
			return nil, true
		}
		return m.sendNotes(r), true
	case "w", "t", "g":
		return nil, false
	default:
		return nil, !strings.HasPrefix(k, "ctrl+") && k != "tab" && k != "shift+tab" // other keys: the pane's.
	}
	if c.anchor >= 0 && codes[c.at].file { // a range: lines alone, its file's head left out.
		c.at = min(c.at+1, len(codes)-1)
	}
	return nil, true
}

// halfLines: the row lines down from at, within codes.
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

// lineRange: the cursor's lines: its row's, else the range's from first to
// last.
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

// linesSaid: as a heading tells them; old-code lines say so.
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

// writeLines: c on a range in line mode opens a new comment under its last
// line. A draft not taken before is back in its box.
func (m *model) writeLines(r *board.Row) tea.Cmd {
	_, to, first, last := m.lineRange()
	return m.linesBox(r, m.lines.path, to, first, last, m.lines.agent)
}

func (m *model) linesBox(r *board.Row, path string, to int, first, last lineRef, note bool) tea.Cmd {
	said, tab := linesSaid(first, last), m.shownTab()
	if note { // kept here
		b := &talkBox{row: r.Key, tab: tab, key: said, code: to, path: path, first: first, last: last, note: true}
		cmd := m.openText(path+", "+said, "a note for the agent, in markdown", func(text string) tea.Cmd {
			if strings.TrimSpace(text) != "" {
				m.saveNote(r, tab, path, first, last, text)
			}
			return nil
		})
		if m.ask != nil {
			m.ask.lead = theme.Dim.Render("note on ")
			m.boxIn(m.ask, b)
		}
		return cmd
	}
	at, from, upto, why := m.onGitHub(r, tab, path, first, last)
	if why != "" {
		m.say("%s", why)
		return nil
	}
	b := &talkBox{row: r.Key, tab: tab, key: said, code: to, path: path, first: first, last: last}
	cmd := m.openText(path+", "+said, "a comment, in markdown", func(text string) tea.Cmd {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return m.draftLines(r, at, from, upto, text, *b)
	})
	if m.ask == nil {
		return cmd
	}
	m.ask.lead = theme.Dim.Render("comment on ")
	m.boxIn(m.ask, b)
	people, read := m.mentionsFor(r)
	m.ask.People = people
	return tea.Batch(cmd, read)
}

// draftLines: the draft goes on the commit the diff is of. Not taken once
// pushed to since (an older review pending): told why, kept to write again.
func (m *model) draftLines(r *board.Row, path string, first, last lineRef, text string, box talkBox) tea.Cmd {
	pr := detailRow(r)
	d := m.diffs[diffKey(r)]
	if d == nil || d.head == "" {
		m.warn("%s: its diff's commit not known: fetch it again (R)", pr.Label())
		m.keepUnsent(box, text)
		return nil
	}
	side, start, line := last.side, "", itoa(last.num)
	if last.side == "" {
		line = ""
	}
	if first != last {
		start = itoa(first.num)
		if first.side != last.side {
			side = first.side + ":" + last.side
		}
	}
	t := pullrequest.Thread{Path: path, Line: last.num, Side: last.side, Body: text, At: m.now, Draft: true, Mine: true,
		Author: m.myAuthor(r)}
	t.Start = rangeStart(first, last)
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

// rangeStart: a thread's Start: its first line's number; 0: a line alone, or
// two sides'
func rangeStart(first, last lineRef) int {
	if first == last || first.side != last.side {
		return 0
	}
	return first.num
}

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

// lineFrame: the row to scroll to, -1 for none.
func (m *model) lineFrame(content []string) ([]string, int) {
	if !m.lineOn() {
		return content, -1
	}
	c := m.lines
	out := slices.Clone(content)
	if s, ok := m.lineStop(); ok {
		framed(out, s)
		follow := -1
		if c.follow {
			c.follow, follow = false, s.from
		}
		return out, follow
	}
	from, to, _, _ := m.lineRange()
	back := ui.SGR(theme.CursorRow)
	for i := from; i <= to; i++ {
		row := m.paneCodes[i]
		if row.at < 0 || row.at >= len(out) {
			continue
		}
		line := out[row.at]
		if row.file {
			if on := ui.SGR(theme.Bold); on != "" {
				out[row.at] = strings.Replace(line, on, ui.SGR(theme.Accent.Bold(true)), 1)
			}
			continue
		}
		width := ui.Width(line)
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

// backCols: line's columns from to on the background set, its own colors
// kept; set again after each of its SGR sequences.
func backCols(line string, from, to int, set string) string {
	width := ui.Width(line)
	to = min(to, width)
	if set == "" || from >= to {
		return line
	}
	mid := theme.SgrSeq.ReplaceAllStringFunc(ui.CutCols(line, from, to), func(s string) string { return s + set })
	return ui.CutCols(line, 0, from) + set + mid + "\x1b[0m" + ui.CutCols(line, to, width)
}

// lineScroll: the window's top that keeps row in sight, a few lines from its
// edges.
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
