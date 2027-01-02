package main

import (
	"deck/board"
	"deck/ui"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// place: a row, its tab, how far the list and its details were scrolled
type place struct {
	key string
	tabPick
	offset, scroll int
}

func (m *model) here() place {
	p := place{tabPick: m.tabPick, offset: m.offset, scroll: m.scroll}
	if r := m.selected(); r != nil {
		p.key = r.Key
	}
	return p
}

// goBack: its row no longer listed: stays where it is
func (m *model) goBack(p place) {
	if at := m.visibleAt(p.key); at >= 0 {
		m.cursor, m.tabPick, m.offset, m.scroll = at, p.tabPick, p.offset, p.scroll
		m.pin.key = ""
	}
}

func (m *model) move(to int) {
	to = max(min(to, len(m.visible)-1), 0)
	if to != m.cursor {
		m.scroll, m.tabRow = 0, "" // landed on anew, back on it too
	}
	m.cursor = to
	if m.held != nil && m.visible[to].Key != m.held.key {
		m.refilter()
	}
}

// edit: a key on r's fields, the same on every row it applies to
func (m *model) edit(k string, r *board.Row) tea.Cmd {
	switch {
	case k == "e", k == "b":
		if m.mode == projectsMode {
			m.say("Nothing to archive in the projects' view")
			return nil
		}
		if archiveKey(r) == "" && r.Twin == nil && m.mode != archiveMode {
			return nil
		}
		if k == "b" {
			return m.snooze(r)
		}
		return m.archive(r)
	case k == " " && m.detailShown() && codeTab(m.shownTab()): // the tab shown's alone
		return m.seeCode(r)
	case k == " " && newsRow(r) && m.isNew(r): // first: what's to acknowledge, the next one
		m.markSeen(r)
	case k == " " && len(r.ToEnable) > 0:
		return m.handled(r)
	case r.Head != nil:
		return m.editSpace(k, r)
	case r.Ticket != nil && r.Ticket.Trashed() && strings.Contains("aplPD", k):
		m.say("%s: deleted, s restores it", r.Label())
	case r.Ticket != nil:
		if f := map[string]func(*board.Row) tea.Cmd{"s": m.setStatus, "a": m.assign, "p": m.setPriority,
			"l": m.labels, "P": m.moveTicket, "D": m.setDue, " ": m.acknowledgeTalk}[k]; f != nil {
			return f(r)
		}
	case r.Issue != nil && k == "s":
		return m.setIssueStatus(r)
	case r.Issue != nil && k == "a":
		return m.assignIssue(r)
	case prRow(r) && k == "s":
		return m.prStatus(r)
	case prRow(r) && k == "a":
		return m.requestReviews(r)
	case prRow(r) && k == " ":
		return m.acknowledge(r)
	case r.Ticket == nil && r.Issue == nil && r.Task != "" && k == "p": // a checkout of it too, as f
		return m.pushFor(r)
	case r.Ticket == nil && r.Issue == nil && !prRow(r) && k == "p":
		return m.push(r)
	}
	return nil
}

// nextSection: -1 goes to its own section's top first, as [[
func (m *model) nextSection(dir int) {
	if len(m.visible) == 0 {
		return
	}
	sec := func(i int) string { return m.sectionKey(m.visible[i]) }
	at, here := m.cursor, sec(m.cursor)
	if dir > 0 {
		for at < len(m.visible) && sec(at) == here {
			at++
		}
		if at < len(m.visible) {
			m.move(at)
		}
		return
	}
	if at > 0 && sec(at-1) == here { // inside its section: to its top
		for at > 0 && sec(at-1) == here {
			at--
		}
	} else if at > 0 {
		for at--; at > 0 && sec(at-1) == sec(at); at-- {
		}
	}
	m.move(at)
}

// nextWaiting: the cursor on the next row needing me, or whose agent is idle
// (dir: 1, else -1 the previous one), past the end back at the start; none
// shown: said so
func (m *model) nextWaiting(dir int) {
	n := len(m.visible)
	for i := 1; i <= n; i++ {
		if at := ((m.cursor+dir*i)%n + n) % n; !m.isAway(m.visible[at]) && (m.visible[at].NeedsMe || m.visible[at].Agent == "idle") {
			m.move(at)
			return
		}
	}
	m.say("Nothing needs you here, no agent idle")
}

// not drawn yet: nothing
func (m *model) center() {
	if len(m.rowLines) != len(m.visible) || len(m.visible) == 0 {
		return
	}
	m.offset = max(m.rowLines[m.cursor]-m.listHeight()/2, 0)
	m.pin.key = ""
}

// halfPage: the cursor moved as many lines, past a header if on one
func (m *model) halfPage(dir, half int) {
	if len(m.rowLines) != len(m.visible) || len(m.visible) == 0 {
		m.move(m.cursor + dir*half)
		return
	}
	last := m.rowLines[len(m.rowLines)-1]
	m.pin.key = ""
	m.offset = max(min(m.offset+dir*half, last+1+ui.B2i(m.listHeight() >= listGapMin)-m.listHeight()), 0)
	target := m.rowLines[m.cursor] + dir*half
	to := m.cursor
	if dir > 0 {
		for to < len(m.rowLines)-1 && m.rowLines[to] < target {
			to++
		}
	} else {
		for to > 0 && m.rowLines[to] > target {
			to--
		}
	}
	m.move(to)
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	switch {
	case k == "ctrl+c": // a box discarded; q quits
		cmd, taken := m.cancelKey()
		if !taken {
			return m.interruptAgent()
		}
		return cmd
	case k == "ctrl+s": // whatever's open, left as it is
		return m.gitKey()
	case k == "ctrl+z":
		if cmd, ok := m.undoDiscard(); ok {
			return cmd
		}
	}
	if cmd, ok := m.dialogKey(msg); ok {
		return cmd
	}
	if m.filtering {
		return m.filterKey(msg)
	}
	if m.search.Typing {
		return m.searchKey(msg)
	}

	if m.chord == "" { // line mode's keys; comment mode's
		if cmd, ok := m.lineKey(k); ok {
			return cmd
		}
		if cmd, ok := m.talkKey(k); ok {
			return cmd
		}
	}

	if m.chord != "" {
		return m.chordKey(k)
	}

	half := max(m.listHeight()/2, 1) // a window a few lines high: a line still
	if m.full() && m.fullKey(k, half) {
		return nil
	}
	if t := tabOfKey(k); t >= 0 { // a tab by its kind, wherever its pill
		m.showTabKind(t)
		return nil
	}
	switch k {
	case "q", "à": // à: my vim's; ctrl+c: whatever is open
		if m.mode == archiveMode {
			m.toggleArchive()
			return nil
		}
		return m.quit()
	case "esc": // the search's lit matches first; never quits (q does)
		if m.search.Query != "" {
			m.search.Query = ""
		} else if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.refilter()
		}
	case "j", "down", "ctrl+n": // j, k full screen: a line; ctrl+n, ctrl+p: a row still, but on a file
		m.move(m.cursor + 1)
	case "k", "up", "ctrl+p":
		m.move(m.cursor - 1)
	case "pgdown", "pgup": // the details shown, half their height (drawn: kept in them)
		if m.detailShown() {
			m.scrolled = true
			m.detailScroll(k == "pgup", half)
		}
	case "g", "z", "y":
		m.chord = k
	case "home", "end": // the details shown, to their top, their end; else the list, as gg, G
		if m.detailShown() {
			m.detailEdge(k == "end")
		} else if k == "home" {
			m.move(0)
		} else {
			m.move(len(m.visible) - 1)
		}
	case "G":
		m.move(len(m.visible) - 1)
	case "c":
		if r := m.selected(); r != nil && !m.busyOn(r) && m.detailShown() {
			switch tab := m.shownTab(); {
			case m.focused() && m.linesHere(r):
				return m.enterLines(r, false)
			case talkTab(tab):
				return m.enterTalk()
			case tab == tabMain && (prRow(r) || onLinear(r)):
				return m.editDescription(r)
			}
		}
	case "C":
		return m.newTicket()
	case "d":
		if r := m.selected(); r != nil && !m.busyOn(r) && m.detailShown() {
			switch {
			case m.focused() && m.linesHere(r):
				return m.enterLines(r, true)
			case talkTab(m.shownTab()):
				return m.newComment(r)
			}
		}
	case "v":
		if r := m.selected(); r != nil && !m.busyOn(r) {
			if r.Head != nil {
				return m.updateProject(r)
			}
			return m.submitReview(r)
		}
	case "s", "a", "p", "l", "P", "D", "e", "b", " ":
		if r := m.selected(); r != nil && !m.busyOn(r) {
			return m.edit(k, r)
		}
	case "þ", "ß": // the next row needing me or with an idle agent, the previous one (as ]], [[ in my vim)
		m.nextWaiting(map[string]int{"þ": 1, "ß": -1}[k])
	case "Þ", "ẞ":
		m.nextSection(map[string]int{"Þ": 1, "ẞ": -1}[k])
	case "ctrl+d", "ctrl+u": // as in vim: the list half a page on, the cursor where it was on screen
		if k == "ctrl+u" {
			m.halfPage(-1, half)
		} else {
			m.halfPage(1, half)
		}
	case "tab": // the details across the window, the list hidden; back beside it
		m.detailFull = !m.detailFull
	case "alt+tab", "alt+shift+tab": // kitty's ctrl+tab, which Bubble Tea can't tell from tab; a narrow window: nothing
		if m.detailShown() {
			m.stepTab(map[string]int{"alt+tab": 1, "alt+shift+tab": -1}[k])
		}
	case "é", "?": // the details searched, on, back
		return m.openSearch(k == "?")
	case "n", "N":
		m.searchNext(map[string]int{"n": 1, "N": -1}[k])
	case "ç":
		return m.openPool()
	case "ctrl+b":
		return m.pickProject()
	case "I":
		return m.promptProject()
	case "A":
		if r := m.selected(); r != nil {
			return m.annotate(r)
		}
	case "ctrl+f":
		m.filtering, m.filterFrom = true, m.here()
		m.filter.CursorEnd()
		return m.filter.Focus()
	case "r":
		return m.refreshAll()
	case "L":
		return m.signIn()
	case "alt+,", "ctrl+,": // ctrl+,: kitty sends alt+, in deck
		return m.editSettings()
	case "h":
		if m.detailShown() && agentSide(m.shownTab()) {
			m.toggleTools()
			return nil
		}
		m.toggleNoise(m.selected())
	case "w":
		return m.toggleViewed(m.selected())
	case "ctrl+k":
		m.alternate(m.selected())
	case "ctrl+t":
		m.pickFile(m.selected())
	default:
		if r := m.selected(); r != nil {
			return m.action(k, r)
		}
	}
	return nil
}

