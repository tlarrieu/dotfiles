package main

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+c: the box open (a comment's, a reply's, an edit's, a line's
// comment or note, the Agent tab's prompt, a text dialog) discarded,
// what's typed gone, the draft it was opened on too (an edit: its comment
// as it was; my note's: the note cleared); ctrl+z, while its note
// shows, brings it back as it was (esc: closed, kept). In a picker, a confirm, an agent's question, the
// filter, the search: as esc; an Agent tab, its agent run by deck's daemon: its turn
// interrupted (see interruptAgent); anywhere else, nothing (q quits)

// discardLife: how long a discard can be undone (its note shown as long)
const discardLife = 6 * time.Second

// discarded: the box last discarded, until when it can come back, the
// drafts dropped with it (a comment's, a prompt's: put back with it)
type discarded struct {
	ask       *ask
	until     time.Time
	talkDraft *talkDraft
	prompt    *promptDraft
	undo      func() // what it was on, dropped with it, back (see ask.dropped)
	full      bool   // the details full screen, as it was open
}

// cancelKey: ctrl+c: the box open discarded; a picker, a confirm, an
// agent's question, the filter, the search typed: as esc; else nothing (whether it
// was taken: false, nothing open to cancel)
func (m *model) cancelKey() (tea.Cmd, bool) {
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	switch {
	case m.confirm != nil:
		return m.confirmKey(esc), true
	case m.answer != nil:
		return m.answerKey(esc), true
	case m.ask != nil:
		m.discardAsk(m.ask)
		return nil, true
	case m.picker != nil:
		return m.pickerKey(esc), true
	case m.filtering || m.search.typing:
		return m.key(esc), true
	}
	return nil, false
}

// discardAsk: a's box closed, what's typed dropped, its draft too; kept
// to bring back (ctrl+z), told so; nothing typed nor kept: closed alone
func (m *model) discardAsk(a *ask) {
	d := &discarded{ask: a, full: m.detailFull, until: time.Now().Add(discardLife)}
	what := "Comment"
	switch {
	case a.pane:
		what = "Prompt"
		if p, ok := m.drafts[a.session]; ok {
			d.prompt = &p
		}
		m.dropDraft(a.session)
		m.ask = nil
		if a.back {
			m.detailFull = false
		}
	default:
		if a.talk == nil {
			what = "Text"
		} else if t, ok := m.talkDrafts[a.talk.draftKey()]; ok {
			d.talkDraft = &t
		}
		m.dropTalkDraft(a)
		m.closeTalkBox(a)
		m.ask = nil
	}
	told := what + " discarded"
	if a.dropped != nil {
		told, d.undo = a.dropped()
	}
	if strings.TrimSpace(a.input.Value()) == "" && d.prompt == nil && d.talkDraft == nil && d.undo == nil {
		m.discard = nil
		return
	}
	m.discard = d
	m.say("%s · ctrl+z to bring it back", told)
	m.noteUntil = d.until
}

// undoDiscard: ctrl+z: the box last discarded back, as it was (its row
// selected, its tab shown, its drafts kept again), while it can be
// (see discardLife); its row no longer listed: said so. Nothing to bring
// back, a box open over it: nothing (false: not taken)
func (m *model) undoDiscard() (tea.Cmd, bool) {
	d := m.discard
	if d == nil || m.ask != nil || m.picker != nil || m.confirm != nil || m.answer != nil {
		return nil, false
	}
	m.discard = nil
	if time.Now().After(d.until) {
		return nil, true
	}
	a := d.ask
	row, tab := "", -1
	switch {
	case a.pane:
		row, tab = a.row, tabAgent
	case a.talk != nil:
		row, tab = a.talk.row, a.talk.tab
	}
	if row != "" {
		at := -1
		for i, r := range m.visible {
			if r.Key == row {
				at = i
			}
		}
		if at < 0 {
			m.warn("Can't bring it back: its row is no longer listed")
			return nil, true
		}
		if m.cursor != at {
			m.move(at)
		}
		if m.shownTab() != tab {
			m.setTab(tab)
		}
		m.detailFull = d.full
	}
	if d.prompt != nil {
		m.keepDraft(a.session, *d.prompt)
	}
	if d.undo != nil {
		d.undo()
	}
	if d.talkDraft != nil {
		if m.talkDrafts == nil {
			m.talkDrafts = map[string]talkDraft{}
		}
		m.talkDrafts[d.talkDraft.box.draftKey()] = *d.talkDraft
	}
	m.ask = a
	m.note = ""
	return a.input.Focus(), true
}
