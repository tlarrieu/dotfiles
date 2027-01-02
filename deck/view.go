package main

import (
	"deck/theme"
	"deck/ui"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func (m *model) listHeight() int { return max(m.height-1, 1) }

const splitMin = 120

// the list's and the details' widths (0: not shown)
func (m *model) panes() (listW, detailW int) {
	switch {
	case m.detailFull:
		return 0, m.width
	case m.width >= splitMin:
		listW = m.width * 52 / 100
		return listW, m.width - listW
	}
	return m.width, 0
}

func (m *model) View() string {
	if frame, ok := m.reused(); ok {
		return frame
	}
	m.pulse = pulse{}
	m.frame, m.drawn = m.draw(), true
	return m.frame
}

func (m *model) draw() string {
	if m.width == 0 {
		return ""
	}
	m.search.inPane, m.listDrawn = false, ""
	theme.UseMode(m.barModeOf())
	listW, detailW := m.panes()
	var body string
	switch {
	case m.help:
		help := lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.listHeight()).Render(m.helpWindow(m.listHeight()))
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, help)
	case m.confirm != nil:
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, m.viewConfirm(m.width))
	case m.ask != nil && !m.ask.pane && m.ask.talk == nil:
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, m.viewAsk(m.width, m.listHeight()))
	case detailW == 0:
		m.listDrawn = m.viewList(listW)
		body = m.listDrawn
	case listW == 0:
		body = m.detailPane(detailW)
	default:
		m.listDrawn = m.viewList(listW)
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.listDrawn, m.detailPane(detailW))
	}
	frame := lipgloss.JoinVertical(lipgloss.Left, body, m.viewBottom())
	if !m.help && m.confirm == nil {
		frame, _ = m.overTyped(frame)
	}
	if m.peekShown() != nil && (!m.peekDialog() || m.picker != nil && m.confirm == nil) {
		frame = m.viewPeek(frame)
	}
	if m.pool != nil && m.confirm == nil && !m.help {
		frame = m.overPool(frame)
	}
	if m.newticket != nil && !m.help && m.confirm == nil {
		frame = m.overNewTicket(frame)
	}
	if m.picker != nil {
		frame = m.overPicker(frame)
	}
	frame, spots := ui.NotePics(ui.Narrowed(frame))
	m.picSpots = append(spots, ui.NoteLinks(frame)...)
	frame, m.boxAt = ui.UnmarkBox(frame)
	return ui.PlaceCursor(frame)
}

// overPicker: the picker over frame, as high as it opened (it stays put as
// it filters); its place kept for the mouse.
func (m *model) overPicker(frame string) string {
	box := strings.Split(m.viewPicker(m.width), "\n")
	p := m.picker
	p.Wide = lipgloss.Width(box[0])
	p.Left = max((m.width-p.Wide)/2, 0)
	p.Top = max(strings.Count(frame, "\n")-len(box), 1)
	return ui.Overlay(frame, box, p.Left, p.Top)
}
