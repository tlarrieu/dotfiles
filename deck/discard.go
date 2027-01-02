package main

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+c discards the open box and its draft; ctrl+z brings it back (esc
// keeps it). In a picker, a confirm, an agent's question, the filter or the
// search: as esc. On a daemon agent's Agent tab: its turn interrupted.
// Elsewhere nothing; q quits.

// discardLife: how long a discard can be undone; its note shows as long.
const discardLife = 6 * time.Second

// discarded: the last box discarded, with its drafts, and until when it can
// come back.
type discarded struct {
	ask       *ask
	ticket    *newTicket // one being written, instead
	until     time.Time
	talkDraft *talkDraft
	prompt    *promptDraft
	undo      func()
	full      bool // the details full screen, as it was open
}

// boxOpen: ctrl+c closes it first
func (m *model) boxOpen() bool {
	return m.confirm != nil || m.answer != nil || m.ask != nil || m.newticket != nil || m.picker != nil || m.filtering || m.search.Typing
}

// cancelKey: false when nothing was open to cancel.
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
	case m.newticket != nil:
		m.discardTicket()
		return nil, true
	case m.filtering || m.search.Typing:
		return m.key(esc), true
	}
	return nil, false
}

// discardAsk: a box's text is kept to bring back with ctrl+z, and told so;
// nothing typed: closed alone.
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
		delete(m.leftTexts, a.leftKey)
		m.closeTalkBox(a)
		m.ask = nil
	}
	told := what + " discarded"
	if a.dropped != nil {
		told, d.undo = a.dropped()
	}
	if strings.TrimSpace(a.Input.Value()) == "" && d.prompt == nil && d.talkDraft == nil && d.undo == nil {
		m.discard = nil
		return
	}
	m.discard = d
	m.say("%s · ctrl+z to bring it back", told)
	m.noteUntil = d.until
}

// undoDiscard: false when nothing to bring back, or a box is open over it.
// Its row no longer listed: said so.
func (m *model) undoDiscard() (tea.Cmd, bool) {
	d := m.discard
	if d == nil || m.ask != nil || m.newticket != nil || m.picker != nil || m.confirm != nil || m.answer != nil {
		return nil, false
	}
	m.discard = nil
	if time.Now().After(d.until) {
		return nil, true
	}
	if d.ticket != nil {
		m.newticket, m.note = d.ticket, ""
		return d.ticket.focus(), true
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
		at := m.visibleAt(row)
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
	return a.Input.Focus(), true
}
