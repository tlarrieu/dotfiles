package main

import (
	"cmp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Line mode: c on a pull request's Code tab, full screen, a file shown (a
// file at a time, see focus.go): a cursor on its code's lines, from the
// marked hunk's first (the one in sight else, see hunkShown), to comment
// on one, or a range (v), as a draft of my pending review (as nvim's
// :Review does: v off the mode submits them). j k a line down, up (the
// view following), h l the old code's side, the new's (split, see
// split.go); þ ß the next hunk's first line, the previous one's; ctrl+n
// ctrl+p the next file, the previous one (as ever), on its first line; k
// over its first line, its head: the whole file's (a comment on it, as
// GitHub has them, no range from there, see onFile). v
// a range from there (across hunks, sides: GitHub takes both, see
// PLAN.md), v again to drop it; c, enter: the comment written (the
// inline prompt, as a reply's), sent (see draftLines), my draft there
// written anew instead (no range, see editLines); x: my draft on the
// cursor's line deleted (see dropLines); esc: the range dropped, else
// the mode left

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
// code's row it's on (among paneCodes), on its right (split), the range's
// other end (-1: none), its side; to scroll to, as drawn next
type lineCursor struct {
	row, path   string
	tab, at     int
	right       bool
	anchor      int
	anchorRight bool
	follow      bool
	unsent      map[string]string // comments not taken, by file and lines (see draftLines): written again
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
		c.path, c.at, c.anchor, c.follow = path, firstCode(m.paneCodes), -1, true
	}
	if len(m.paneCodes) == 0 {
		return false
	}
	c.at = max(min(c.at, len(m.paneCodes)-1), 0)
	c.anchor = min(c.anchor, len(m.paneCodes)-1)
	return true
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
	if m.shownTab() != tabDiff || !m.focused() || detailKey(r) == "" || workDiff(r) {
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
	unsent := map[string]string{} // (those of the mode before, kept)
	if m.unsentLines != nil {
		unsent = m.unsentLines
	}
	m.unsentLines = unsent
	m.lines = &lineCursor{row: r.Key, tab: m.shownTab(), path: m.focusSpans[m.focusAt].path, at: at,
		right: true, anchor: -1, follow: true, unsent: unsent}
	return nil
}

// lineKey: a key in line mode (ok: taken)
func (m *model) lineKey(k string) (tea.Cmd, bool) {
	if !m.lineOn() {
		return nil, false
	}
	c, codes := m.lines, m.paneCodes
	switch k {
	case "esc":
		if c.anchor >= 0 {
			c.anchor = -1
		} else {
			m.lines = nil
		}
	case "j", "down":
		c.at, c.follow = min(c.at+1, len(codes)-1), true
	case "k", "up":
		c.at, c.follow = max(c.at-1, 0), true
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
		} else if codes[c.at].file {
			m.say("The whole file: no range from it")
		} else {
			c.anchor, c.anchorRight = c.at, c.right
		}
	case "c", "enter":
		r := m.selected()
		if r == nil || m.busyOn(r) {
			return nil, true
		}
		if c.anchor < 0 && m.onMyDraft(r) {
			if t := m.myDraft(r); t != nil {
				return m.editLines(r, *t), true
			}
			return nil, true
		}
		return m.writeLines(r), true
	case "x":
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.dropLines(r), true
		}
	case "ctrl+n", "ctrl+p", "ctrl+t", "ctrl+k", "w": // (on to another file: its first line, see lineOn)
		return nil, false
	default:
		return nil, !strings.HasPrefix(k, "ctrl+") && k != "?" && k != "tab" && k != "shift+tab" // (the pane's others: not in the mode)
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

// writeLines: c, enter in line mode: the comment on the cursor's lines
// written (a reply's prompt, @-mentions too), sent as a draft (see
// draftLines); one not taken before on them, written again
func (m *model) writeLines(r *board.Row) tea.Cmd {
	_, _, first, last := m.lineRange()
	path := m.lines.path
	key := path + "\x00" + linesSaid(first, last)
	heading := bold.Render(detailRow(r).Label()) + ": a comment on " + path + ", " + linesSaid(first, last)
	cmd := m.openText(heading, "a comment, in markdown", func(text string) tea.Cmd {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return m.draftLines(r, path, first, last, text, key)
	})
	if m.ask == nil {
		return cmd
	}
	if text := m.lines.unsent[key]; text != "" {
		m.ask.input.SetValue(text)
	}
	people, read := m.mentionsFor(r)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// draftLines: text, a comment on path's lines first to last, in my
// pending review (github_draft_comment, on the commit the diff is of: see
// rowDiff.head), shown at once as my drafts are; not taken (pushed to
// since, an older review pending): told why, taken back, kept to write
// again (see writeLines)
func (m *model) draftLines(r *board.Row, path string, first, last lineRef, text, key string) tea.Cmd {
	pr := detailRow(r)
	d := m.diffs[diffKey(r)]
	if d == nil || d.head == "" {
		m.warn("%s: its diff's commit not known: fetch it again (R)", pr.Label())
		m.lines.unsent[key] = text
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
	cursor := m.lines
	if cursor != nil {
		delete(cursor.unsent, key)
		cursor.anchor = -1
	}
	return m.talkChange(r, func(d *detail) { d.Threads = append(d.Threads, t) }, func(d *detail) {
		for i := len(d.Threads) - 1; i >= 0; i-- {
			if d.Threads[i].Draft && d.Threads[i].Path == path && d.Threads[i].Body == text && d.Threads[i].ID == "" {
				d.Threads = append(d.Threads[:i], d.Threads[i+1:]...)
				break
			}
		}
		if cursor != nil {
			cursor.unsent[key] = text
		}
	}, pr.Label()+": comment drafted ("+linesSaid(first, last)+"): v to submit it",
		"github_draft_comment", pr.Repo, itoa(pr.Number), d.head, path, side, start, line, text)
}

// myDraft: my draft on the cursor's line (the last one, several there;
// a range: on its cursor's end), told if none, or not on GitHub yet (no
// id: nil)
func (m *model) myDraft(r *board.Row) *thread {
	at := m.paneCodes[m.lines.at].ref(m.lines.right)
	if d := m.details[detailKey(r)]; d != nil {
		for i := len(d.Threads) - 1; i >= 0; i-- {
			t := d.Threads[i]
			if !t.Draft || t.Path != m.lines.path || !covers(t, at) {
				continue
			}
			if t.Comment == "" {
				m.say("That draft is still on its way to GitHub: in a moment")
				return nil
			}
			return &t
		}
	}
	m.say("No draft of mine on this line")
	return nil
}

// onMyDraft: whether a draft of mine is on the cursor's line (on GitHub
// or on its way)
func (m *model) onMyDraft(r *board.Row) bool {
	at := m.paneCodes[m.lines.at].ref(m.lines.right)
	if d := m.details[detailKey(r)]; d != nil {
		for _, t := range d.Threads {
			if t.Draft && t.Path == m.lines.path && covers(t, at) {
				return true
			}
		}
	}
	return false
}

// dropLines: x in line mode: my draft on the cursor's line deleted, once
// confirmed (see confirmDrop)
func (m *model) dropLines(r *board.Row) tea.Cmd {
	if t := m.myDraft(r); t != nil {
		return m.confirmDrop(r, t.Comment)
	}
	return nil
}

// editLines: c in line mode on my draft (no range): it written anew (the
// prompt, its text in it), shown at once, taken back if GitHub won't
func (m *model) editLines(r *board.Row, t thread) tea.Cmd {
	id, was := t.Comment, t.Body
	pr := detailRow(r)
	first, last := lineRef{t.Side, cmp.Or(t.Start, t.Line)}, lineRef{t.Side, t.Line}
	if onFile(t) {
		first, last = lineRef{}, lineRef{}
	}
	heading := bold.Render(pr.Label()) + ": my draft on " + t.Path + ", " + linesSaid(first, last)
	cmd := m.openText(heading, "a comment, in markdown", func(text string) tea.Cmd {
		if strings.TrimSpace(text) == "" || text == was {
			return nil
		}
		set := func(body string) func(*detail) {
			return func(d *detail) {
				for i := range d.Threads {
					if d.Threads[i].Comment == id {
						d.Threads[i].Body = body
					}
				}
			}
		}
		return m.talkChange(r, set(text), set(was), pr.Label()+": draft edited", "github_edit_draft", id, text)
	})
	if m.ask == nil {
		return cmd
	}
	m.ask.input.SetValue(was)
	people, read := m.mentionsFor(r)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// covers: whether t is on line l (its side's, from its start to its last;
// none: the whole file, t on it)
func covers(t thread, l lineRef) bool {
	if l.side == "" {
		return onFile(t)
	}
	if t.Outdated || cmp.Or(t.Side, "RIGHT") != l.side {
		return false
	}
	start := t.Start
	if start <= 0 || start > t.Line {
		start = t.Line
	}
	return l.num >= start && l.num <= t.Line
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
	from, to, _, _ := m.lineRange()
	c := m.lines
	out := append([]string(nil), content...)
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
	mid := sgrSeq.ReplaceAllStringFunc(ansi.Cut(line, from, to), func(s string) string { return s + set })
	return ansi.Cut(line, 0, from) + set + mid + "\x1b[0m" + ansi.Cut(line, to, width)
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
