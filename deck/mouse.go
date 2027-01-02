package main

import (
	"deck/ui"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

const wheelLines = 3

// wheelRest: the row it's left on is fetched once the wheel rests this long
// (not each row it went by)
const wheelRest = 150 * time.Millisecond

type wheelRestMsg int

// Shift (or sideways) steps the tabs
func (m *model) wheel(msg tea.MouseMsg) bool {
	if by := map[tea.MouseButton]int{tea.MouseButtonWheelDown: wheelLines, tea.MouseButtonWheelUp: -wheelLines}[msg.Button]; m.help && m.confirm == nil && by != 0 {
		m.scrollHelp(by)
		return true
	}
	listW, detailW := m.panes()
	inline := m.ask != nil && (m.ask.pane || m.ask.talk != nil) || m.answer != nil // its Agent tab's prompt, comment mode's box, a request's card: the tab scrolled, no more
	if m.help || m.confirm != nil || m.ask != nil && !inline || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress ||
		msg.Y < 0 || msg.Y >= m.listHeight() {
		return false
	}
	dir, tabs := 0, msg.Shift
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		dir = 1
	case tea.MouseButtonWheelUp:
		dir = -1
	case tea.MouseButtonWheelRight: // sideways: as shift, some terminals' shift+wheel
		dir, tabs = 1, true
	case tea.MouseButtonWheelLeft:
		dir, tabs = -1, true
	default:
		return false
	}
	if tabs {
		if detailW == 0 || msg.X < listW || inline {
			return false
		}
		m.stepTab(dir)
		return true
	}
	if detailW == 0 || msg.X < listW {
		if inline {
			return false
		}
		m.move(m.cursor + dir)
		return true
	}
	m.scrolled = true
	m.detailScroll(dir <= 0, wheelLines)
	return true
}

// clickPic: a left click on an image, a link: it opened (peeked at, one deck
// shows); nil: none there, or a dialog up
func (m *model) clickPic(msg tea.MouseMsg) tea.Cmd {
	if m.help || m.confirm != nil || m.ask != nil || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress ||
		msg.Button != tea.MouseButtonLeft {
		return nil
	}
	for _, s := range m.picSpots {
		if msg.Y == s.Y && msg.X >= s.X && msg.X < s.End {
			if peekOf(s.Url) != nil {
				return tea.Batch(m.openPeek(s.Url), func() tea.Msg { return nil })
			}
			return m.browse(s.Url, s.Url)
		}
	}
	return nil
}

func (m *model) click(msg tea.MouseMsg) bool {
	if m.help || m.confirm != nil || m.ask != nil || m.answer != nil || m.picker != nil || m.pool != nil || msg.Action != tea.MouseActionPress {
		return false
	}
	if msg.Button == tea.MouseButtonRight {
		if !m.full() {
			return false
		}
		m.detailFull = false
		return true
	}
	if msg.Button != tea.MouseButtonLeft {
		return false
	}
	listW, detailW := m.panes()
	line := msg.Y
	if detailW == 0 || msg.X < listW {
		if line < len(m.shownRows) && m.shownRows[line] == doneLine {
			m.showDone = true
			m.refilter()
			return true
		}
		if line < len(m.shownRows) && m.shownRows[line] == awayLine {
			m.toggleArchive()
			return true
		}
		if line >= len(m.shownRows) || m.shownRows[line] < 0 || m.shownRows[line] >= len(m.visible) {
			return false
		}
		if at := m.shownRows[line]; at == m.cursor {
			m.detailFull = true
		} else {
			m.move(at)
		}
		return true
	}
	x := msg.X - listW - detailInset // a cell of padding
	for _, s := range m.tabSpots {
		if line == 0 && x >= s.X && x < s.End {
			if s.Tab != m.shownTab() {
				m.setTab(s.Tab)
			} else if talkTab(s.Tab) { // as its key again
				m.showTabKind(tabActivity)
			} else if codeTab(s.Tab) {
				m.showTabKind(tabDiff)
			} else if agentSide(s.Tab) {
				m.showTabKind(tabAgent)
			}
			return true
		}
	}
	return false
}

// inBox: the box typed in; nil: none
func (m *model) inBox() (*ui.BoxScroll, *textarea.Model) {
	switch {
	case m.newticket != nil:
		in := m.newticket.input()
		return &in.BoxScroll, &in.Input
	case m.ask != nil:
		return &m.ask.BoxScroll, &m.ask.Input
	case m.answer != nil && m.answer.typing:
		return &m.answer.BoxScroll, &m.answer.text
	}
	return nil, nil
}

func (m *model) boxMouse(msg tea.MouseMsg) bool {
	if m.help || m.confirm != nil || m.picker != nil {
		return false
	}
	s, in := m.inBox()
	return s != nil && s.Mouse(in, m.boxAt, msg, wheelLines)
}

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.boxMouse(msg) {
		return nil
	}
	if m.peekShown() != nil && !m.peekDialog() {
		return m.peekMouse(msg)
	}
	if m.picker != nil && !m.help && m.confirm == nil && (m.ask == nil || m.ask.pane) {
		return m.pickerMouse(msg)
	}
	if m.newticket != nil {
		return m.newTicketMouse(msg)
	}
	if cmd, handled := m.selectMouse(msg); handled {
		return cmd
	}
	if open := m.clickPic(msg); open != nil {
		return open
	}
	m.scrolled = false
	if m.wheel(msg) { // fetched once it rests
		if m.scrolled {
			m.gen--
		}
		if m.dragging() {
			m.picking.Scrolled = true
		}
		m.wheelSeq++
		seq := m.wheelSeq
		return tea.Tick(wheelRest, func(time.Time) tea.Msg { return wheelRestMsg(seq) })
	}
	if !m.click(msg) {
		return nil
	}
	return tea.Batch(m.pollTranscript(), m.fetchDetails())
}
