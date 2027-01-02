package main

import (
	"deck/turns"
	"deck/ui"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// The mouse's selection, in the Agent tab: within the card it starts in (a
// code block, its lines alone), copied as the button is let go.

// selectedIn: a tab as drawn: another one, its lines are no longer where they
// were
type selectedIn struct {
	session      string
	width, first int
	whole        bool
	view         turns.View
}

func (m *model) dragging() bool { return m.picking != nil && m.picking.Dragging }

func (m *model) selectingIn(session string) selectedIn {
	log := m.logs[session]
	if log == nil {
		return selectedIn{}
	}
	return selectedIn{session, log.width, log.first, log.whole, log.view}
}

// selectMouse: handled: the mouse's selecting, nothing else of its own
func (m *model) selectMouse(msg tea.MouseMsg) (cmd tea.Cmd, handled bool) {
	s := m.picking
	switch {
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.picking = nil
		return nil, m.startPicking(msg)
	case s == nil || !s.Dragging:
		return nil, false
	case msg.Action == tea.MouseActionMotion:
		s.Mouse = msg
		s.Follow(m.agentPane, m.detailLeft())
		if s.Edge != 0 && !s.Ticking {
			s.Ticking = true
			return ui.EdgeTick(), true
		}
		return nil, true
	case msg.Action == tea.MouseActionRelease:
		s.Mouse = msg
		s.Follow(m.agentPane, m.detailLeft())
		s.Dragging = false
		if !s.Scrolled && s.Scroll <= 0 { // held in place the while: back to its end
			m.scroll = s.Scroll
		}
		if !s.Moved { // a click
			m.picking = nil
			return m.clickPic(s.Press), true
		}
		return m.copyPicked(), true
	}
	return nil, false
}

// atEdge: a line more, while the mouse is held past the window's edge
func (m *model) atEdge() tea.Cmd {
	s := m.picking
	if s == nil || !s.Ticking {
		return nil
	}
	if !s.Dragging || s.Edge == 0 {
		s.Ticking = false
		return nil
	}
	m.detailScroll(s.Edge < 0, 1)
	s.Scrolled = true
	return ui.EdgeTick()
}

func (m *model) startPicking(msg tea.MouseMsg) bool {
	r := m.selected()
	if m.help || m.confirm != nil || m.picker != nil || m.pool != nil || m.ask != nil && !m.ask.pane || r == nil || m.shownTab() != tabAgent || m.selectedSession() != r.Session || !m.detailShown() {
		return false
	}
	s := m.agentPane.Start(msg, m.detailLeft(), &m.clicked)
	if s == nil {
		return false
	}
	s.Scroll = m.scroll
	m.picking = s
	return true
}

// litPicking: the tab's lines, the selection lit; as drawn from line from, n of
// them on rows top and on
func (m *model) litPicking(session string, lines []string, top, from, n, below int) []string {
	m.agentPane = ui.SelectPane{Of: m.selectingIn(session), Lines: lines, Top: top, From: from, N: n, Above: from > 0, Below: below > 0, Pinned: m.agentPane.Pinned}
	s := m.picking
	if s == nil {
		return lines
	}
	if s.Of != m.agentPane.Of || s.From.Line >= len(lines) || s.To.Line >= len(lines) {
		m.picking = nil
		return lines
	}
	if s.Dragging {
		s.Follow(m.agentPane, m.detailLeft())
	}
	if !s.Moved {
		return lines
	}
	return s.Lit(lines)
}

func (m *model) copyPicked() tea.Cmd {
	text := m.agentPane.Text(m.picking.Ends())
	if text == "" {
		m.picking = nil
		return nil
	}
	clip, said := m.clip, "Copied "+ui.Plural(len([]rune(text)), "character")
	if n := strings.Count(text, "\n"); n > 0 {
		said = "Copied " + ui.Plural(n+1, "line")
	}
	return func() tea.Msg {
		if err := clip(text); err != nil {
			return noteMsg{"Could not copy it: " + err.Error(), true}
		}
		return noteMsg{said, false}
	}
}

// detailLeft: the column the details' lines start at
func (m *model) detailLeft() int {
	listW, _ := m.panes()
	return listW + detailInset
}

func (m *model) selectedSession() string {
	in, _ := m.agentPane.Of.(selectedIn)
	return in.session
}
