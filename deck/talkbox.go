package main

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Comment mode's box: a reply written right under the comment it answers,
// an edit in the comment's own place, in the tab (not a dialog): its
// input in a card, headed with what it is, as wide as the comment (inside
// its thread's card, its bar beside it), the people to mention, the
// emojis listed under it in the card. The tab scrolled to keep it in
// sight as it grows. Esc: what's typed kept, by row and comment (an
// edit's, changed), back in it next time (see talkDrafts)

// talkBox: where an inline prompt is: the row's, its tab's, the comment
// it's under (its stop's key, see stop.key), in its place (edit)
type talkBox struct {
	row   string
	tab   int
	key   string
	edit  bool
	was   string // an edit's: the comment's text, as it was
	label string // what it is, as it tells (a reply to bob's thread)
}

// draftKey: what b's draft is kept by (see talkDrafts)
func (b talkBox) draftKey() string {
	kind := "reply"
	if b.edit {
		kind = "edit"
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
	a.talk = &talkBox{row: r.Key, tab: m.shownTab(), key: key, edit: edit, was: was, label: label}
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
	i := slices.IndexFunc(m.paneStops, func(s stop) bool { return s.key == a.talk.key })
	if i < 0 {
		return fallBack()
	}
	s := m.paneStops[i]
	if s.from < 1 || s.to >= len(content) || s.from >= s.to {
		return fallBack()
	}
	// As wide as the comment's inside, its card's edges (a thread's bar
	// beside them) kept either side
	ref := content[s.from]
	width := w(ref)
	inner := width - s.left - s.right
	if inner < 12 {
		return fallBack()
	}
	before, after := ansi.Cut(ref, 0, s.left), ansi.Cut(ref, width-s.right, width)
	edge := func(l, mid, r string) string { // (a rule across its card: its edges' columns, see framed)
		return ansi.Cut(ref, 0, s.left-1) + cardLine.Render(l+strings.Repeat(mid, inner)+r) + ansi.Cut(ref, width-s.right+1, width)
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
	if a.talk.edit {
		at, drop = s.from, s.to-s.from
	} else {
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
