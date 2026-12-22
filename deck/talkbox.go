package main

import (
	"cmp"
	"math"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Comment mode's box: a reply written right under the comment it answers,
// an edit in the comment's own place, in the tab (not a dialog); line
// mode's too (see lines.go), on its comments as here, a new comment right
// under the line it's on (a range's last, a file's head): its
// input in a card, headed with what it is, as wide as the comment (inside
// its thread's card, its bar beside it), the people to mention, the
// emojis listed under it in the card. The tab scrolled to keep it in
// sight as it grows. Esc: what's typed kept, by row and comment (an
// edit's, changed), back in it next time (see talkDrafts); drawn dimmed,
// a stop of its own (j, k onto it; c back in it, x discarding it: see
// unsentStop), an edit's in its comment's

// The Discussion tab's own box, for a new comment (C; c, no comment to put
// the cursor on): pinned at its bottom, as the Agent tab's prompt (see
// inline.go), the pane as it was (beside the list, full screen),
// scrolled to its end, kept there as it grows; pgup, pgdown scrolling it
// (as in the boxes in it)

// talkBox: where an inline prompt is: the row's, its tab's, the comment
// it's under (its stop's key, see stop.key), in its place (edit); else
// under a line of code (code: its row among paneCodes, of the file at
// path; key: its lines, as linesSaid tells them)
type talkBox struct {
	row  string
	tab  int
	key  string
	edit bool
	code int // (-1: a comment's)
	path string
	new  bool   // the tab's own, at its bottom: a new comment
	note bool   // a line's note for its agent (see worknotes.go): its glyph gAnnotation
	end  int    // the new comment's: the tab's scroll at its end, as drawn last (see newBoxFoot)
	was  string // an edit's: the comment's text, as it was
	// A line's: the lines it's on (see linesBox)
	first, last lineRef
}

// draftKey: what b's draft is kept by (see talkDrafts)
func (b talkBox) draftKey() string {
	kind := "reply"
	switch {
	case b.new:
		kind = "new"
	case b.edit:
		kind = "edit"
	case b.code >= 0:
		kind = "lines\x00" + b.path
	}
	return b.row + "\x00" + kind + "\x00" + b.key
}

// talkBoxed: a, the prompt just opened, put in the shown tab's comment
// keyed key (none: a dialog still), an edit's (was: its text), what's kept
// of it before written back
func (m *model) talkBoxed(a *ask, r *board.Row, key string, edit bool, was string) {
	if key == "" {
		return
	}
	m.boxIn(a, &talkBox{row: r.Key, tab: m.shownTab(), key: key, edit: edit, was: was, code: -1})
}

// boxIn: a, the prompt just opened, put where b tells, what's kept of it
// written back (told so)
func (m *model) boxIn(a *ask, b *talkBox) {
	a.talk = b
	glyph := boxGlyph(*b)
	a.input.SetPromptFunc(3, func(line int) string { // (its glyph, as its prompt: no label over it; two cells wide, a space more)
		if line == 0 {
			return glyph + "  " // (unstyled, as the agents' glyph before a prompt for an agent)
		}
		return "   "
	})
	if d, ok := m.talkDrafts[b.draftKey()]; ok {
		a.input.SetValue(d.text)
	}
}

// boxGlyph: b's glyph, its prompt (see boxIn) and its draft's (see
// unsentSplice): a line's note's gAnnotation (as the note once kept), a
// line's comment's a draft's pencil, else the comment's
func boxGlyph(b talkBox) string {
	switch {
	case b.note:
		return gAnnotation
	case b.code >= 0:
		return gDraftComment
	}
	return gComment
}

// talkDraft: what was typed in a box and left (esc), or sent and not
// taken: its text, the box it's in (drawn dimmed there, see talkBoxes)
type talkDraft struct {
	text string
	box  talkBox
}

// keepTalkDraft: esc on a's box: what's typed kept (nothing, an edit's
// unchanged, a note's written anew unchanged too: none)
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

// box: where a is, or was before it had to be a dialog (see talkBoxes): what
// its draft's kept by; nil: a dialog from the start
func (a *ask) box() *talkBox { return cmp.Or(a.talk, a.wasIn) }

// keeping: what keeps text, sent from box, once it's not taken (box nil:
// nothing to keep it by)
func (m *model) keeping(box *talkBox, text string) func() {
	if box == nil {
		return func() {}
	}
	b := *box // (as it was sent)
	return func() { m.keepUnsent(b, text) }
}

// keepUnsent: text, from box b (left, sent but not taken): kept as its
// draft, back in it next time
func (m *model) keepUnsent(b talkBox, text string) {
	if m.talkDrafts == nil {
		m.talkDrafts = map[string]talkDraft{}
	}
	m.talkDrafts[b.draftKey()] = talkDraft{text, b}
}

// dropTalkDraft: a sent, its draft no more
func (m *model) dropTalkDraft(a *ask) {
	if b := a.box(); b != nil {
		delete(m.talkDrafts, b.draftKey())
	}
}

// boxSplice: a box's lines, spliced into a tab's at at (drop of its lines
// replaced), the stop keyed grow grown to hold them ("": none); the open
// box's (open)
type boxSplice struct {
	at, drop int
	lines    []string
	grow     string
	open     bool
	above    int // the lines over it kept in sight with it (an edit's: its comment's head, its rule)
	// A draft's (its key, see talkDrafts; "": none, an edit's): a stop
	// on it, its box's lines from its first (box of them), inside the
	// columns left, right, in group (see stop)
	unsent             string
	first, box         int
	left, right, group int
}

// talkBoxes: content (the tab's, before its cursor's frame: see paneBody)
// with the boxes in it: the open one (see talkBox), the drafts left on the
// row (dimmed, see draftBoxLines); what's under them moved down as much
// (the pane's stops, its code's rows, its hunks, its files: as they're
// drawn), a comment's stop grown to hold its box (framed with it). The
// open one's first and last lines (-1: none there; it can't be, its
// comment gone, too narrow a pane: the dialog instead, from the next
// frame on)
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
			if a.talk.code >= 0 { // (a line's: as a thread of mine once drafted, dashed)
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
		if k == open || d.box.row != r.Key || d.box.new || d.box.code >= 0 && d.box.tab != tab {
			continue
		}
		if d.box.code >= 0 { // (a line's: as a thread of mine, dashed, see unsentSplice)
			if sp, ok := m.unsentSplice(content, k, d); ok {
				splices = append(splices, sp)
			}
			continue
		}
		if sp, ok := m.boxSplice(content, d.box, func(inner int) []string { return draftBoxLines(d, inner) }); ok {
			if !d.box.edit { // (an edit's: its comment's stop, c on it back in it)
				sp.unsent = k
			}
			splices = append(splices, sp)
		}
	}
	if len(splices) == 0 {
		return content, -1, -1
	}
	slices.SortFunc(splices, func(a, b boxSplice) int { return a.at - b.at })
	// What's moved: its own, not the tab's cache's
	m.paneStops, m.paneCodes = slices.Clone(m.paneStops), slices.Clone(m.paneCodes)
	m.paneHunks, m.paneFiles = slices.Clone(m.paneHunks), slices.Clone(m.paneFiles)
	out, from, to = content, -1, -1
	for i := len(splices) - 1; i >= 0; i-- { // (the lowest first: those over it where they were)
		sp := splices[i]
		out = slices.Concat(out[:sp.at:sp.at], sp.lines, out[sp.at+sp.drop:])
		m.boxMoved(sp)
	}
	shift, unsent := 0, false
	for i, sp := range splices {
		if sp.open {
			from, to = sp.at+shift-sp.above, sp.at+shift+len(sp.lines)-1
		}
		if sp.unsent != "" { // (a stop on it: j, k onto it, c back in it, x discarding it, see unsentStop)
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

// unsentSplice: d (keyed k), a line's draft left, under its line as a
// thread of mine shows once drafted (see codeSplice), its text in it
func (m *model) unsentSplice(content []string, k string, d talkDraft) (boxSplice, bool) {
	sp, ok := m.codeSplice(content, d.box, func(inner int) []string { // (the pencil before it, as the open box's prompt)
		lines := allDimmed(markdown(cleanBody(d.text), max(inner-3, 1), plain())) // (dimmed: not sent, as the new comment's left, see newDraftOn)
		for i, l := range lines {
			lead := "   "
			if i == 0 {
				lead = dim.Render(boxGlyph(d.box) + "  ")
			}
			lines[i] = lead + l
		}
		return lines
	})
	sp.unsent = k
	return sp, ok
}

// codeSplice: b's card, a line's comment (the open box's, a draft left),
// under its line as a thread of mine shows once drafted (in its side's
// column, split; see threadInlineStops), its card's lines dashed: not
// sent; no head (its glyph before its text: the open box's prompt, see
// boxIn; a draft's, see unsentSplice). Its body: body's lines, given its
// width (cardRule: a rule across)
func (m *model) codeSplice(content []string, b talkBox, body func(inner int) []string) (boxSplice, bool) {
	if b.code >= len(m.paneCodes) || m.paneCodes[b.code].path != b.path {
		return boxSplice{}, false
	}
	code := m.paneCodes[b.code]
	if code.at < 0 || code.at >= len(content)-1 {
		return boxSplice{}, false
	}
	ref := content[code.at]
	width := w(ref)
	inner := width - 4 // (its file's card's: "│ " either side, see cardBox)
	if inner < 12 {
		return boxSplice{}, false
	}
	before, after := ansi.Cut(ref, 0, 2), ansi.Cut(ref, width-2, width)
	lw := (inner - splitSepW) / 2
	rw := inner - splitSepW - lw
	side, left, right := 0, 2, 2 // (its card's column: 0 all of it, -1 the left, 1 the right)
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
	for _, l := range dashedCard(body, cardW) {
		switch side {
		case -1:
			l = pad(cut(l, lw), lw) + splitSep() + pad("", rw)
		case 1:
			l = pad("", lw) + splitSep() + pad(cut(l, rw), rw)
		default:
			l = pad(cut(l, inner), inner)
		}
		lines = append(lines, before+l+after)
	}
	// Its stop as a thread's (see threadStop): from its head to its bottom
	// border, inside its card's edges (its bar, then its border)
	return boxSplice{at: code.at + 1, lines: lines, first: 1, box: len(lines) - 2, left: left + 3, right: right + 1, group: -1}, true
}

// dashedCard: a thread's card (see threadInlineStops), width wide, its
// lines dashed, body's lines (given its width) in it
func dashedCard(body func(inner int) []string, width int) []string {
	card := max(width-2, 6)
	inner := card - 4
	lead := accent.Render("▎") + " "
	rule := lead + dim.Render("├"+strings.Repeat("┄", card-2)+"┤")
	row := func(l string) string {
		return lead + dim.Render("┆") + " " + pad(cut(l, inner), inner) + " " + dim.Render("┆")
	}
	out := []string{lead + dim.Render("╭"+strings.Repeat("┄", card-2)+"╮")}
	for _, l := range body(inner) {
		if l == cardRule {
			out = append(out, rule)
			continue
		}
		out = append(out, row(l))
	}
	return append(out, lead+dim.Render("╰"+strings.Repeat("┄", card-2)+"╯"))
}

// unsentStop: c on a draft left in its box (s: its stop): back in it, as
// it was opened (a reply's, on its comment; a line's, on its lines)
func (m *model) unsentStop(r *board.Row, s stop) tea.Cmd {
	d, ok := m.talkDrafts[s.unsent]
	if !ok {
		return nil
	}
	if b := d.box; b.code >= 0 {
		if m.lines == nil || b.code >= len(m.paneCodes) || m.paneCodes[b.code].path != b.path {
			m.say("Its lines aren't in sight: c on them in line mode")
			return nil
		}
		return m.linesBox(r, b.path, b.code, b.first, b.last)
	}
	i := slices.IndexFunc(m.paneStops, func(o stop) bool { return o.key == d.box.key && o.unsent == "" })
	if i < 0 {
		m.say("Its comment's gone")
		return nil
	}
	m.talkTo(i) // (the cursor on what it answers, as c on it: its own stop gone once it's open)
	return m.talkReply(r, m.paneStops[i])
}

// dropUnsent: x on a draft left in its box (s: its stop, on r):
// discarded once confirmed (y; n, esc: kept), as my drafts sent are (see
// confirmDrop)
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
			m.say("Draft discarded")
			return nil
		}}
}

