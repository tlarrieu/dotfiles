package main

import (
	"slices"
	"strings"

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
// edit's, changed), back in it next time (see talkDrafts)

// talkBox: where an inline prompt is: the row's, its tab's, the comment
// it's under (its stop's key, see stop.key), in its place (edit); else
// under a line of code (code: its row among paneCodes, of the file at
// path; key: its lines, as linesSaid tells them)
type talkBox struct {
	row   string
	tab   int
	key   string
	edit  bool
	code  int // (-1: a comment's)
	path  string
	was   string // an edit's: the comment's text, as it was
	label string // what it is, as it tells (a reply to bob's thread)
}

// draftKey: what b's draft is kept by (see talkDrafts)
func (b talkBox) draftKey() string {
	kind := "reply"
	switch {
	case b.edit:
		kind = "edit"
	case b.code >= 0:
		kind = "lines\x00" + b.path
	}
	return b.row + "\x00" + kind + "\x00" + b.key
}

// talkBoxed: a, the prompt just opened, put in the shown tab's comment
// keyed key (none: a dialog still), label telling what it is, as an
// edit's (was: its text), what's kept of it before written back
func (m *model) talkBoxed(a *ask, r *board.Row, key, label string, edit bool, was string) {
	if key == "" {
		return
	}
	m.boxIn(a, &talkBox{row: r.Key, tab: m.shownTab(), key: key, edit: edit, was: was, label: label, code: -1})
}

// boxIn: a, the prompt just opened, put where b tells, what's kept of it
// written back
func (m *model) boxIn(a *ask, b *talkBox) {
	a.talk = b
	if m.talkDrafts == nil {
		m.talkDrafts = map[string]string{}
	}
	if text, ok := m.talkDrafts[a.talk.draftKey()]; ok {
		a.input.SetValue(text)
		a.talk.label += " · as left"
	}
}

// keepTalkDraft: esc on a's box: what's typed kept (nothing, an edit's
// unchanged: none)
func (m *model) keepTalkDraft(a *ask) {
	if a.talk == nil {
		return
	}
	text := a.input.Value()
	if strings.TrimSpace(text) == "" || a.talk.edit && strings.TrimSpace(text) == strings.TrimSpace(a.talk.was) {
		delete(m.talkDrafts, a.talk.draftKey())
		return
	}
	m.talkDrafts[a.talk.draftKey()] = text
}

// keepUnsent: text, sent from a box (its draft key) but not taken: kept as
// its draft, back in it next time
func (m *model) keepUnsent(key, text string) {
	if m.talkDrafts == nil {
		m.talkDrafts = map[string]string{}
	}
	m.talkDrafts[key] = text
}

// dropTalkDraft: a sent, its draft no more
func (m *model) dropTalkDraft(a *ask) {
	if a.talk != nil {
		delete(m.talkDrafts, a.talk.draftKey())
	}
}

// talkBoxFrame: content (the tab's, framed: see talkFrame) with the box
// in it, its lines the comment's card's: under the comment (a reply,
// ruled off it, in its frame) or in its place (an edit); its first and
// last lines (-1: none there, its row, its tab not shown)
func (m *model) talkBoxFrame(content []string) (out []string, from, to int) {
	a := m.ask
	r := m.selected()
	if a == nil || a.talk == nil || r == nil || r.Key != a.talk.row || m.shownTab() != a.talk.tab {
		return content, -1, -1
	}
	// Its comment gone (fetched again, deleted), too narrow a pane: the
	// dialog instead, from the next frame on
	fallBack := func() ([]string, int, int) {
		a.talk = nil
		return content, -1, -1
	}
	// Where it goes: its comment, as a stop has it (its inside's columns
	// either side, its card's edges' a column further out: see framed);
	// else its line of code, in its file's card (inside its edges)
	var s stop
	if b := a.talk; b.code >= 0 {
		if b.code >= len(m.paneCodes) || m.paneCodes[b.code].path != b.path {
			return fallBack()
		}
		at := m.paneCodes[b.code].at
		s = stop{from: at, to: at + 1, left: 1, right: 1}
	} else {
		i := slices.IndexFunc(m.paneStops, func(s stop) bool { return s.key == b.key })
		if i < 0 {
			return fallBack()
		}
		s = m.paneStops[i]
	}
	if s.from < 1 || s.to >= len(content) || s.from >= s.to {
		return fallBack()
	}
	// As wide as the comment's inside (a line's: its card's), its card's
	// edges (a thread's bar beside them) kept either side
	ref := content[s.from]
	width := w(ref)
	inner := width - s.left - s.right
	if inner < 12 {
		return fallBack()
	}
	before, after := ansi.Cut(ref, 0, s.left), ansi.Cut(ref, width-s.right, width)
	el, er := s.left-1, width-s.right              // (its card's edges' columns, see framed)
	edge := func(left, mid, right string) string { // (a rule across its card)
		return ansi.Cut(ref, 0, el) + cardLine.Render(left+strings.Repeat(mid, er-el-1)+right) + ansi.Cut(ref, er+1, width)
	}
	var box []string
	for _, l := range m.talkBoxLines(a, inner) {
		if l == cardRule {
			box = append(box, edge("├", "─", "┤"))
			continue
		}
		box = append(box, before+pad(cut(l, inner), inner)+after)
	}
	at, drop := s.to, 0 // (a reply's: under the comment, a rule between them)
	switch {
	case a.talk.edit:
		at, drop = s.from, s.to-s.from
	case a.talk.code >= 0: // (under its line, ruled off it and what's next: but a rule there, its card's bottom)
		box = append([]string{edge("├", "─", "┤")}, box...)
		if next := ansi.Strip(content[at]); !strings.HasPrefix(next, "├") && !strings.HasPrefix(next, "╰") {
			box = append(box, edge("├", "─", "┤"))
		}
	default:
		box = append([]string{edge("├", "─", "┤")}, box...)
	}
	out = slices.Concat(content[:at], box, content[at+drop:])
	return out, at, at + len(box) - 1
}

// talkBoxLines: a's lines, width wide: what it is (its label), its input,
// the people to mention (the emojis) under it, ruled off (cardRule)
func (m *model) talkBoxLines(a *ask, width int) []string {
	room := max(width-2, 1)
	a.input.SetWidth(room)
	a.fit()
	a.input.Cursor.Style = plain().Transform(markCursor)
	if a.input.Value() == "" { // (the cursor on the placeholder's first letter: muted as it)
		a.input.Cursor.Style = dim.Transform(markCursor)
	}
	lines := []string{" " + accent.Render(gComment+" ") + dim.Render(a.talk.label)}
	for _, l := range strings.Split(a.input.View(), "\n") {
		lines = append(lines, " "+l)
	}
	var listed []string
	if found := a.mentions(); len(found) > 0 {
		listed = a.mentionLines(found, room)[1:]
	} else if picks := a.emojiPicks(); len(picks) > 0 {
		listed = a.emojiLines(picks, room)[1:]
	}
	if len(listed) > 0 {
		lines = append(lines, cardRule)
		for _, l := range listed {
			lines = append(lines, " "+l)
		}
	}
	return lines
}
