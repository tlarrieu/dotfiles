package main

import (
	"deck/board"
	"deck/diff"
	"deck/glyphs"
	"deck/theme"
	"deck/turns"
	"deck/ui"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// No rule parts the details from the list: their cards do.
const detailInset = 1

// keysHint: how to list the keys, at line's right end when room; none for a peek
// (its keys are on the bottom line).
func (m *model) keysHint(line string, width int) string {
	keys := theme.Dim.Render("g? keys")
	if m.peekOn != nil || ui.Width(line)+2+ui.Width(keys) > width {
		return line
	}
	return ui.Pad(line, width-ui.Width(keys)) + keys
}

func (m *model) agentContent(r *board.Row, width int) []string {
	switch {
	case m.eggFor(r) == eggFailed:
		return unspawnedTab(m.unspawnedWhy(r), width)
	case r.Session == "":
		// Not known yet (agent-pr's, once it fetched the pull request).
		text := glyphs.Prompt + " " + m.spawnPrompt(r)
		if text == glyphs.Prompt+" " {
			text = "Its prompt on its way"
			if r.Task != "" && r.Number != 0 {
				text = "Its prompt to " + r.Task + " it on its way, once agent-pr has fetched #" + itoa(r.Number)
			}
		}
		return m.workingCard(ui.Wrap(text, max(width-4, 1), theme.Dim.Faint(true)), starting, width)
	}
	// At work on a prompt sent, not in its transcript yet: Thinking on that
	// card, not the last turn's.
	typing := m.inlineOn(r) != nil
	running := r.Agent == "running"
	onSent := running && m.sending(r.Session) >= 0
	return m.agentTab(r.Session, running && !onSent, typing, width)
}

// agentFoot: pinned under the transcript, whatever its scroll
func (m *model) agentFoot(r *board.Row, width int) []string {
	if r == nil || r.Session == "" || m.eggFor(r) == eggFailed {
		return nil
	}
	onSent := r.Agent == "running" && m.sending(r.Session) >= 0
	foot := m.requestCard(r.Session, width)
	if m.peekOn != nil {
		return foot
	}
	return append(foot[:len(foot):len(foot)], m.promptTail(r.Session, onSent, width)...)
}

// paneDraw: the pane as it's put together, by paneBody's steps in turn
type paneDraw struct {
	content       []string
	agent, sticky bool
	width         int

	top    []string // the tabs, then the head
	head   []string
	join   bool
	border string // the card's top one, gone for the head's rule

	// What it scrolls to: a stop in comment mode (nil: none), line mode's line,
	// a box typed in (-1: none)
	follow                 *stop
	lineAt, boxFrom, boxTo int

	// pinned, foot, pop: the Agent tab's foot, pinned under the transcript,
	// its input box always; else a tab's own foot, pinned at the pane's
	// bottom.
	pinned, foot, pop []string
	reserve           int // the foot's lines kept: it grows over the content
	avail, room       int // the lines under top; the content's
	past              int // blank under it, all shown above it once
}

// paneBody: joined (join), the head's bottom border is a rule and the card's
// top border goes; else the content sits straight under it.
func (m *model) paneBody(tabs, head []string, join bool, content []string, agent, sticky bool, width, height int) string {
	p := &paneDraw{content: content, agent: agent, sticky: sticky, width: width, head: head, join: join}
	m.paneTop(p, tabs)
	m.paneFeet(p, height)
	m.scrollPane(p)
	m.cutPane(p)
	return p.stacked()
}

func (m *model) paneTop(p *paneDraw, tabs []string) {
	p.lineAt, p.boxFrom, p.boxTo = -1, -1, -1
	if !p.agent {
		p.content, p.boxFrom, p.boxTo = m.talkBoxes(p.content)
		p.content, p.follow = m.talkFrame(p.content)
		p.content, p.lineAt = m.lineFrame(p.content)
	}
	m.paneDrop = 0
	if len(tabs) > 0 {
		p.top = []string{m.keysHint(strings.Join(tabs, " "), p.width), ""}
	}
	card := len(p.content) > 0 && strings.HasPrefix(ansi.Strip(p.content[0]), "╭")
	switch {
	case len(p.head) > 0 && p.join && card && !p.agent:
		p.border, p.content = p.content[0], p.content[1:]
		up := diff.Marks{Hunks: m.paneHunks, Files: m.paneFiles}.Shifted(-1)
		m.paneHunks, m.paneFiles = up.Hunks, up.Files
		m.paneDrop = 1
		if p.lineAt > 0 {
			p.lineAt--
		}
		if p.boxFrom > 0 {
			p.boxFrom, p.boxTo = p.boxFrom-1, p.boxTo-1
		}
	case len(p.head) == 0 && card && len(p.top) > 0:
		// No head: a card's border gap enough, its own. Told by the
		// content unscrolled: scrolled, all of it a line up (the border
		// going first), the room the same
		p.top = p.top[:1]
	}
	if len(p.head) > 0 {
		p.top = append(append(p.top[:min(len(p.top), 1)], p.head...), "")
	}
}

func (m *model) paneFeet(p *paneDraw, height int) {
	if p.agent {
		r := m.selected()
		p.pinned = m.agentFoot(r, p.width)
		if a := m.inlineOn(r); a != nil {
			p.foot, p.pop = m.promptCard(a, p.width), m.promptPop(a, p.width)
			p.reserve = len(p.foot)
			if a.reserved >= 0 {
				p.reserve = min(a.reserved, len(p.foot))
			}
		} else if m.peekOn == nil {
			p.foot = m.agentBox(r, p.width)
			p.reserve, m.boxRows = len(p.foot), len(p.foot)
			if r != nil {
				m.boxRow = r.Key
			}
		}
		if over := len(p.top) + len(p.pinned) + p.reserve - height; over > 0 {
			p.pinned = p.pinned[min(over, len(p.pinned)):]
		}
	} else {
		p.pinned = m.paneFoot
		if a := m.newBoxOn(); a != nil {
			p.foot = m.newBoxFoot(a, p.width)
			p.reserve = len(p.foot)
		} else if d, ok := m.newDraftOn(); ok {
			p.foot = newDraftFoot(d, p.width)
			p.reserve = len(p.foot)
		}
	}
	p.avail = max(height-len(p.top), 0)
	p.room = max(p.avail-len(p.pinned)-p.reserve, 0)
	// What the prompt hides, its own rows aside; scrolled past the end at
	// most. None open: none.
	hides := max(min(len(p.content), p.room)+len(p.pinned)-max(p.avail-len(p.foot), 0), 0)
	m.pastEnd = 0
	if len(p.foot) > 0 && m.fromEnd() {
		m.pastEnd = hides
	}
}

// scrollPane: m.scroll, to what's followed, jumped to or held in place; then
// within its ends
func (m *model) scrollPane(p *paneDraw) {
	lines, room, r := len(p.content), p.room, m.selected()
	if p.follow != nil { // under what's above told; a file's head pinned.
		m.scroll = talkScroll(*p.follow, lines, room, 1+2*ui.B2i(p.sticky), m.fromEnd())
	}
	if p.lineAt >= 0 && p.follow == nil {
		m.scroll = lineScroll(m.scroll, p.lineAt, room, hunkTop*ui.B2i(p.sticky))
	}
	if p.boxFrom >= 0 {
		m.scrollToBox(p)
	}
	jumped := p.sticky && m.hunkJump != 0 && m.landHunk(lines, room)
	jumped = p.sticky && m.fileJump != "" && m.landFile(lines, room) || jumped
	if a := m.newBoxOn(); a != nil && !p.agent && !m.fromEnd() { // at its end as it opened, kept there as the box grows; from its end, there as is
		end := max(lines-room, 0)
		if a.talk.end < 0 || m.scroll >= a.talk.end {
			m.scroll = end
		}
		a.talk.end = end
	}
	if p.agent && r != nil {
		m.holdScroll(r.Session, p.width, lines-room)
		m.landPrompt(p.content, room)
	}
	jumped = m.landSearch(p.content, p.width, room, len(p.top), searchLead(p.agent, p.sticky)) || jumped
	if p.agent && r != nil && m.scroll > 0 && m.scroll >= lines-room && m.cutShort(r.Session) {
		m.older = r.Session
	}
	m.scroll = max(min(m.scroll, max(lines-room, 0)), -m.pastEnd)
	if p.sticky { // past what's left of a file under its pinned head; not off the cursor.
		if p.follow == nil && !jumped && p.lineAt < 0 && !m.lineOn() {
			m.scroll = max(min(ui.SnapSticky(p.content, m.scroll, room, m.scroll >= m.drawnScroll), max(lines-room, 0)), 0)
		}
		m.drawnScroll = m.scroll
	}
}

// scrollToBox: all of it, its top first: taller than the window, its input's
// last lines kept in sight
func (m *model) scrollToBox(p *paneDraw) {
	flip := func(s int) int { return len(p.content) - p.room - s }
	top := m.scroll
	if m.fromEnd() {
		top = flip(top)
	}
	top = lineScroll(top, p.boxTo, p.room, 0)
	top = lineScroll(top, p.boxFrom, p.room, 0)
	top = max(top, p.boxTo-p.room+1)
	if m.scroll = top; m.fromEnd() {
		m.scroll = flip(top)
	}
}

// cutPane: the content's lines in sight, its edges telling what's hidden
func (m *model) cutPane(p *paneDraw) {
	p.past = max(-m.scroll, 0)
	all, full := len(p.content), p.content
	start, end := m.scroll, min(m.scroll+p.room, all)
	if m.fromEnd() {
		end = all - max(m.scroll, 0)
		start = max(end-(p.room-p.past), 0)
	}
	m.paneFrom, m.paneTo = start, end
	if r := m.selected(); p.agent && r != nil {
		seen := min(end-start, max(p.avail-len(p.foot), 0)) // (over the prompt)
		full = m.litPicking(r.Session, full, len(p.top), start, seen, all-start-seen)
	}
	content := ui.Unmarked(m.search.LightHits(full[start:end:end], start)) // the tab's as built, kept: never appended over
	// What's hidden above, below, told on the window's edges; joined, above
	// on the head's bottom rule, no line of the card's taken for it
	joined := len(p.head) > 0 && p.join && !p.agent && len(content) > 0 && ui.InCard(content[0])
	rule, above := "", start
	if len(p.head) > 0 {
		rule = ui.HeadBottom(joined, p.width)
	}
	if joined && start > 0 {
		rule, above = ui.Dashed("├", "┤", ui.Hidden("↑", start), p.width), 0
	}
	content = ui.Torn(content, above, all-end, p.width)
	if p.sticky {
		content = ui.Unmarked(stickyHead(full, start, content, p.width))
		content = hunkArrow(content, start, m.hunkShown(start, start+len(content)))
	}
	if p.agent {
		content, m.agentPane.Pinned = turns.PinPrompt(full, start, content, p.width)
		content = ui.Uncopied(content)
	}
	if len(p.head) > 0 {
		rule = edgesJoined(rule, p.head)
		if joined && p.border != "" {
			rule = columnsJoined(rule, p.border, content[0])
		}
		p.top[len(p.top)-1] = rule
	}
	p.content = content
}

// columnsJoined: the head's bottom rule, the columns of the card under it
// (its top border, gone; its first line) joined to it
func columnsJoined(rule, border, first string) string {
	edges, under := []rune(ansi.Strip(border)), []rune(ansi.Strip(first))
	for col := 1; col < min(len(edges), len(under))-1; col++ {
		if edges[col] != '┬' || under[col] != '│' {
			continue
		}
		if on := []rune(ansi.Strip(rule)); col < len(on) && on[col] == '┴' {
			rule = ansi.Cut(rule, 0, col) + theme.CardLine.Render("┼") + ansi.Cut(rule, col+1, ui.Width(rule))
		} else {
			rule = ui.Joint(rule, col, "┬")
		}
	}
	return rule
}

func (p *paneDraw) stacked() string {
	// The room left blank over what's pinned, right over the box, however
	// short the tab.
	gap := 0
	if len(p.foot) > 0 || !p.agent && len(p.pinned) > 0 {
		gap = max(p.avail-p.reserve-len(p.content)-len(p.pinned)-p.past, 0)
	}
	body := append(append(append(p.content, make([]string, gap)...), p.pinned...), make([]string, p.past)...)
	under := max(min(len(body), p.avail-len(p.foot)), 0)
	clip := lipgloss.NewStyle().MaxWidth(p.width)
	lines := append([]string{}, p.top...)
	for _, l := range append(ui.OverPop(body[:under], p.pop, under), p.foot...) {
		lines = append(lines, clip.Render(l))
	}
	return strings.Join(lines, "\n")
}

// tail: an Agent tab as last drawn: the lines that didn't fit its window,
// for that width and fold state.
type tail struct {
	over, width int
	open        bool
}

// holdScroll: a scrolled-up Agent tab keeps what's read in place as lines
// come or go under it; at its end it stays there. over: lines not fitting
// its window.
func (m *model) holdScroll(session string, width, over int) {
	now := tail{over, width, m.toolsOpen}
	if was, ok := m.tails[session]; ok && (m.scroll > 0 || m.dragging()) && was.width == now.width && was.open == now.open {
		m.scroll = max(m.scroll+now.over-was.over, min(m.scroll, 0))
	}
	if m.tails == nil {
		m.tails = map[string]tail{}
	}
	m.tails[session] = now
}

// stickyHead: the topmost card's border and head pinned over the window's
// first three lines, while its own top is scrolled past; else snapped past.
func stickyHead(full []string, start int, lines []string, width int) []string {
	top, bottom, ok := ui.StickyCard(full, start)
	if !ok || len(lines) < 4 || ui.StickyContent(full, start, bottom, len(lines)) < 3 {
		return lines
	}
	lines = append([]string{}, lines...)
	line := ui.EdgeLine(full[top])
	lines[0] = ui.CellJoined(ui.DashedIn("╭", "╮", ui.Hidden("↑", start), width, line), full[top], '┬')
	lines[1] = full[top+1]
	lines[2] = line.Render("├" + strings.Repeat("─", max(width-2, 0)) + "┤")
	if rule := full[top+2]; strings.HasPrefix(ansi.Strip(rule), "├") {
		lines[2] = rule
	}
	return lines
}

// paneHead: the stage's glyph in a cell of its own, a rule parting it; by:
// who opened it, dimmed in parens, "" none. In a card, paneBody leaves its
// bottom border.
func paneHead(glyph, id, title, by, note string, width int) []string {
	return paneHeadBadge(glyph, id, title, by, note, nil, width)
}

// paneHeadBadge: paneHead with badges in cells at the title's end, their
// edges down the title's lines. Too wide beside it: a line of their own
// under the title.
func paneHeadBadge(glyph, id, title, by, note string, badges []string, width int) []string {
	if title == "" {
		return nil
	}
	text := title
	if id != "" {
		text = id + " " + title
	}
	tail := ""
	if by != "" {
		tail = "(" + by + ")"
		text += " " + tail
	}
	cell := ""
	if glyph != "" {
		cell = "  " + theme.CardLine.Render("│") + " "
	}
	full := width - 4 - ui.Width(cell)
	room := full
	var badge, blank string // on its first line; on the others, blank, their edges kept.
	for _, b := range badges {
		badge, blank = badge+ui.CardCell+b, blank+ui.CardCell+strings.Repeat(" ", ui.Width(b))
		room -= ui.Width(b) + 3
	}
	wrapped := func(room int) []string {
		lines := strings.Split(ansi.Wrap(text, max(room, 1), ""), "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
		return lines
	}
	lines := wrapped(room)
	below := ""
	if badge != "" && len(lines) > 1 {
		lines, below, badge, blank = wrapped(full), badge, "", ""
	}
	// The tail's part on each line (wrapped, it may span a few: from the
	// last one up)
	dimmed := make([]int, len(lines))
	for i, rest := len(lines)-1, tail; i >= 0 && rest != ""; i-- {
		if l := lines[i]; strings.HasSuffix(rest, l) {
			dimmed[i], rest = len(l), strings.TrimRight(strings.TrimSuffix(rest, l), " ")
		} else if strings.HasSuffix(l, rest) {
			dimmed[i], rest = len(rest), ""
		} else {
			break
		}
	}
	for i, l := range lines {
		head, body, end := "", l[:len(l)-dimmed[i]], l[len(l)-dimmed[i]:]
		if i == 0 && id != "" && strings.HasPrefix(body, id) {
			head, body = id, body[len(id):]
		}
		lines[i] = ""
		if body != "" {
			lines[i] = theme.Bold.Render(body)
		}
		if head != "" {
			lines[i] = theme.Dim.Render(head) + lines[i]
		}
		if end != "" {
			lines[i] += theme.Dim.Render(end)
		}
		if i == 0 && glyph != "" {
			lines[i] = theme.Plain().Render(glyph) + cell[1:] + lines[i]
		} else {
			lines[i] = cell + lines[i]
		}
		if i == 0 {
			lines[i] += badge
		} else {
			lines[i] += blank
		}
	}
	sizes := -1
	if below != "" {
		sizes = len(lines) + 1
		lines = append(lines, ui.CardRule, cell+below)
	}
	// My note: under the head, a rule between, as markdown; its glyph dimmed
	// in the glyph's cell.
	rule := -1
	noteW := width - 4 - ui.Width(cell)
	if glyph == "" { // no glyph: the note's own glyph leads each line, two cells less wide.
		noteW -= 2
	}
	if body := noteLines(note, max(noteW, 1)); len(body) > 0 {
		rule = len(lines) + 1
		lines = append(lines, ui.CardRule)
		for i, l := range body {
			switch {
			case i == 0 && glyph != "":
				l = theme.Dim.Render(gAnnotation+" ") + cell[2:] + l // its second cell dimmed too: kitty draws it over both.
			case i == 0:
				l = theme.Dim.Render(gAnnotation+" ") + l
			case glyph != "":
				l = cell + l
			default:
				l = "  " + l
			}
			lines = append(lines, l)
		}
	}
	box := ui.CardBox(lines, width)
	if glyph != "" {
		box[0] = ui.Joint(box[0], headSplit, "┬")
		for _, r := range []int{sizes, rule} {
			if r >= 0 {
				box[r] = ui.Joint(box[r], headSplit, "┼")
			}
		}
	}
	return box[:len(box)-1]
}

func noteLines(note string, width int) []string {
	if strings.TrimSpace(note) == "" {
		return nil
	}
	return ui.TrimBlank(ui.Markdown(note, width, theme.Plain()))
}

const headSplit = 4

func edgesJoined(rule string, head []string) string {
	last := []rune(ansi.Strip(head[len(head)-1]))
	for col := headSplit; col < len(last)-1; col++ {
		if last[col] == '│' {
			rule = ui.Joint(rule, col, "┴")
		}
	}
	return rule
}

func (m *model) rowHead(r *board.Row, width int) []string {
	head := m.titleHead(r, width)
	said := m.notRefreshed(r)
	if said == "" || len(head) == 0 {
		return head
	}
	box := ui.CardBox(append([]string{ui.CardRule}, ui.Clipped(ui.Wrap(said, max(width-4, 1), theme.Red), 2)...), width)
	return append(append(head, edgesJoined(box[1], head)), box[2:len(box)-1]...)
}

// notRefreshed: "": what the tab shows is as fresh as can be
func (m *model) notRefreshed(r *board.Row) string {
	var f *fetched
	switch m.shownTab() {
	case tabMain, tabActivity, tabNews:
		if r.Issue != nil {
			if ev := m.issues[r.Issue.ID]; ev != nil {
				f = &ev.fetched
			}
		} else if r.Ticket != nil {
			if d := m.tickets[r.Ticket.ID]; d != nil {
				f = &d.fetched
			}
		} else if r.Head != nil {
			if d := m.projects[r.Key]; d != nil {
				f = &d.fetched
			}
		} else if d := m.details[detailKey(r)]; d != nil {
			f = &d.fetched
		}
	case tabDiff, tabNew:
		if d := m.diffs[workKey(m.codeDir(r))]; d != nil && d.code.Behind && diffPR(r) != nil {
			return "As on GitHub: its checkout here is behind, what's changed there isn't shown"
		}
		if d := m.wholeOf(r); d != nil {
			f = &d.fetched
		}
	}
	if f == nil || f.err == "" || f.at.IsZero() {
		return ""
	}
	return "As of " + ago(f.at, m.now) + ". " + firstLine(f.err)
}

func (m *model) titleHead(r *board.Row, width int) []string {
	note := m.noteOf(r)
	switch {
	case r.Issue != nil:
		return paneHead(groupGlyphs[sectionOf(r)], r.Issue.Short, r.Title, "", note, width)
	case r.Ticket != nil:
		return paneHead(groupGlyphs[sectionOf(r)], r.Ticket.ID, r.Title, r.Ticket.Creator, note, width)
	case r.Head != nil:
		return paneHead(spaceGlyph(*r.Head), "", r.Title, "", note, width)
	}
	r = detailRow(r)
	id := ""
	if r.Number != 0 {
		id = fmt.Sprintf("#%d", r.Number)
	}
	glyph := groupGlyphs[sectionOf(r)]
	if r.Group == board.Review { // a review, in whichever section: the loupe
		glyph = gLoupe
	}
	return paneHeadBadge(glyph, id, r.Title, r.Creator, note, append(baseBadge(r), m.diffSize(r)...), width)
}

const baseW = 40

// baseBadge: the pull request it's on, else its base branch; none on the
// default one
func baseBadge(r *board.Row) []string {
	switch {
	case r.On != nil:
		return []string{theme.Dim.Render(glyphs.Stack + " on " + r.On.Label())}
	case r.Base != "":
		return []string{theme.Dim.Render(glyphs.Stack + " on " + ui.Cut(r.Base, baseW))}
	}
	return nil
}

// diffSize: a cell each for code, specs and noise on the pane's head, dimmed
// while the Code tab doesn't show it. A pull request's before its diff is
// fetched: GitHub's count.
func (m *model) diffSize(r *board.Row) []string {
	p := detailRow(r)
	pr := p != nil && prRow(p)
	if !pr && (!workDiff(r) || r.Ticket != nil || r.Issue != nil) {
		return nil
	}
	counts := func(n [2]int) string {
		return theme.Green.Render(fmt.Sprintf("+%d", n[0])) + " " + theme.Red.Render(fmt.Sprintf("−%d", n[1]))
	}
	cell := func(glyph string, n [2]int, shown bool) string {
		if !shown {
			return theme.Dim.Render(fmt.Sprintf("%s +%d −%d", glyph, n[0], n[1]))
		}
		return theme.Dim.Render(glyph+" ") + counts(n)
	}
	if d := m.wholeOf(r); d != nil && !d.at.IsZero() && d.Left == 0 && (len(d.Files) > 0 || !pr) {
		view := m.codeView(r)
		noise, spec := view.Noise, noiseMatcher(m.specs) // local work's specs too: apart, though shown as code
		var code, specs, noisy [2]int
		for _, f := range d.Files {
			n := &code
			switch {
			case noise != nil && noise(f.Path):
				n = &noisy
			case spec != nil && spec(f.Path):
				n = &specs
			}
			n[0], n[1] = n[0]+f.Add, n[1]+f.Del
		}
		var out []string
		if code != [2]int{} || specs == [2]int{} && noisy == [2]int{} {
			out = append(out, counts(code))
		}
		inFull := view.Specs == nil || view.Focus
		if specs != [2]int{} {
			out = append(out, cell(gSpecMode, specs, inFull))
		}
		if noisy != [2]int{} {
			out = append(out, cell(gNoiseHidden, noisy, !view.HideNoise))
		}
		return out
	}
	if !pr || !p.Sized {
		return nil
	}
	return []string{counts([2]int{p.Add, p.Del})}
}

// under a minute in steps, not each second
func updatedAgo(d time.Duration) string {
	for _, step := range []struct {
		under time.Duration
		say   string
	}{{5 * time.Second, "<5s"}, {time.Minute, "<1m"}} {
		if d < step.under {
			return step.say
		}
	}
	return board.Span(d, true, false)
}

// detailPane: the details, drawn again when the search unfolds its match, or
// folds what it left.
func (m *model) detailPane(width int) string {
	out := m.viewDetail(width)
	for range 5 { // a file, then a thread or a line in it, then the cursor on it: a few times at most
		if !m.search.again {
			break
		}
		m.search.again = false
		out = m.viewDetail(width)
	}
	m.search.again = false
	return out
}

func (m *model) viewDetail(width int) string {
	m.tabSpots = m.tabSpots[:0]
	m.paneStops, m.paneFoot = nil, nil
	h := m.listHeight()
	inner := width - 1 - detailInset
	r := m.selected()
	box := lipgloss.NewStyle().Padding(0, 1).Width(width).Height(h)
	if r != nil && r.Head != nil {
		return box.Render(m.headPane(r, inner, h))
	}
	if r == nil {
		return box.Render(strings.Join(ui.Empty(gNoRow, "Nothing selected", "", inner, h), "\n"))
	}
	if r.Issue != nil {
		return box.Render(m.issuePane(r, inner, h))
	}
	if r.Ticket != nil {
		return box.Render(m.ticketPane(r, inner, h))
	}
	d := m.details[detailKey(r)]
	fetched := d != nil && (d.has() || d.Checks != nil)

	tab := m.shownTab()
	var names []string
	var ids []int
	for _, i := range m.tabOrder(r) {
		name := pillName(i)
		count := ""
		switch i {
		case tabDiff, tabNew:
			name = m.codeName(r)
		case tabAgent, tabJobs:
			name = m.agentName(r)
		}
		if fetched {
			switch i {
			case tabMain:
				count = ui.PillCount(checksCount(d.Checks))
			case tabActivity, tabNews:
				count = m.talkCount(r)
				if n := drafts(d.Threads); n > 0 {
					name, count = glyphs.DraftComment+" "+name, strings.TrimRight(count, " ")+fmt.Sprintf(" (%d)", n)
				}
			}
		}
		names = append(names, name+count)
		ids = append(ids, i)
	}
	tabs := m.tabBar(func(keys bool) []string {
		var pills []string
		for j, name := range names {
			pills = append(pills, tabPill(ids[j], name, ids[j] == tab, keys))
		}
		return pills
	}, ids, tab, inner)

	var content []string
	switch {
	case tab < 0:
		content = ui.Empty(gNoPR, "No pull request", "", inner, h)
	case tab == tabAgent:
		content = m.agentContent(r, inner)
	case codeTab(tab):
		content = m.diffContent(r, tab, inner)
	case tab == tabJobs:
		content = m.jobsContent(r, inner)
	case !fetched && d != nil && d.err != "":
		content = underCard(ui.Wrap(d.err, inner-4, theme.Red), inner)
	case !fetched:
		content = underCard([]string{m.spin.View() + theme.Blue.Render("fetching it from GitHub")}, inner)
	case tab == tabMain:
		content = m.tabLines(r.Key, tab, inner, func() []string { return overviewTab(d, inner) })
	case tab == tabNews:
		content = m.tabStops(r.Key, tab, inner, func() ([]string, []stop) { return m.newsStops(r, inner) })
	case tab == tabActivity:
		content = m.tabStops(r.Key, tab, inner, func() ([]string, []stop) { return activityStops(d, inner, m.now, m.lookSince, m.talkOpen()) })
	}
	join := tab == tabMain
	return box.Render(m.paneBody(tabs, m.rowHead(r, inner), join, content, tab == tabAgent, codeTab(tab), inner, h))
}

// tabKey: what a tab's lines are built from: its row, tab, width, the minute
// (for its "3m ago"s).
type tabKey struct {
	gen, tab, width int
	row             string
	minute          int64
	open            string
	full            bool
	marks           string // the lines boxes are on, open or left
	diff            *rowDiff
	drawn           string // a diff's, with it: all else it's drawn from, gen paints alone
}

// tabLines: a tab's lines, as built last while only the clock or the spinner
// moved on; a minute old at most, for its "ago"s.
func (m *model) tabLines(row string, tab, width int, build func() []string) []string {
	lines, _ := m.tabBuilt(row, tab, width, func() ([]string, []stop) { return build(), nil })
	return lines
}

func (m *model) tabBuilt(row string, tab, width int, build func() ([]string, []stop)) ([]string, []stop) {
	return m.builtOn(tabKey{gen: m.gen, tab: tab, width: width, row: row, minute: m.now.Unix() / 60,
		open: m.talkOpen(), full: m.full(), marks: m.lineMarksKey(row, tab)}, build)
}

// built again once k no longer matches them
func (m *model) builtOn(k tabKey, build func() ([]string, []stop)) ([]string, []stop) {
	if m.tabCache.lines == nil || m.tabCache.key != k {
		m.tabCache.key, m.tabCache.marks = k, diff.Marks{} // a diff's: its marks start over.
		m.tabCache.lines, m.tabCache.stops = build()
	}
	return m.tabCache.lines, m.tabCache.stops
}

// the tabs whose latest is last: scroll counts up from their end, the
// Activity tab's oldest first
func (m *model) fromEnd() bool {
	switch m.shownTab() {
	case tabAgent:
		return true
	case tabActivity:
		r := m.selected()
		return r != nil && r.Issue == nil
	}
	return false
}

func (m *model) detailDown() {
	if m.fromEnd() { // past its end, as far as the inline prompt hides
		m.scroll = max(m.scroll-1, -m.pastEnd)
	} else {
		m.scroll++
	}
}

func (m *model) detailUp() {
	if m.fromEnd() {
		m.scroll++
	} else {
		m.scroll = max(m.scroll-1, 0)
	}
}

func (m *model) detailScroll(up bool, lines int) {
	for range lines {
		if up {
			m.detailUp()
		} else {
			m.detailDown()
		}
	}
}

func (m *model) detailEdge(end bool) {
	m.fileOn = ""
	if end == m.fromEnd() {
		m.scroll = 0
	} else {
		m.scroll = math.MaxInt32
	}
}

func (m *model) full() bool { return m.detailFull }

// detailShown: whether the details show: beside the list from splitMin
// columns (narrower: the list alone), across the window once made full
// (tab). Size not known yet: as shown
func (m *model) detailShown() bool {
	return m.detailFull || m.width == 0 || m.width >= splitMin
}
