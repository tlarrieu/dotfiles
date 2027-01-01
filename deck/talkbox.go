package main

import (
	"cmp"
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"math"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Esc keeps what's typed, by row and comment; back in it next time.

// talkBox: under a line of code, code is its row among paneCodes.
type talkBox struct {
	row  string
	tab  int
	key  string
	edit bool
	code int // -1: a comment's
	path string
	new  bool // the tab's own, at its bottom: a new comment
	note bool // a line's note for its agent
	end  int
	was  string
	// A line's: the lines it's on
	first, last lineRef
}

// boxOn: whether a line's box is on tab's diff: a draft left on what was new,
// seen since: on all its code
func (m *model) boxOn(r *board.Row, b talkBox, tab int) bool {
	return b.tab == tab || b.tab == tabNew && tab == tabDiff && b.first.side != "LEFT" && b.last.side != "LEFT" && m.newOf(r) == nil
}

func (b talkBox) draftKey() string {
	kind := "reply"
	switch {
	case b.new:
		kind = "new"
	case b.edit:
		kind = "edit"
	case b.note:
		kind = "note\x00" + b.path
	case b.code >= 0:
		kind = "lines\x00" + b.path
	}
	return b.row + "\x00" + kind + "\x00" + b.key
}

// talkBoxed: key "" (none) is a dialog still.
func (m *model) talkBoxed(a *ask, r *board.Row, key string, edit bool, was string) {
	if key == "" {
		return
	}
	m.boxIn(a, &talkBox{row: r.Key, tab: m.shownTab(), key: key, edit: edit, was: was, code: -1})
}

func (m *model) boxIn(a *ask, b *talkBox) {
	a.talk = b
	a.glyphPrompt(boxGlyph(*b))
	if d, ok := m.talkDrafts[b.draftKey()]; ok {
		a.input.SetValue(d.text)
	}
}

// boxGlyph: a line's tells who it's to: its agent, or GitHub
func boxGlyph(b talkBox) string {
	switch {
	case b.note:
		return gAgents
	case b.code >= 0:
		return glyphs.GitHub
	}
	return glyphs.Comment
}

// talkDraft: typed and left (esc), or sent and not taken yet.
type talkDraft struct {
	text string
	box  talkBox
}

// keepTalkDraft: an edit or a note left unchanged keeps nothing.
func (m *model) keepTalkDraft(a *ask) {
	b := a.box()
	if b == nil {
		return
	}
	text := a.input.Value()
	if strings.TrimSpace(text) == "" || (b.edit || b.was != "") && strings.TrimSpace(text) == strings.TrimSpace(b.was) {
		delete(m.talkDrafts, b.draftKey())
		return
	}
	m.keepUnsent(*b, text)
}

// box: nil for a dialog from the start.
func (a *ask) box() *talkBox { return cmp.Or(a.talk, a.wasIn) }

// keeping: what keeps text sent from box until it's taken. A nil box keeps
// nothing.
func (m *model) keeping(box *talkBox, text string) func() {
	if box == nil {
		return func() {}
	}
	b := *box // as it was sent
	return func() { m.keepUnsent(b, text) }
}

func (m *model) keepUnsent(b talkBox, text string) {
	if m.talkDrafts == nil {
		m.talkDrafts = map[string]talkDraft{}
	}
	m.talkDrafts[b.draftKey()] = talkDraft{text, b}
}

func (m *model) dropTalkDraft(a *ask) {
	if b := a.box(); b != nil {
		delete(m.talkDrafts, b.draftKey())
	}
}

// boxSplice: grow is the stop keyed to grow to hold the lines, "" for none.
type boxSplice struct {
	at, drop int
	lines    []string
	grow     string
	open     bool
	above    int // the lines over it kept in sight with it; an edit's: its comment's head and rule.
	// unsent: a draft's key, "" for none. first, box: its lines' range.
	unsent             string
	first, box         int
	left, right, group int
}

// talkBoxes: the open box's first and last lines, -1 for none (then too
// narrow a pane: the dialog instead).
func (m *model) talkBoxes(content []string) (out []string, from, to int) {
	r := m.selected()
	if r == nil {
		return content, -1, -1
	}
	tab := m.shownTab()
	var splices []boxSplice
	open := ""
	if a := m.ask; a != nil && a.talk != nil && !a.talk.new && r.Key == a.talk.row && tab == a.talk.tab {
		open = a.talk.draftKey()
		boxed := func() (boxSplice, bool) {
			if a.talk.code >= 0 { // a line's: as a thread of mine once drafted, dashed
				return m.codeSplice(content, *a.talk, func(inner int) []string { return m.talkInputLines(a, inner) })
			}
			return m.boxSplice(content, *a.talk, func(inner int) []string { return m.talkBoxLines(a, inner) })
		}
		if sp, ok := boxed(); ok {
			sp.open = true
			splices = append(splices, sp)
		} else {
			a.talk, a.wasIn = nil, a.talk
		}
	}
	for k, d := range m.talkDrafts {
		if k == open || d.box.row != r.Key || d.box.new || d.box.code >= 0 && !m.boxOn(r, d.box, tab) {
			continue
		}
		if d.box.code >= 0 {
			if sp, ok := m.unsentSplice(content, k, d); ok {
				splices = append(splices, sp)
			}
			continue
		}
		if sp, ok := m.boxSplice(content, d.box, func(inner int) []string { return draftBoxLines(d, inner) }); ok {
			if !d.box.edit { // an edit's: its comment's stop, c on it back in it
				sp.unsent = k
			}
			splices = append(splices, sp)
		}
	}
	if len(splices) == 0 {
		return content, -1, -1
	}
	slices.SortFunc(splices, func(a, b boxSplice) int { return a.at - b.at })
	// moved: its own copies, not the tab's cache's.
	m.paneStops, m.paneCodes = slices.Clone(m.paneStops), slices.Clone(m.paneCodes)
	m.paneHunks, m.paneFiles = slices.Clone(m.paneHunks), slices.Clone(m.paneFiles)
	out, from, to = content, -1, -1
	for i := len(splices) - 1; i >= 0; i-- { // the lowest first: those over it stay where they were
		sp := splices[i]
		out = slices.Concat(out[:sp.at:sp.at], sp.lines, out[sp.at+sp.drop:])
		m.boxMoved(sp)
	}
	shift, unsent := 0, false
	for i, sp := range splices {
		if sp.open {
			from, to = sp.at+shift-sp.above, sp.at+shift+len(sp.lines)-1
		}
		if sp.unsent != "" {
			at := sp.at + shift + sp.first
			group := sp.group
			if group < 0 {
				group = -2 - i
			}
			m.paneStops = append(m.paneStops, stop{from: at, to: at + sp.box, left: sp.left, right: sp.right, group: group,
				key: "unsent\x00" + sp.unsent, unsent: sp.unsent})
			unsent = true
		}
		shift += len(sp.lines) - sp.drop
	}
	if unsent {
		slices.SortStableFunc(m.paneStops, func(a, b stop) int { return a.from - b.from })
	}
	return out, from, to
}

// unsentSplice: a line's draft left, under its line as a thread of mine.
func (m *model) unsentSplice(content []string, k string, d talkDraft) (boxSplice, bool) {
	sp, ok := m.codeSplice(content, d.box, func(inner int) []string { // the pencil before it, as the open box's prompt
		lines := allDimmed(ui.Markdown(cleanBody(d.text), max(inner-3, 1), theme.Plain())) // dimmed: not sent.
		for i, l := range lines {
			lead := "   "
			if i == 0 {
				lead = theme.Dim.Render(boxGlyph(d.box) + "  ")
			}
			lines[i] = lead + l
		}
		return lines
	})
	sp.unsent = k
	return sp, ok
}

// codeAt: b's line among the pane's, -1: gone from it. Not where it was: the
// diff changed since, or drawn otherwise
func (m *model) codeAt(b talkBox) int {
	on := func(c codeRow) bool {
		return c.path == b.path && (b.last.side == "" && c.file || b.last.side != "" && (c.left == b.last || c.right == b.last))
	}
	if b.code < len(m.paneCodes) && on(m.paneCodes[b.code]) {
		return b.code
	}
	return slices.IndexFunc(m.paneCodes, on)
}

func (m *model) codeOf(b talkBox) (codeRow, bool) {
	i := m.codeAt(b)
	if i < 0 {
		return codeRow{}, false
	}
	return m.paneCodes[i], true
}

// codeSplice: a line's comment card, dashed when not sent. No head: the body
// brings its glyph.
func (m *model) codeSplice(content []string, b talkBox, body func(inner int) []string) (boxSplice, bool) {
	code, ok := m.codeOf(b)
	if !ok || code.at < 0 || code.at >= len(content)-1 {
		return boxSplice{}, false
	}
	ref := unmarked(content[code.at : code.at+1])[0]
	width := ui.Width(ref)
	inner := width - 4
	if inner < 12 {
		return boxSplice{}, false
	}
	before, after := ansi.Cut(ref, 0, 2), ansi.Cut(ref, width-2, width)
	lw := (inner - splitSepW) / 2
	rw := inner - splitSepW - lw
	side, left, right := 0, 2, 2 // its card's column: 0 all of it, -1 the left, 1 the right
	cardW := inner
	if code.split {
		side, cardW = 1, rw
		if b.last.side == "LEFT" {
			side, cardW = -1, lw
		}
	}
	switch side {
	case -1:
		right += splitSepW + rw
	case 1:
		left += lw + splitSepW
	}
	var lines []string
	for _, l := range dashedCard(body, cardW, threadBar(thread{ToAgent: b.note})) {
		switch side {
		case -1:
			l = ui.Pad(ui.Cut(l, lw), lw) + splitSep() + ui.Pad("", rw)
		case 1:
			l = ui.Pad("", lw) + splitSep() + ui.Pad(ui.Cut(l, rw), rw)
		default:
			l = ui.Pad(ui.Cut(l, inner), inner)
		}
		lines = append(lines, before+l+after)
	}
	return boxSplice{at: code.at + 1, lines: lines, first: 1, box: len(lines) - 2, left: left + 3, right: right + 1, group: -1}, true
}

func dashedCard(body func(inner int) []string, width int, bar lipgloss.Style) []string {
	card := max(width-2, 6)
	inner := card - 4
	lead := bar.Render("▎") + " "
	rule := lead + theme.Dim.Render("├"+strings.Repeat("┄", card-2)+"┤")
	row := func(l string) string {
		return lead + theme.Dim.Render("┆") + " " + ui.Pad(ui.Cut(l, inner), inner) + " " + theme.Dim.Render("┆")
	}
	out := []string{lead + theme.Dim.Render("╭"+strings.Repeat("┄", card-2)+"╮")}
	for _, l := range body(inner) {
		if l == cardRule {
			out = append(out, rule)
			continue
		}
		out = append(out, row(l))
	}
	return append(out, lead+theme.Dim.Render("╰"+strings.Repeat("┄", card-2)+"╯"))
}

// unsentStop: c on a draft left: back in its box, as it was opened.
func (m *model) unsentStop(r *board.Row, s stop) tea.Cmd {
	d, ok := m.talkDrafts[s.unsent]
	if !ok {
		return nil
	}
	if b := d.box; b.code >= 0 {
		i := m.codeAt(b)
		if m.lines == nil || i < 0 {
			m.say("Its lines aren't in sight: c on them in line mode")
			return nil
		}
		return m.linesBox(r, b.path, i, b.first, b.last, b.note)
	}
	i := slices.IndexFunc(m.paneStops, func(o stop) bool { return o.key == d.box.key && o.unsent == "" })
	if i < 0 {
		m.say("Its comment's gone")
		return nil
	}
	m.talkTo(i) // its own stop gone once it's open
	return m.talkReply(r, m.paneStops[i])
}

// dropUnsent: discarded once confirmed (y; n or esc keeps it).
func (m *model) dropUnsent(r *board.Row, s stop) {
	d, ok := m.talkDrafts[s.unsent]
	if !ok {
		return
	}
	key := s.unsent
	m.confirm = &confirm{about: syncKey(r), title: headed("discard draft on ", rowRef(r)),
		said: []said{{Author: m.myAuthor(r), Body: d.text, At: m.now}}, yes: "Confirm",
		onYes: func() tea.Cmd {
			delete(m.talkDrafts, key)
			return nil
		}}
}

func (m *model) boxMoved(sp boxSplice) {
	by, past := len(sp.lines)-sp.drop, sp.at+sp.drop
	for i := range m.paneStops {
		s := &m.paneStops[i]
		switch {
		case s.key != "" && s.key == sp.grow:
			s.to += by
		case s.from >= past:
			s.from, s.to = s.from+by, s.to+by
		}
	}
	for i := range m.paneCodes {
		if m.paneCodes[i].at >= past {
			m.paneCodes[i].at += by
		}
	}
	for i, h := range m.paneHunks {
		if h >= past {
			m.paneHunks[i] = h + by
		}
	}
	for i := range m.paneFiles {
		f := &m.paneFiles[i]
		if f.top >= past {
			f.top += by
		}
		if f.bottom >= past {
			f.bottom += by
		}
	}
}

// boxSplice: ok false when its comment is gone or the pane too narrow.
func (m *model) boxSplice(content []string, b talkBox, lines func(inner int) []string) (boxSplice, bool) {
	var s stop
	grow := ""
	if b.code >= 0 {
		code, ok := m.codeOf(b)
		if !ok {
			return boxSplice{}, false
		}
		s = stop{from: code.at, to: code.at + 1, left: 1, right: 1}
	} else {
		i := slices.IndexFunc(m.paneStops, func(s stop) bool { return s.key == b.key })
		if i < 0 {
			return boxSplice{}, false
		}
		s, grow = m.paneStops[i], b.key
	}
	if s.from < 1 || s.to >= len(content) || s.from >= s.to {
		return boxSplice{}, false
	}
	// As wide as the inside of the comment's card, its edges kept either
	// side.
	ref := content[s.from]
	width := ui.Width(ref)
	inner := width - s.left - s.right
	if inner < 12 {
		return boxSplice{}, false
	}
	before, after := ansi.Cut(ref, 0, s.left), ansi.Cut(ref, width-s.right, width)
	el, er := s.left-1, width-s.right
	rule := ansi.Cut(ref, 0, el) + theme.CardLine.Render("├"+strings.Repeat("─", er-el-1)+"┤") + ansi.Cut(ref, er+1, width)
	var box []string
	for _, l := range lines(inner) {
		if l == cardRule {
			box = append(box, rule)
			continue
		}
		box = append(box, before+ui.Pad(ui.Cut(l, inner), inner)+after)
	}
	sp := boxSplice{at: s.to, lines: append([]string{rule}, box...), grow: grow, first: 1, box: len(box), left: s.left, right: s.right, group: s.group}
	if b.edit && s.to-s.from > 2 && isRule(ansi.Cut(content[s.from+1], el, er+1)) { // its head kept, ruled off; the input is its text alone.
		sp.at, sp.drop, sp.lines, sp.above = s.from+2, s.to-s.from-2, box, 2
		return sp, true
	}
	if b.code >= 0 {
		sp.group = -1
	}
	switch {
	case b.edit:
		sp.at, sp.drop, sp.lines = s.from, s.to-s.from, box
	case b.code >= 0:
		if next := ansi.Strip(content[s.to]); !strings.HasPrefix(next, "├") && !strings.HasPrefix(next, "╰") {
			sp.lines = append(sp.lines, rule)
		}
	}
	return sp, true
}

func (m *model) talkBoxLines(a *ask, width int) []string {
	var lines []string
	for _, l := range m.talkInputLines(a, max(width-2, 1)) {
		if l != cardRule {
			l = " " + l
		}
		lines = append(lines, l)
	}
	return lines
}

func (m *model) talkInputLines(a *ask, width int) []string {
	a.input.SetWidth(width)
	a.fit()
	a.styleCursor()
	lines := a.BoxScroll.Shown(&a.input)
	var listed []string
	if found := a.mentions(); len(found) > 0 {
		listed = a.mentionLines(found, width)[1:]
	} else if picks := a.emojiPicks(); len(picks) > 0 {
		listed = a.emojiLines(picks, width)[1:]
	}
	if len(listed) > 0 {
		lines = append(append(lines, cardRule), listed...)
	}
	return lines
}

// draftBoxLines: dimmed, no title.
func draftBoxLines(d talkDraft, width int) []string {
	room := max(width-5, 1)
	var lines []string
	for i, l := range strings.Split(d.text, "\n") {
		for k, row := range ui.Wrap(l, room, theme.Dim) {
			lead := "   "
			if i == 0 && k == 0 {
				lead = glyphs.Comment + "  "
			}
			lines = append(lines, " "+theme.Dim.Render(lead)+row)
		}
	}
	return lines
}

func (m *model) openNewBox(a *ask, r *board.Row) {
	m.boxIn(a, &talkBox{row: r.Key, tab: m.shownTab(), key: "new", code: -1, new: true, end: -1})
	m.scroll = math.MaxInt32 // clamped to the end, as far as it goes.
	if m.fromEnd() {
		m.scroll = 0
	}
}

func (m *model) newBoxOn() *ask {
	a := m.ask
	if r := m.selected(); a == nil || a.talk == nil || !a.talk.new || r == nil || r.Key != a.talk.row || m.shownTab() != a.talk.tab {
		return nil
	}
	return a
}

// newBoxFoot: no label: where it is says what it is.
func (m *model) newBoxFoot(a *ask, width int) []string {
	return footCard(m.talkBoxLines(a, max(width-2, 1)), width)
}

func footCard(lines []string, width int) []string {
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, " ") // cardBox's own margin
	}
	return cardBox(lines, width)
}