// dialogKey: a key while something's open over the board; false: nothing is
func (m *model) dialogKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch {
	case m.confirm != nil:
		return m.confirmKey(msg), true
	case m.answer != nil:
		return m.answerKey(msg), true
	case m.ask != nil && m.ask.pane && m.inlineOn(m.selected()) == nil: // its row gone from under it: closed, kept
		m.closeInline()
		return nil, true
	case m.ask != nil:
		return m.askKey(msg), true
	case m.picker != nil:
		return m.pickerKey(msg), true
	case m.newticket != nil:
		return m.newTicketKey(msg), true
	case m.pool != nil && !m.help:
		return m.poolKey(msg.String()), true
	case m.help:
		return m.helpKey(msg.String()), true
	}
	return nil, false
}

// filterKey: while the filter is typed
func (m *model) filterKey(msg tea.KeyMsg) tea.Cmd {
	switch k := msg.String(); k {
	case "enter", "down", "up", "esc":
		m.filtering = false
		m.filter.Blur()
		if k == "esc" {
			m.filter.SetValue("")
			m.refilter()
			m.goBack(m.filterFrom)
		}
		return nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.typed()
	return cmd
}

// chordKey: k, after the key that began it (m.chord)
func (m *model) chordKey(k string) tea.Cmd {
	chord := m.chord
	m.chord = ""
	switch chord + k {
	case "yy":
		if r := m.selected(); r != nil {
			return m.yank(r)
		}
	case "zz":
		m.center()
	case "za":
		m.showDone = !m.showDone
		m.refilter()
	case "zt":
		m.toggleTrash()
	case "gg": // the details full: their top
		if m.talkOn() {
			m.talkTo(talkFirst(m.paneStops, -1))
		} else if m.lineOn() {
			m.lines.at, m.lines.stop, m.lines.follow = 0, "", true
		} else if m.full() {
			m.detailEdge(false)
			m.jumpHunk(-2)
		} else {
			m.move(0)
		}
	case "g?":
		m.help, m.helpTop = true, 0
	case "ge":
		m.toggleArchive()
	case "gb", "gu":
		v := map[string]mode{"b": projectsMode, "u": nextMode}[k]
		if m.mode == v {
			v = stagesMode
		}
		m.view(v)
		if v == nextMode { // as super+u: on what needs me the most
			m.move(0)
		}
	case "gp": // wherever, whatever the row
		return m.pinSpaces()
	case "gd":
		return m.toggleDuty()
	case "gD":
		return m.pickDuty(nil)
	case "gs":
		return m.openIncident()
	}
	return nil
}

// fullKey: a key on the details full screen; false: as beside the list. half: a
// window, half its height
func (m *model) fullKey(k string, half int) bool {
	switch k {
	case "j", "down":
		m.scrolled = true
		m.detailDown()
		return true
	case "k", "up":
		m.scrolled = true
		m.detailUp()
		return true
	case "G":
		m.detailEdge(true)
		m.jumpHunk(2)
		return true
	case "ctrl+d", "ctrl+u":
		m.scrolled = true
		m.detailScroll(k == "ctrl+u", half)
		return true
	case "þ", "ß":
		dir := map[string]int{"þ": 1, "ß": -1}[k]
		if m.shownTab() == tabAgent {
			m.promptJump = dir
		}
		m.jumpHunk(dir)
		return true
	case "ctrl+n", "ctrl+p": // a diff a file at a time: file to file; else a row still
		if m.focused() && len(m.focusSpans) > 0 { // files to show: the last one, none further, stays
			m.stepFile(map[string]int{"ctrl+n": 1, "ctrl+p": -1}[k])
			return true
		}
	case "Þ", "ẞ": // the list's sections: not full screen
		return true
	}
	return false
}
