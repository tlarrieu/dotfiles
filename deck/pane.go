package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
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
		text := gPrompt + " " + m.spawnPrompt(r)
		if text == gPrompt+" " {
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

// paneBody: joined (join), the head's bottom border is a rule and the card's
// top border goes; else the content sits straight under it.
func (m *model) paneBody(tabs, head []string, join bool, content []string, agent, sticky bool, width, height int) string {
	var follow *stop
	var border string
	lineAt := -1
	boxFrom, boxTo := -1, -1
	if !agent {
		content, boxFrom, boxTo = m.talkBoxes(content)
		content, follow = m.talkFrame(content)
		content, lineAt = m.lineFrame(content)
	}
	m.paneDrop = 0
	var top []string
	if len(tabs) > 0 {
		top = []string{m.keysHint(strings.Join(tabs, " "), width), ""}
	}
	card := len(content) > 0 && strings.HasPrefix(ansi.Strip(content[0]), "╭")
	switch {
	case len(head) > 0 && join && card && !agent:
		border, content = content[0], content[1:]
		up := diffMarks{hunks: m.paneHunks, files: m.paneFiles}.shifted(-1)
		m.paneHunks, m.paneFiles = up.hunks, up.files
		m.paneDrop = 1
		if lineAt > 0 {
			lineAt--
		}
		if boxFrom > 0 {
			boxFrom, boxTo = boxFrom-1, boxTo-1
		}
	case len(head) == 0 && card && len(top) > 0:
		// No head: a card's border gap enough, its own. Told by the
		// content unscrolled: scrolled, all of it a line up (the border
		// going first), the room the same
		top = top[:1]
	}
	if len(head) > 0 {
		top = append(append(top[:min(len(top), 1)], head...), "")
	}
	// pinned, foot, pop: the Agent tab's foot, pinned under the transcript,
	// its input box always; else a tab's own foot, pinned at the pane's
	// bottom.
	var pinned, foot, pop []string
	reserve := 0
	if !agent {
		pinned = m.paneFoot
	}
	if agent {
		r := m.selected()
		pinned = m.agentFoot(r, width)
		if a := m.inlineOn(r); a != nil {
			foot, pop = m.promptCard(a, width), m.promptPop(a, width)
			reserve = len(foot)
			if a.reserved >= 0 {
				reserve = min(a.reserved, len(foot))
			}
		} else if m.peekOn == nil {
			foot = m.agentBox(r, width)
			reserve, m.boxRows = len(foot), len(foot)
			if r != nil {
				m.boxRow = r.Key
			}
		}
		if over := len(top) + len(pinned) + reserve - height; over > 0 {
			pinned = pinned[min(over, len(pinned)):]
		}
	}
	if a := m.newBoxOn(); a != nil && !agent {
		foot = m.newBoxFoot(a, width)
		reserve = len(foot)
	} else if d, ok := m.newDraftOn(); ok && !agent {
		foot = newDraftFoot(d, width)
		reserve = len(foot)
	}
	avail := max(height-len(top), 0)
	room := max(avail-len(pinned)-reserve, 0)
	// What the prompt hides, its own rows aside; scrolled past the end at
	// most. None open: none.
	hides := max(min(len(content), room)+len(pinned)-max(avail-len(foot), 0), 0)
	m.pastEnd = 0
	if len(foot) > 0 && m.fromEnd() {
		m.pastEnd = hides
	}
	if follow != nil { // under what's above told; a file's head pinned.
		m.scroll = talkScroll(*follow, len(content), room, 1+2*b2i(sticky), m.fromEnd())
	}
	if lineAt >= 0 && follow == nil {
		m.scroll = lineScroll(m.scroll, lineAt, room, hunkTop*b2i(sticky))
	}
	if boxFrom >= 0 { // all of it, its top first: taller than the window, its input's last lines kept in sight
		flip := func(s int) int { return len(content) - room - s }
		top := m.scroll
		if m.fromEnd() {
			top = flip(top)
		}
		top = lineScroll(top, boxTo, room, 0)
		top = lineScroll(top, boxFrom, room, 0)
		top = max(top, boxTo-room+1)
		if m.scroll = top; m.fromEnd() {
			m.scroll = flip(top)
		}
	}
	jumped := sticky && m.hunkJump != 0 && m.landHunk(len(content), room)
	jumped = sticky && m.fileJump != "" && m.landFile(len(content), room) || jumped
	if a := m.newBoxOn(); a != nil && !agent && !m.fromEnd() { // at its end as it opened, kept there as the box grows; from its end, there as is
		end := max(len(content)-room, 0)
		if a.talk.end < 0 || m.scroll >= a.talk.end {
			m.scroll = end
		}
		a.talk.end = end
	}
	if agent && m.selected() != nil {
		m.holdScroll(m.selected().Session, width, len(content)-room)
		m.landPrompt(content, room)
	}
	jumped = m.landSearch(content, width, room, len(top), searchLead(agent, sticky)) || jumped
	if r := m.selected(); agent && r != nil && m.scroll > 0 && m.scroll >= len(content)-room && m.cutShort(r.Session) {
		m.older = r.Session
	}
	m.scroll = max(min(m.scroll, max(len(content)-room, 0)), -m.pastEnd)
	if sticky { // past what's left of a file under its pinned head; not off the cursor.
		if follow == nil && !jumped && lineAt < 0 && !m.lineOn() {
			m.scroll = max(min(ui.SnapSticky(content, m.scroll, room, m.scroll >= m.drawnScroll), max(len(content)-room, 0)), 0)
		}
		m.drawnScroll = m.scroll
	}
	past := max(-m.scroll, 0) // blank under it, all shown above it once
	start, end := m.scroll, min(m.scroll+room, len(content))
	if m.fromEnd() {
		end = len(content) - max(m.scroll, 0)
		start = max(end-(room-past), 0)
	}
	all, full := len(content), content
	m.paneFrom, m.paneTo = start, end
	if r := m.selected(); agent && r != nil {
		seen := min(end-start, max(avail-len(foot), 0)) // (over the prompt)
		full = m.litPicking(r.Session, full, len(top), start, seen, all-start-seen)
		content = full
	}
	content = ui.Unmarked(m.search.LightHits(content[start:end:end], start)) // the tab's as built, kept: never appended over
	// What's hidden above, below, told on the window's edges; joined, above
	// on the head's bottom rule, no line of the card's taken for it
	joined := len(head) > 0 && join && !agent && len(content) > 0 && ui.InCard(content[0])
	if len(head) > 0 {
		top[len(top)-1] = ui.HeadBottom(joined, width)
	}
	if joined && start > 0 {
		top[len(top)-1] = ui.Dashed("├", "┤", ui.Hidden("↑", start), width)
		content = ui.Torn(content, 0, all-end, width)
	} else {
		content = ui.Torn(content, start, all-end, width)
	}
	if sticky {
		content = ui.Unmarked(stickyHead(full, start, content, width))
		content = hunkArrow(content, start, m.hunkShown(start, start+len(content)))
	}
	if agent {
		content, m.agentPane.Pinned = stickyPrompt(full, start, content, width)
		content = ui.Uncopied(content)
	}
	if len(head) > 0 {
		top[len(top)-1] = edgesJoined(top[len(top)-1], head)
	}
	if joined && border != "" {
		edges, first := []rune(ansi.Strip(border)), []rune(ansi.Strip(content[0]))
		for col := 1; col < min(len(edges), len(first))-1; col++ {
			if edges[col] != '┬' || first[col] != '│' {
				continue
			}
			if on := []rune(ansi.Strip(top[len(top)-1])); col < len(on) && on[col] == '┴' {
				top[len(top)-1] = ansi.Cut(top[len(top)-1], 0, col) + theme.CardLine.Render("┼") + ansi.Cut(top[len(top)-1], col+1, ui.Width(top[len(top)-1]))
			} else {
				top[len(top)-1] = ui.Joint(top[len(top)-1], col, "┬")
			}
		}
	}
	// The room left blank over what's pinned, right over the box, however
	// short the tab.
	gap := 0
	if len(foot) > 0 || !agent && len(pinned) > 0 {
		gap = max(avail-reserve-len(content)-len(pinned)-past, 0)
	}
	body := append(append(append(content, make([]string, gap)...), pinned...), make([]string, past)...)
	under := max(min(len(body), avail-len(foot)), 0)
	content = append(ui.OverPop(body[:under], pop, under), foot...)
	clip := lipgloss.NewStyle().MaxWidth(width)
	lines := append([]string{}, top...)
	for _, l := range content {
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
	if d := m.wholeOf(r); d != nil && !d.at.IsZero() && d.left == 0 && (len(d.files) > 0 || !pr) {
		view := m.codeView(r)
		noise, spec := view.noise, noiseMatcher(m.specs) // local work's specs too: apart, though shown as code
		var code, specs, noisy [2]int
		for _, f := range d.files {
			n := &code
			switch {
			case noise != nil && noise(f.path):
				n = &noisy
			case spec != nil && spec(f.path):
				n = &specs
			}
			n[0], n[1] = n[0]+f.add, n[1]+f.del
		}
		var out []string
		if code != [2]int{} || specs == [2]int{} && noisy == [2]int{} {
			out = append(out, counts(code))
		}
		inFull := view.specs == nil || view.focus
		if specs != [2]int{} {
			out = append(out, cell(gSpecMode, specs, inFull))
		}
		if noisy != [2]int{} {
			out = append(out, cell(gNoiseHidden, noisy, !view.hideNoise))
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
		m.tabCache.key, m.tabCache.marks = k, diffMarks{} // a diff's: its marks start over.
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