func (m *model) newDraftOn() (talkDraft, bool) {
	r := m.selected()
	if r == nil || m.newBoxOn() != nil {
		return talkDraft{}, false
	}
	d, ok := m.talkDrafts[talkBox{row: r.Key, new: true, key: "new"}.draftKey()]
	return d, ok && m.shownTab() == d.box.tab
}

func newDraftFoot(d talkDraft, width int) []string {
	box := footCard(draftBoxLines(d, max(width-2, 1)), width)
	for i := range box {
		box[i] = dimmed(box[i])
	}
	return box
}

func (m *model) closeTalkBox(a *ask) {
	if a.back {
		m.detailFull = false
	}
}

// lineMarks: threads marking the lines alone (MarkOnly), no card.
func (m *model) lineMarks(r *board.Row, tab int) []thread {
	var out []thread
	mark := func(b talkBox) {
		if b.row != r.Key || !m.boxOn(r, b, tab) || b.code < 0 || b.last.num == 0 {
			return
		}
		t := thread{MarkOnly: true, ToAgent: b.note, Path: b.path, Line: b.last.num, Side: b.last.side}
		t.Start = rangeStart(b.first, b.last)
		out = append(out, t)
	}
	if a := m.ask; a != nil && a.talk != nil {
		mark(*a.talk)
	}
	for _, d := range m.talkDrafts {
		mark(d.box)
	}
	slices.SortFunc(out, func(a, b thread) int { // a map's order: the same each time.
		return cmp.Or(cmp.Compare(a.Path, b.Path), a.Line-b.Line, a.Start-b.Start, cmp.Compare(a.Side, b.Side))
	})
	return out
}

// lineMarksKey: lineMarks as a key: the tab redrawn when a box opens, closes
// or is left.
func (m *model) lineMarksKey(row string, tab int) string {
	var keys []string
	if a := m.ask; a != nil && a.talk != nil && a.talk.row == row && a.talk.tab == tab && a.talk.code >= 0 {
		keys = append(keys, "open\x00"+a.talk.draftKey())
	}
	for k, d := range m.talkDrafts {
		if d.box.row == row && d.box.tab == tab && d.box.code >= 0 {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, "\x01")
}