// boxMoved: what's drawn under sp's box (its lines, as many as it adds)
// moved down as much; its comment's stop grown to hold it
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

// boxSplice: b's box (its lines: lines, given its width), where it goes
// in content: under its comment (a reply's, ruled off it), in its place
// (an edit's), under its line of code (ruled off it and what's next, but
// a rule there, its card's bottom); ok false: not there (its comment
// gone, too narrow a pane)
func (m *model) boxSplice(content []string, b talkBox, lines func(inner int) []string) (boxSplice, bool) {
	// Its comment, as a stop has it (its inside's columns either side, its
	// card's edges' a column further out: see framed); else its line of
	// code, in its file's card (inside its edges)
	var s stop
	grow := ""
	if b.code >= 0 {
		if b.code >= len(m.paneCodes) || m.paneCodes[b.code].path != b.path {
			return boxSplice{}, false
		}
		at := m.paneCodes[b.code].at
		s = stop{from: at, to: at + 1, left: 1, right: 1}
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
	// As wide as the comment's inside (a line's: its card's), its card's
	// edges (a thread's bar beside them) kept either side
	ref := content[s.from]
	width := w(ref)
	inner := width - s.left - s.right
	if inner < 12 {
		return boxSplice{}, false
	}
	before, after := ansi.Cut(ref, 0, s.left), ansi.Cut(ref, width-s.right, width)
	el, er := s.left-1, width-s.right // (its card's edges' columns, see framed)
	rule := ansi.Cut(ref, 0, el) + cardLine.Render("├"+strings.Repeat("─", er-el-1)+"┤") + ansi.Cut(ref, er+1, width)
	var box []string
	for _, l := range lines(inner) {
		if l == cardRule {
			box = append(box, rule)
			continue
		}
		box = append(box, before+pad(cut(l, inner), inner)+after)
	}
	sp := boxSplice{at: s.to, lines: append([]string{rule}, box...), grow: grow, first: 1, box: len(box), left: s.left, right: s.right, group: s.group}
	if b.edit && s.to-s.from > 2 && isRule(ansi.Cut(content[s.from+1], el, er+1)) { // (its head kept, ruled off, as the comment shows it: its text alone the input, its label not told)
		sp.at, sp.drop, sp.lines, sp.above = s.from+2, s.to-s.from-2, box, 2
		return sp, true
	}
	if b.code >= 0 {
		sp.group = -1 // (its own: see talkBoxes)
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

// talkBoxLines: a's lines, width wide: its input (the comment's glyph its
// prompt), the people to mention (the emojis) under it, ruled off
// (cardRule)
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

// talkInputLines: a's input, width wide, the people to mention (the
// emojis) under it, ruled off (cardRule)
func (m *model) talkInputLines(a *ask, width int) []string {
	a.input.SetWidth(width)
	a.fit()
	a.input.Cursor.Style = plain().Transform(markCursor)
	if a.input.Value() == "" { // (the cursor on the placeholder's first letter: muted as it)
		a.input.Cursor.Style = dim.Transform(markCursor)
	}
	lines := strings.Split(a.input.View(), "\n")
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

// draftBoxLines: d's box, closed, width wide: dimmed, no title, its text
// as typed (as the input showed it), its glyph before it
func draftBoxLines(d talkDraft, width int) []string {
	room := max(width-5, 1)
	var lines []string
	for i, l := range strings.Split(d.text, "\n") {
		for k, row := range wrap(l, room, dim) {
			lead := "   "
			if i == 0 && k == 0 { // (its glyph, as the open box's prompt: no title)
				lead = gComment + "  "
			}
			lines = append(lines, " "+dim.Render(lead)+row)
		}
	}
	return lines
}

// openNewBox: a, the prompt just opened for a new comment on r, its box
// at the Discussion tab's bottom, the tab at its end (the pane as it is)
func (m *model) openNewBox(a *ask, r *board.Row) {
	m.boxIn(a, &talkBox{row: r.Key, tab: m.shownTab(), key: "new", code: -1, new: true, end: -1})
	m.scroll = math.MaxInt32 // (its end, as far as it goes: see paneBody; 0 there, counted from it)
	if m.fromEnd() {
		m.scroll = 0
	}
}

// newBoxOn: the new comment's prompt, its box at the bottom of the tab
// shown (nil: none there)
func (m *model) newBoxOn() *ask {
	a := m.ask
	if r := m.selected(); a == nil || a.talk == nil || !a.talk.new || r == nil || r.Key != a.talk.row || m.shownTab() != a.talk.tab {
		return nil
	}
	return a
}

// newBoxFoot: the new comment's box, width wide: no label (where it is
// says what it is), its input, the people to mention (the emojis) under it
func (m *model) newBoxFoot(a *ask, width int) []string {
	lines := m.talkBoxLines(a, max(width-2, 1))
	for i, l := range lines {
		if l != cardRule {
			lines[i] = strings.TrimPrefix(l, " ") // (cardBox's own margin)
		}
	}
	return cardBox(lines, width)
}

// newDraftOn: the new comment left on the row (its box closed), shown at
// the bottom of its Discussion tab, dimmed (ok false: none, not there)
func (m *model) newDraftOn() (talkDraft, bool) {
	r := m.selected()
	if r == nil || m.newBoxOn() != nil {
		return talkDraft{}, false
	}
	d, ok := m.talkDrafts[talkBox{row: r.Key, new: true, key: "new"}.draftKey()]
	return d, ok && m.shownTab() == d.box.tab
}

// newDraftFoot: d, the new comment left, as its box at the tab's bottom,
// width wide, dimmed (see draftBoxLines)
func newDraftFoot(d talkDraft, width int) []string {
	lines := draftBoxLines(d, max(width-2, 1))
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, " ")
	}
	box := cardBox(lines, width)
	for i := range box {
		box[i] = dimmed(box[i])
	}
	return box
}

// closeTalkBox: a's box closed (esc, sent): its tab beside the list again,
// as it was before it opened full screen
func (m *model) closeTalkBox(a *ask) {
	if a.back {
		m.detailFull = false
	}
}

// lineMarks: r's lines on tab its boxes are on, the open one's and the
// drafts left's, as threads marking them alone (MarkOnly): the bar along
// them, as a thread's (see markThread), their box under them
func (m *model) lineMarks(r *board.Row, tab int) []thread {
	var out []thread
	mark := func(b talkBox) {
		if b.row != r.Key || b.tab != tab || b.code < 0 || b.last.num == 0 {
			return
		}
		t := thread{MarkOnly: true, Path: b.path, Line: b.last.num, Side: b.last.side}
		if b.first != b.last && b.first.side == b.last.side {
			t.Start = b.first.num
		}
		out = append(out, t)
	}
	if a := m.ask; a != nil && a.talk != nil {
		mark(*a.talk)
	}
	for _, d := range m.talkDrafts {
		mark(d.box)
	}
	slices.SortFunc(out, func(a, b thread) int { // (a map's order: the same each time, see diffDrawn)
		return cmp.Or(cmp.Compare(a.Path, b.Path), a.Line-b.Line, a.Start-b.Start, cmp.Compare(a.Side, b.Side))
	})
	return out
}

// lineMarksKey: what lineMarks tells, as a key (see tabKey): the tab
// drawn again once a box opens, closes, is left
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
