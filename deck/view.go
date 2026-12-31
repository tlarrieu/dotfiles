package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

var sizeStyles = map[string]lipgloss.Style{"XS": green.Faint(true), "S": green, "M": yellow, "L": red, "XL": red.Bold(true)}

var tints = map[string]lipgloss.Style{"yellow": yellow, "red": red}

func w(s string) int { return lipgloss.Width(s) }

func pad(s string, width int) string {
	if n := width - w(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func padLeft(s string, width int) string {
	if n := width - w(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

// cut: in time linear in s (a minified file's line, say).
func cut(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if strings.Contains(s, "\n") { // a skill's description: a line all the same
		s = lineBreaks.ReplaceAllString(s, " ")
	}
	return ansi.Truncate(s, width, "…")
}

var lineBreaks = regexp.MustCompile(`\s*\n\s*`)

// cutLeft: as cut, from the left (a path keeps its file name)
func cutLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if n := w(s); n > width {
		return ansi.TruncateLeft(s, n-width+1, "…")
	}
	return s
}

func plain() lipgloss.Style { return lipgloss.NewStyle() }

// when: a ticket's row has no time, but in the projects' view.
func when(r *board.Row, now time.Time) string {
	switch {
	case r.Leaving > 0:
		return gLeaving + " " + timeLeft(r.Leaving)
	case r.Ticket != nil && r.Group != board.Projects:
		return ""
	case r.ETA > 0:
		return board.Span(r.ETA, false, true)
	case !r.Since.IsZero():
		return board.Span(now.Sub(r.Since), r.Seconds, false)
	}
	return ""
}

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

// No rule parts the details from the list: their cards do.
const detailInset = 1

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
	useMode(m.barModeOf())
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
	if m.picker != nil {
		frame = m.overPicker(frame)
	}
	frame, spots := notePics(narrowed(frame))
	m.picSpots = append(spots, noteLinks(frame)...)
	return placeCursor(frame)
}

// overPicker: the picker over frame, as high as it opened (it stays put as
// it filters); its place kept for the mouse.
func (m *model) overPicker(frame string) string {
	box := strings.Split(m.viewPicker(m.width), "\n")
	p := m.picker
	p.wide = lipgloss.Width(box[0])
	p.left = max((m.width-p.wide)/2, 0)
	p.top = max(strings.Count(frame, "\n")-len(box), 1)
	return overlay(frame, box, p.left, p.top)
}

func overlay(frame string, box []string, left, top int) string {
	lines := strings.Split(frame, "\n")
	wide := 0
	for _, b := range box {
		wide = max(wide, ansi.StringWidth(b))
	}
	for i := range box {
		at := top + i
		if at >= len(lines)-1 {
			break
		}
		l := unlinked(lines[at])
		before := ansi.Truncate(l, left, "")
		before += strings.Repeat(" ", max(left-ansi.StringWidth(before), 0))
		lines[at] = before + "\x1b[0m" + box[i] + "\x1b[0m" + ansi.TruncateLeft(l, left+wide, "")
	}
	return strings.Join(lines, "\n")
}

// keptPill: what an input on the bottom line holds, kept by enter, its glyph
// first.
func keptPill(glyph, what string) string {
	return " " + accent.Render(glyph+" "+what)
}

// pillInk: the color of the active pill's text, the mode's as it is
func pillInk() lipgloss.Style {
	if c := band.GetForeground(); c != (lipgloss.NoColor{}) {
		return lipgloss.NewStyle().Foreground(c)
	}
	return accent
}

func banded(s string) string { return bandCap.Render(gCapLeft) + s + bandCap.Render(gCapRight) }

type tabSpot struct{ x, end, tab int }

// tabBar: pills two cells apart, their spots noted, to be joined by a cell: the
// other is each one's, its other side's edge there when something's in it, wider
// by that side's count. Too wide: those counts go first, the edges kept, then
// keys, then the last tabs; the active one kept.
func (m *model) tabBar(build func(keys bool) []string, tabs []int, on, width int) []string {
	pills, sides := build(true), map[int]string{} // by tab: those with an edge
	for _, t := range tabs {
		if count, ok := m.sideCount(m.selected(), t); ok {
			sides[t] = count
		}
	}
	total := func() int {
		n := 0
		for _, t := range tabs {
			n += w(sides[t])
		}
		for _, p := range pills {
			n += w(p) + 2
		}
		if len(tabs) > 0 {
			if _, ok := sides[tabs[len(tabs)-1]]; ok {
				n++
			}
		}
		return n - 2
	}
	if total() > width {
		for t := range sides {
			sides[t] = ""
		}
	}
	if total() > width {
		pills = build(false)
	}
	for i := len(pills) - 1; i >= 0 && len(pills) > 1 && total() > width; i-- {
		if tabs[i] != on {
			pills, tabs = slices.Delete(pills, i, i+1), slices.Delete(tabs, i, i+1)
		}
	}
	m.tabSpots = m.tabSpots[:0]
	x := 0
	for i, p := range pills {
		spot := tabSpot{x, x + w(p), tabs[i]}
		if count, ok := sides[tabs[i]]; ok {
			_, lit, _ := m.otherSide(m.selected(), tabs[i])
			pills[i] = edged(p, count, tabs[i] == on, lit)
			spot.end += w(count) + 1
		} else if i < len(pills)-1 {
			pills[i] += " "
		}
		m.tabSpots = append(m.tabSpots, spot)
		x = max(spot.end+1, x+w(p)+2)
	}
	return pills
}

// edged: a second card behind p, a tab's pill, a cell more than count, told
// on it ("": its edge alone); lit: what's on it waits
func edged(p, count string, on, lit bool) string {
	back, text := behind, plain()
	if lit {
		back, text = accent, bandLit.text
	}
	c, front := back.GetForeground(), pillCap
	if on {
		front = bandCap
	}
	under, ok := strings.CutSuffix(p, front.Render(gCapRight))
	if behind.GetForeground() == (lipgloss.NoColor{}) || !ok { // no theme: no two tones to tell the cards apart by
		if !lit {
			back = dim
		}
		return p + back.Render(count+")")
	}
	if count != "" {
		count = text.Background(c).Render(count)
	}
	return under + front.Background(c).Render(gCapRight) + count + back.Render(gCapRight)
}

// otherSide: the tab t's key goes to from it. lit: something new there, or
// jobs running. ok false: it has no other side
func (m *model) otherSide(r *board.Row, t int) (other int, lit, ok bool) {
	if r == nil {
		return 0, false, false
	}
	switch t {
	case tabActivity:
		return tabNews, true, m.newsOf(r).any()
	case tabNews:
		return tabActivity, false, true
	case tabDiff:
		return tabNew, true, m.newOf(r) != nil
	case tabNew:
		return tabDiff, false, true
	case tabAgent:
		return tabJobs, m.jobsRunning(r) > 0, m.jobsShown(r)
	case tabJobs:
		return tabAgent, false, true
	}
	return 0, false, false
}

// sideCount: the count of the tab t's other side, as on its own pill; ok false:
// none, or nothing in it. "", ok: something no count tells (jobs all over, still
// listed; an Activity of history alone, or threads resolved; news of my drafts
// alone; all of the code, not fetched, or failed to be; an agent's transcript)
func (m *model) sideCount(r *board.Row, t int) (count string, ok bool) {
	other, _, ok := m.otherSide(r, t)
	if !ok {
		return "", false
	}
	switch other {
	case tabActivity:
		count = m.talkCount(r)
	case tabNews:
		count = pillCount(m.newsOf(r).count())
	case tabDiff, tabNew:
		count = m.codeCount(r, other)
	case tabJobs:
		count = m.jobsCount(r)
	}
	ok = count != "" && talkTab(other) || agentSide(other) || other == tabDiff && m.tabBlank(r, tabDiff)
	if count == pillCount(0) {
		count = ""
	}
	return count, ok || count != ""
}

// talkCount: the Activity tab's: a ticket's comments, a pull request's open
// threads
func (m *model) talkCount(r *board.Row) string {
	if r.Ticket != nil {
		if d := m.tickets[r.Ticket.ID]; d != nil && d.has() {
			return pillCount(len(d.Comments))
		}
		return ""
	}
	if d := m.details[detailKey(r)]; d != nil && (d.has() || d.Checks != nil) {
		return pillCount(unresolved(d.Threads))
	}
	return ""
}

// keysHint: how to list the keys, at line's right end when room; none for a peek
// (its keys are on the bottom line).
func (m *model) keysHint(line string, width int) string {
	keys := dim.Render("g? keys")
	if m.peekOn != nil || w(line)+2+w(keys) > width {
		return line
	}
	return pad(line, width-w(keys)) + keys
}

// tabPill: a tab's name, its count after a bar. The active one on a pill,
// the others dim, a cell each side with no theme, so none moves. keys: its
// key's glyph first, dimmed.
func tabPill(tab int, name string, on, keys bool) string {
	style, tinted := pill, pill.GetBackground() != (lipgloss.NoColor{})
	if on {
		style = band.Bold(true)
	}
	mark := ""
	for r, _ := utf8.DecodeRuneInString(name); r >= 0xe000 && r <= 0xf8ff || r >= 0xf0000; r, _ = utf8.DecodeRuneInString(name) {
		glyph, rest, _ := strings.Cut(name, " ")
		mark, name = mark+glyph+" ", rest
	}
	// The count after a bar: a hole through the pill, the bar its full cell
	// height in the background's color.
	text := ""
	if tab, count, ok := strings.Cut(name, " "); ok {
		bar := style.Render("│")
		if fadeBg != "" && (on || tinted) {
			bar = style.Faint(false).Foreground(lipgloss.Color(fadeBg)).Render("│") // not faint: the hole whole
		}
		text = style.Render(mark+tab+" ") + bar + style.Render(" "+count)
	} else {
		text = style.Render(mark + name)
	}
	if key, ok := tabKeys[tab]; ok && keys {
		text = style.Bold(false).Faint(true).Render(key.glyph+" ") + text // two cells wide: its space styled with it
	}
	switch {
	case on:
		return banded(text)
	case !tinted:
		return " " + dim.Render(ansi.Strip(text)) + " "
	}
	return pillCap.Render(gCapLeft) + text + pillCap.Render(gCapRight)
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
		return m.workingCard(wrap(text, max(width-4, 1), dim.Faint(true)), starting, width)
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
			m.scroll = max(min(snapSticky(content, m.scroll, room, m.scroll >= m.drawnScroll), max(len(content)-room, 0)), 0)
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
	content = unmarked(m.litHits(content[start:end:end], start)) // the tab's as built, kept: never appended over
	// What's hidden above, below, told on the window's edges; joined, above
	// on the head's bottom rule, no line of the card's taken for it
	joined := len(head) > 0 && join && !agent && len(content) > 0 && inCard(content[0])
	if len(head) > 0 {
		top[len(top)-1] = headBottom(joined, width)
	}
	if joined && start > 0 {
		top[len(top)-1] = dashed("├", "┤", hidden("↑", start), width)
		content = torn(content, 0, all-end, width)
	} else {
		content = torn(content, start, all-end, width)
	}
	if sticky {
		content = unmarked(stickyHead(full, start, content, width))
		content = hunkArrow(content, start, m.hunkShown(start, start+len(content)))
	}
	if agent {
		content, m.agentPane.pinned = stickyPrompt(full, start, content, width)
		content = uncopied(content)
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
				top[len(top)-1] = ansi.Cut(top[len(top)-1], 0, col) + cardLine.Render("┼") + ansi.Cut(top[len(top)-1], col+1, w(top[len(top)-1]))
			} else {
				top[len(top)-1] = joint(top[len(top)-1], col, "┬")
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
	content = append(overPop(body[:under], pop, under), foot...)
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

// stickyCard: the card full[start] is in, scrolled past its top: its top and
// bottom border lines; ok false: none, between cards.
func stickyCard(full []string, start int) (top, bottom int, ok bool) {
	if start <= 0 || start >= len(full) {
		return 0, 0, false
	}
	top = -1
	for i := start; i >= 0; i-- {
		if strings.HasPrefix(unstyled(full[i]), "╭") {
			top = i
			break
		}
		if !inCard(full[i]) {
			return 0, 0, false
		}
	}
	if top < 0 || top >= start || top+1 >= len(full) {
		return 0, 0, false
	}
	bottom = top + 1
	for bottom < len(full)-1 && !strings.HasPrefix(unstyled(full[bottom]), "╰") {
		bottom++
	}
	return top, bottom, true
}

// stickyContent: the last content row of a card in a window room tall,
// before its bottom border and the window's last line; its pinned head takes
// the 3 rows above it.
func stickyContent(full []string, start, bottom, room int) int {
	return min(bottom-1-start, room-1-b2i(start+room < len(full)))
}

// snapSticky: the scroll where a pinned head has no content left under it:
// on to the next card's top (down), else back to where its content showed
// (its own top, for a card too short).
func snapSticky(full []string, start, room int, down bool) int {
	top, bottom, ok := stickyCard(full, start)
	if !ok || room-1-b2i(start+room < len(full)) < 4 || stickyContent(full, start, bottom, room) >= 3 {
		return start
	}
	if down {
		return bottom + 1
	}
	if up := bottom - 4; up > top && stickyContent(full, up, bottom, room) >= 3 {
		return up
	}
	return top
}

// stickyHead: the topmost card's border and head pinned over the window's
// first three lines, while its own top is scrolled past; else snapped past.
func stickyHead(full []string, start int, lines []string, width int) []string {
	top, bottom, ok := stickyCard(full, start)
	if !ok || len(lines) < 4 || stickyContent(full, start, bottom, len(lines)) < 3 {
		return lines
	}
	lines = append([]string{}, lines...)
	line := edgeLine(full[top])
	lines[0] = cellJoined(dashedIn("╭", "╮", hidden("↑", start), width, line), full[top], '┬')
	lines[1] = full[top+1]
	lines[2] = line.Render("├" + strings.Repeat("─", max(width-2, 0)) + "┤")
	if rule := full[top+2]; strings.HasPrefix(ansi.Strip(rule), "├") {
		lines[2] = rule
	}
	return lines
}

// cellJoined: border drawn over was, its joins kept where it has a dash, not
// its label. join: ┬ for a cell's edge under it, ┴ over it.
func cellJoined(border, was string, join rune) string {
	line := edgeLine(was)
	plain, old := []rune(ansi.Strip(border)), []rune(ansi.Strip(was))
	for at := 1; at < min(len(plain), len(old))-1; at++ {
		if old[at] == join && (plain[at] == '┄' || plain[at] == '─') {
			border = ansi.Cut(border, 0, at) + line.Render(string(join)) + ansi.Cut(border, at+1, len(plain))
		}
	}
	return border
}

func inCard(line string) bool {
	l := unstyled(line)
	return strings.HasPrefix(l, "│") || strings.HasPrefix(l, "├") || strings.HasPrefix(l, "╰")
}

// unstyled: line from its first character on, for what it starts with: a long
// turn's lines are asked by the thousand
func unstyled(line string) string {
	for n := escapeLen(line); n > 0; n = escapeLen(line) {
		line = line[n:]
	}
	return line
}

// torn: a window of a longer whole, its edges telling how many lines are
// hidden: a dashed card border, or out of a card a centered line. Under 3
// lines: as is.
func torn(lines []string, above, below, width int) []string {
	if above == 0 && below == 0 || len(lines) < 3 {
		return lines
	}
	lines = append([]string{}, lines...)
	edge := func(l string, n int, up bool) string {
		arrow := map[bool]string{true: "↑", false: "↓"}[up]
		s := ansi.Strip(l)
		switch {
		case strings.HasPrefix(s, "╭") || up && !strings.HasPrefix(s, "╰") && inCard(l):
			return dashedIn("╭", "╮", hidden(arrow, n), width, edgeLine(l))
		case strings.HasPrefix(s, "╰") || !up && inCard(l):
			return dashedIn("╰", "╯", hidden(arrow, n), width, edgeLine(l))
		}
		label := hidden(arrow, n)
		return strings.Repeat(" ", max((width-w(label))/2, 0)) + label
	}
	if above > 0 {
		lines[0] = cellJoined(edge(lines[0], above+1, true), lines[0], '┬')
	}
	if below > 0 {
		lines[len(lines)-1] = cellJoined(edge(lines[len(lines)-1], below+1, false), lines[len(lines)-1], '┴')
	}
	return lines
}

func hidden(arrow string, n int) string {
	return dim.Render(arrow + " " + plural(n, "line"))
}

func dashed(left, right, label string, width int) string {
	return dashedIn(left, right, label, width, cardLine)
}

// edgeLine: the style of the border a card's drawn line starts with
func edgeLine(l string) lipgloss.Style {
	for _, line := range []lipgloss.Style{green.Faint(true), accent.Faint(true)} {
		if set := sgrOf(line); set != "" && strings.HasPrefix(l, set) {
			return line
		}
	}
	return cardLine
}

func dashedIn(left, right, label string, width int, line lipgloss.Style) string {
	n := max(width-2, 0)
	if w(label)+4 > n {
		return line.Render(left + strings.Repeat("┄", n) + right)
	}
	side := (n - w(label) - 2) / 2
	return line.Render(left+strings.Repeat("┄", side)+" ") + label + line.Render(" "+strings.Repeat("┄", n-side-w(label)-2)+right)
}

func headBottom(joined bool, width int) string {
	inner := strings.Repeat("─", max(width-2, 0))
	if joined {
		return cardLine.Render("├" + inner + "┤")
	}
	return cardLine.Render("╰" + inner + "╯")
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
		cell = "  " + cardLine.Render("│") + " "
	}
	full := width - 4 - w(cell)
	room := full
	var badge, blank string // on its first line; on the others, blank, their edges kept.
	for _, b := range badges {
		badge, blank = badge+cardCell+b, blank+cardCell+strings.Repeat(" ", w(b))
		room -= w(b) + 3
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
			lines[i] = bold.Render(body)
		}
		if head != "" {
			lines[i] = dim.Render(head) + lines[i]
		}
		if end != "" {
			lines[i] += dim.Render(end)
		}
		if i == 0 && glyph != "" {
			lines[i] = plain().Render(glyph) + cell[1:] + lines[i]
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
		lines = append(lines, cardRule, cell+below)
	}
	// My note: under the head, a rule between, as markdown; its glyph dimmed
	// in the glyph's cell.
	rule := -1
	noteW := width - 4 - w(cell)
	if glyph == "" { // no glyph: the note's own glyph leads each line, two cells less wide.
		noteW -= 2
	}
	if body := noteLines(note, max(noteW, 1)); len(body) > 0 {
		rule = len(lines) + 1
		lines = append(lines, cardRule)
		for i, l := range body {
			switch {
			case i == 0 && glyph != "":
				l = dim.Render(gAnnotation+" ") + cell[2:] + l // its second cell dimmed too: kitty draws it over both.
			case i == 0:
				l = dim.Render(gAnnotation+" ") + l
			case glyph != "":
				l = cell + l
			default:
				l = "  " + l
			}
			lines = append(lines, l)
		}
	}
	box := cardBox(lines, width)
	if glyph != "" {
		box[0] = joint(box[0], headSplit, "┬")
		for _, r := range []int{sizes, rule} {
			if r >= 0 {
				box[r] = joint(box[r], headSplit, "┼")
			}
		}
	}
	return box[:len(box)-1]
}

func noteLines(note string, width int) []string {
	if strings.TrimSpace(note) == "" {
		return nil
	}
	return trimBlank(markdown(note, width, plain()))
}

const headSplit = 4

// joint: the line's cell at col becomes r, where a rule across meets one
// down; as is where there's no border (cut, or a label over it).
func joint(line string, col int, r string) string {
	if cells := []rune(ansi.Strip(line)); col >= len(cells) || !strings.ContainsRune("─┄", cells[col]) {
		return line
	}
	return ansi.Cut(line, 0, col) + cardLine.Render(r) + ansi.Cut(line, col+1, w(line))
}

func edgesJoined(rule string, head []string) string {
	last := []rune(ansi.Strip(head[len(head)-1]))
	for col := headSplit; col < len(last)-1; col++ {
		if last[col] == '│' {
			rule = joint(rule, col, "┴")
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
	box := cardBox(append([]string{cardRule}, clipped(wrap(said, max(width-4, 1), red), 2)...), width)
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
		return []string{dim.Render(gStack + " on " + r.On.Label())}
	case r.Base != "":
		return []string{dim.Render(gStack + " on " + cut(r.Base, baseW))}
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
		return green.Render(fmt.Sprintf("+%d", n[0])) + " " + red.Render(fmt.Sprintf("−%d", n[1]))
	}
	cell := func(glyph string, n [2]int, shown bool) string {
		if !shown {
			return dim.Render(fmt.Sprintf("%s +%d −%d", glyph, n[0], n[1]))
		}
		return dim.Render(glyph+" ") + counts(n)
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

func keyHints(keys [][2]string, room int) string {
	var out string
	for _, k := range keys {
		hint := k[0] + " " + dim.Render(k[1])
		if out != "" {
			hint = dim.Render(" · ") + hint
		}
		if w(out)+w(hint) > room {
			break
		}
		out += hint
	}
	return out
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

// keyRows: the help page's keys, a row each, broad to specific. A group key
// opens a mode where pressed; the mode's keys are only those within it.
var keyRows = []struct {
	name   string
	groups []keyGroup
}{
	{"Anywhere", []keyGroup{
		{"Move", [][2]string{{"j/k", "next / prev row"}, {"ctrl+d/u", "half page down / up"}, {"gg/G", "top / bottom"},
			{"zz", "center"}, {"þ/ß", "next / prev needing you"}, {"Þ/ẞ", "next / prev section"}}, nil},
		{"Search", [][2]string{{"é/?", "search pane down / up"}, {"n/N", "next / prev match"}, {"ctrl+f", "filter"},
			{"esc", "clear search, filter"}}, nil},
		{"Views", [][2]string{{"gb", "projects"}, {"gu", "focus"}, {"ç", "worktrees"},
			{"ge", "archived, snoozed"}, {"za", "show / hide done"}}, nil},
		{"Duty", [][2]string{{"gd", "on / off duty"}, {"gD", "duty projects"}}, nil},
		{"General", [][2]string{{"r", "refresh"}, {"L", "MCP login"}, {"gs", "service incident page"},
			{"ctrl+b", "agent in a project"}, {"ctrl+,", "settings"}, {"ctrl+c/z", "discard / restore box"}, {"g?", "help"}, {"q/à", "quit"}}, nil},
	}},
	{"On a row", []keyGroup{
		{"Actions", [][2]string{{"t", "nvim (ctrl+z: suspend)"}, {"ctrl+s", "git status"}, {"o", "open in browser"}, {"yy", "copy link"},
			{"A", "my note"}, {"e", "archive / back"}, {"b", "snooze"}, {"space", "mark handled, code seen"},
			{"p", "push (no PR)"}, {"x", "delete backup branch"}}, nil},
		{agentGroup, [][2]string{{"I", "new (anywhere)"}, {"f", "start"}, {"i", "prompt"}, {"x", "close"}, {"T", "take over"},
			{"x", "Jobs: stop, then clear"}, {"m/M/E", "model / mode / effort"}, {"R", "restart"}}, nil},
		{"GitHub", [][2]string{{"v", "verdict"}, {"a", "reviewers"}, {"s", "status"},
			{"p", "agent: push, resolve"}, {"O", "open merge queue"}}, nil},
		{"Linear", [][2]string{{"s", "status"}, {"p", "priority"},
			{"a", "assignee, project's lead"}, {"l", "labels"}, {"P", "move to a project"}, {"v", "project's status update"},
			{"gp", "pin projects (anywhere)"}}, nil},
		{"Sentry", [][2]string{{"s", "resolve / archive"}, {"a", "assignee"}}, nil},
	}},
	{"Side pane", []keyGroup{
		{"Pane", [][2]string{{"tab", "full screen / back"}, {"ctrl+(shift+)tab", "next / prev tab"}, {"1-3/$", "tab by number"}, {"2/3 again", "news, new code / all"}, {"$ again", "jobs / agent"},
			{"ctrl+n/p", "next / prev row"}, {"pgdn/pgup", "scroll down / up"}, {"home/end", "top / end"},
			{"ctrl+t", "pick a diff file"}}, nil},
		{"Full screen", [][2]string{{"j/k gg/G", "scroll"}, {"þ/ß", "next / prev hunk, prompt"}, {"ctrl+n/p", "next / prev file"},
			{"c/C", "Code: lines, agent / GitHub"}, {"ctrl+k", "Code: spec / code"}}, nil},
		{"Tabs", [][2]string{{"c", "edit description"}, {"c", "comment mode"}, {"cc", "edit my latest"}, {"C", "new comment"},
			{"h", "toggle noise, tools"}, {"w", "mark viewed"}, {"ctrl+c", "interrupt"}},
			[]string{"Overview", "Activity", "", "", "Code", "", "Agent"}},
	}},
	{"Modes", []keyGroup{
		{"Line mode", [][2]string{{"j/k", "next / prev line"}, {"h/l", "old / new side"}, {"þ/ß", "next / prev hunk"},
			{"v", "range (é: to a match)"}, {"c", "note / comment, reply"}, {"x", "resolve comment / drop note"},
			{"i", "agent: send notes"}, {"t", "nvim on this line"}, {"esc", "leave"}}, nil},
		{"Comment mode", [][2]string{{"j/k", "next / prev comment"}, {"J/K", "next / prev thread"},
			{"c", "reply / edit mine"}, {"C", "new comment"}, {"x", "resolve / delete mine"},
			{"+", "react"}, {"é", "search, to a comment"}, {"y/o", "copy / open link"}, {"esc", "leave"}}, nil},
	}},
}

// keyGroup: tabs, when set, beside each key: the tab it works in (blank: the
// one above's).
type keyGroup struct {
	name string
	keys [][2]string
	tabs []string
}

const agentGroup = "Agent"

var agentWord = regexp.MustCompile(`\bagents?\b`)

// "agent" magenta, to stand the agents' keys out
func helpDesc(s string) string {
	out, at := "", 0
	for _, m := range agentWord.FindAllStringIndex(s, -1) {
		out += dim.Render(s[at:m[0]]) + magenta.Render(s[m[0]:m[1]])
		at = m[1]
	}
	return out + dim.Render(s[at:])
}

func (m *model) viewHelp(h int) string {
	block := func(g keyGroup, airy bool) string {
		keyW, tabW := 0, 0
		for i, k := range g.keys {
			keyW = max(keyW, w(k[0]))
			if g.tabs != nil {
				tabW = max(tabW, w(g.tabs[i])+2)
			}
		}
		name := accent
		if g.name == agentGroup {
			name = magenta
		}
		lines := []string{name.Bold(true).Render(g.name)}
		if airy {
			lines = append(lines, "")
		}
		for i, k := range g.keys {
			tab := ""
			if g.tabs != nil {
				tab = pad(bold.Render(g.tabs[i]), tabW)
			}
			lines = append(lines, tab+pad(k[0], keyW)+"  "+helpDesc(k[1]))
		}
		return strings.Join(lines, "\n")
	}
	gutter := 0
	for _, r := range keyRows {
		gutter = max(gutter, w(r.name))
	}
	gutter += 4
	// the margins drop when too tall for h; still too tall: no line under
	// the group names
	page := func(room int, airy bool) string {
		room = max(room-gutter, 1)
		var rows []string
		for _, r := range keyRows {
			var blocks, lines []string
			for _, g := range r.groups {
				blocks = append(blocks, block(g, airy))
			}
			for at := 0; at < len(blocks); {
				rest := blocks[at:]
				n := len(rest)
				for n > 1 && w(lipgloss.JoinHorizontal(lipgloss.Top, gapped(rest[:n])...)) > room {
					n--
				}
				at += n
				lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Top, gapped(rest[:n])...))
			}
			name := lipgloss.NewStyle().Width(gutter).Render(dim.Bold(true).Render(r.name))
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, name, lipgloss.JoinVertical(lipgloss.Left, gappedRows(lines)...)))
		}
		return lipgloss.JoinVertical(lipgloss.Left, gappedRows(rows)...)
	}
	out := page(max(m.width-2*max(m.width/8, 2), 1), true)
	for _, airy := range []bool{true, false} {
		if lipgloss.Height(out) <= h {
			break
		}
		out = page(max(m.width-2, 1), airy)
	}
	return out
}

func (m *model) helpWindow(h int) string {
	lines := strings.Split(m.viewHelp(h), "\n")
	m.helpTop = min(m.helpTop, max(len(lines)-h, 0))
	if len(lines) <= h {
		return strings.Join(lines, "\n")
	}
	end := m.helpTop + h
	return strings.Join(torn(lines[m.helpTop:end], m.helpTop, len(lines)-end, min(lipgloss.Width(strings.Join(lines, "\n")), m.width)), "\n")
}

func (m *model) scrollHelp(n int) {
	h := m.listHeight()
	m.helpTop = max(min(m.helpTop+n, lipgloss.Height(m.viewHelp(h))-h), 0)
}

func (m *model) helpKey(k string) tea.Cmd {
	half := max(m.listHeight()/2, 1)
	switch k {
	case "q":
		return m.quit()
	case "?", "esc":
		m.help = false
	case "j", "down":
		m.scrollHelp(1)
	case "k", "up":
		m.scrollHelp(-1)
	case "ctrl+d", "pgdown":
		m.scrollHelp(half)
	case "ctrl+u", "pgup":
		m.scrollHelp(-half)
	case "g", "home": // gg: there at its first
		m.helpTop = 0
	case "G", "end":
		m.scrollHelp(lipgloss.Height(m.viewHelp(m.listHeight())))
	}
	return nil
}

func gapped(blocks []string) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		if i > 0 {
			b = lipgloss.NewStyle().PaddingLeft(6).Render(b)
		}
		out[i] = b
	}
	return out
}

func gappedRows(rows []string) []string {
	var out []string
	for i, r := range rows {
		if i > 0 && r != "" && rows[i-1] != "" {
			out = append(out, "")
		}
		out = append(out, r)
	}
	return out
}

type columns struct{ ind, lead, time int }

// colsSettle: how long columns stay as wide as they were.
const colsSettle = 30 * time.Second

// settled: c measured, as wide as before for a while, so a reload or clock
// tick doesn't shift every row back and forth. Wider at once; narrower after
// colsSettle.
func (m *model) settled(c columns, width int) columns {
	k := &m.cols
	if k.mode != m.mode || k.width != width {
		*k = colsKept{c: c, mode: m.mode, width: width}
		return c
	}
	wide := columns{max(c.ind, k.c.ind), max(c.lead, k.c.lead), max(c.time, k.c.time)}
	switch {
	case wide == c:
		k.c, k.narrower = c, time.Time{}
	case k.narrower.IsZero():
		k.c, k.narrower = wide, m.now
	case m.now.Sub(k.narrower) >= colsSettle:
		k.c, k.narrower = c, time.Time{}
	default:
		k.c = wide
	}
	return k.c
}

type colsKept struct {
	c        columns
	mode     mode
	width    int
	narrower time.Time
}

func (m *model) measure() columns {
	c := columns{lead: faceW}
	for _, r := range m.visible {
		if r.Head != nil {
			continue
		}
		c.ind = max(c.ind, w(m.baseMark(r))+w(m.marks(r, false, plainly, 0)))
		if !faced(r) && !r.Child {
			c.lead = max(c.lead, w(m.projectMark(r)))
		}
		c.time = max(c.time, w(m.timeOf(r)))
	}
	return c
}

// faceW: the width of a row's face, or of its project's mark.
const faceW = 2

// faced: a glyph tells its state; else its project's mark stands there.
func faced(r *board.Row) bool { return r.Issue != nil || r.Ticket != nil || r.Number != 0 }

var slotEnd = regexp.MustCompile(`-[0-9]+$`)

var superscripts = strings.NewReplacer("-", "", "0", "⁰", "1", "¹", "2", "²", "3", "³", "4", "⁴",
	"5", "⁵", "6", "⁶", "7", "⁷", "8", "⁸", "9", "⁹")

// projectMark: r's project's short name, as set (however long); none: its
// first letters. Then its worktree's slot, 0 the main one; in none known:
// nothing.
func (m *model) projectMark(r *board.Row) string {
	slot := slotEnd.FindString(r.Project)
	if r.Primary { // a repository's own name may end as a slot does
		slot = ""
	}
	name := strings.TrimSuffix(r.Project, slot)
	if r.Primary {
		slot = "0"
	}
	slot = superscripts.Replace(slot)
	for _, short := range m.shortNames { // r.Project: shortened already
		if name == short {
			return name + slot
		}
	}
	return ansi.Truncate(name, faceW, "") + slot
}

// marks: r's indicators, the same on all of a ticket's rows
func (m *model) marks(r *board.Row, fade bool, pulse func(lipgloss.Style) lipgloss.Style, g glow) string {
	r = ownRow(r)
	loader := ""
	if m.pushing(r) {
		loader = m.spin.View()
	}
	out := indicators(m.withSubagents(m.withNewsCounts(r)), fade, m.eggFor(r), m.newMark(r), m.drafted(r), m.suspendedOn(r) != nil, loader, pulse, g)
	if put := m.putMark(r); put != "" {
		return glowed(dim, g).Render(put+" ") + out
	}
	return out
}

// putMark: on its project's board, that a ticket's archived, or snoozed for how
// long still
func (m *model) putMark(r *board.Row) string {
	e, ok := m.archived[archiveKey(r)]
	switch {
	case !ok || r.Group != board.Projects || m.mode == archiveMode:
		return ""
	case e.Until.IsZero():
		return gArchive
	}
	return gSnooze + " " + board.Span(e.Until.Sub(m.now), false, true)
}

// ownRow: for a ticket's other row (Twin), its own, which alone has its agent
func ownRow(r *board.Row) *board.Row {
	if r.Twin != nil {
		return r.Twin
	}
	return r
}

// Each glyph styled with the cell after it: kitty draws Nerd Font glyphs
// over two cells, each in its own style
func indicators(r *board.Row, fade bool, e egg, unseen string, drafted, nvim bool, pushing string, pulse func(lipgloss.Style) lipgloss.Style, g glow) string {
	paint := func(s lipgloss.Style, t string) string {
		s = glowed(s, g)
		if fade {
			s = s.Faint(true)
		}
		return s.Render(t + " ")
	}
	var out []string
	count := func(s lipgloss.Style, glyph string, n int) {
		if n > 0 {
			out = append(out, paint(s, glyph+" "+itoa(n)))
		}
	}
	if r.Auto {
		out = append(out, paint(dim, gAuto))
	}
	count(dim, gQueuePos, r.QueuePos)
	if r.Mention != "" {
		out = append(out, paint(map[bool]lipgloss.Style{true: accent, false: dim}[r.Asks()], gMention))
	}
	count(accent, gDraftComment, r.Drafts)
	if drafted {
		out = append(out, paint(accent, gPromptUnsent))
	}
	count(dim, gComment, r.Comments)
	count(dim, gThread, r.Threads)
	// A stacked pull request's place in its stack (1: on the base branch)
	if r.Stack != "" {
		out = append(out, paint(dim, gStack+" "+r.Stack))
	}
	if r.Redone { // to delete, not to push
		out = append(out, paint(yellow, gLeftover))
	} else if pushing != "" {
		out = append(out, pushing+paint(blue, itoa(r.Pushing)))
	} else {
		count(yellow, gUnpushed, r.Ahead)
	}
	if r.Changed > 0 {
		for _, c := range changeMarks(shortCount, r.Changed, r.Lines.Added, r.Lines.Changed, r.Lines.Removed) {
			out = append(out, paint(c.style.Faint(r.Tended || r.Session != ""), c.text))
		}
	}
	if nvim {
		out = append(out, paint(green, gNvim))
	}
	// Labels' glyphs, projects' view only. Then its assignee: me in the
	// accent (stages' view: none), someone else by first name.
	if len(r.Glyphs) > 0 && r.Group == board.Projects {
		out = append(out, paint(dim, strings.Join(r.Glyphs, " ")))
	}
	if t := r.Ticket; t != nil && t.Assignee != "" && (t.Assignee != "me" || r.Group == board.Projects) {
		if t.Assignee == "me" {
			out = append(out, paint(accent, gAssignee+" me"))
		} else {
			out = append(out, paint(dim, gAssignee+" "+strings.Fields(t.Assignee)[0]))
		}
	}
	if is := r.Issue; is != nil {
		count(dim, gEvents, is.Day)
		count(dim, gUsers, is.Users)
	}
	// A Linear ticket's due date: red past it, yellow within two days
	if t := r.Ticket; t != nil && !t.Due.IsZero() {
		out = append(out, paint(dueStyle(t.Due, time.Now(), dim), gDue+" "+t.Due.Format("Jan 2")))
	}
	if t := r.Ticket; t != nil && t.Subs > 0 {
		s := dim
		if t.Done == t.Subs {
			s = green
		}
		out = append(out, paint(s, fmt.Sprintf("%s %d/%d", gProgress, t.Done, t.Subs)))
	}
	// A ticket shipped (its pull requests merged): to mark done, once
	// landed; still deploying: dim. Under a pull request, its row tells.
	if t := r.Ticket; t != nil && t.Shipped() && !(r.Child && r.Parent != nil && r.Parent.Number != 0) {
		out = append(out, paint(map[bool]lipgloss.Style{false: magenta, true: dim}[t.Landing], gMerged))
	}
	count(blue, gSubagents, r.Subagents)
	// The agent's face, by its state, last: an egg on its way; a red one not
	// started.
	switch f, ok := agentFace(r); {
	case ok && agentWorks(r): // lit on a faded row too
		out = append(out, pulse(f.style).Render(f.glyph+" "))
	case ok:
		out = append(out, paint(f.style, f.glyph))
	case r.Agent != "":
		out = append(out, paint(dim, gAgentDone))
	case e == eggSpawning:
		out = append(out, paint(dim, gAgentSpawning))
	case e == eggFailed:
		out = append(out, paint(red, gAgentSpawning))
	}
	if unseen != "" {
		out = append(out, paint(accent, unseen))
	}
	return strings.Join(out, "")
}

// baseMark: on a pull request based on another's branch, not drawn under it:
// which, when listed. GitHub's own stacks have their mark already
func (m *model) baseMark(r *board.Row) string {
	switch {
	case r.Base == "" || r.Stack != "" || m.nests[r]:
		return ""
	case r.On != nil:
		return gStack + " " + r.On.Label() + " "
	}
	return gStack + " "
}

func (m *model) row(r *board.Row, c columns, width int, selected bool) string {
	// The selection shows by its mark alone. A blinking row glows, all but
	// its mark, with the theme's colors; without them, it fades every other
	// second. In the focus view, others' work to review fades too, mine lit.
	fade := r.Faded || r.Blink && !shippedGlows() && m.now.Unix()%2 == 1 || m.mode == nextMode && r.Group == board.Review ||
		m.mode != archiveMode && m.mode != projectsMode && m.put(r) || // for a row under it
		m.held != nil && m.held.stray && m.underHeld(r) // held where it no longer belongs, the rows under it too.
	g := m.shippedGlow(r)
	paint := func(s lipgloss.Style, t string) string {
		s = glowed(s, g)
		if fade {
			s = s.Faint(true)
		}
		return s.Render(t)
	}
	// A face: its glyph, drawn over two cells
	named := func(name string) string {
		f, ok := faces[name]
		return paintFace(paint, f, ok)
	}

	// Its dot: the active pill's color on the selected row, else lit on rows
	// needing me, as faint as its lines on the others; cyan on rows a reload
	// just changed
	branch, dot := m.treeMark(r)
	switch {
	case selected:
		dot = pillInk().Render(dot)
	case m.now.Before(m.flash[r.Key]):
		dot = cyan.Render(dot)
	case !r.NeedsMe:
		dot = cardLine.Render(dot)
	}
	if branch != "" { // as faint on a faded row: a line runs through several
		branch = cardLine.Render(branch)
	}

	size := ""
	if r.Sized {
		s := board.PrSize(r.Add, r.Del)
		st := sizeStyles[s]
		if r.PlainSize {
			st = plain()
		}
		size = paint(st, sizeGlyphs[s]+" ")
	}

	var num string
	switch {
	case m.syncing[syncKey(r)] > 0 && !m.pushing(r): // refreshed alone
		num = pad(m.spin.View(), c.lead)
	case r.Issue != nil:
		f, ok := issueFace(r)
		num = pad(paintFace(paint, f, ok), c.lead)
	case r.Ticket != nil:
		num = pad(named(r.CI), c.lead)
	case r.Child && !prRow(r):
		num = strings.Repeat(" ", c.lead)
	case r.Number != 0:
		f, ok := prFace(r)
		lit := paint
		if checksRunning(r) { // on a faded row too, where a faint blue reads as grey
			lit = func(s lipgloss.Style, t string) string { return m.pulsing(s).Render(t) }
		}
		num = pad(paintFace(lit, f, ok), c.lead)
	default:
		num = pad(paint(dim, m.projectMark(r)), c.lead)
	}
	title := r.Title
	if r.Child && r.Issue == nil && r.Ticket == nil && !prRow(r) {
		title = r.Project + " — " + title
	}

	pin := size
	if r.Ticket != nil && r.Review != "" && r.Review != "NO_PRIORITY" {
		pin = named(r.Review)
	}
	if m.noteOf(r) != "" {
		pin = paint(dim, gAnnotation+" ") + pin
	}
	if r.Main {
		pin += paint(dim, gMain+" ")
	}
	if r.Bot {
		pin += paint(dim, gAppUser+" ")
	}
	// A ticket's delegate, an agent: its glyph alone (its name in the Ticket
	// tab), in its session's color
	if t := r.Ticket; t != nil && t.Delegate != "" {
		pin += paint(sessionStyle(t.Session), gAppUser+" ")
	}
	// Two glyphs need no space between: each is drawn over two cells
	gap := " "
	if faced(r) && pin != "" {
		gap = ""
	}
	left := " " + branch + dot + " " + num + gap
	since := m.timeOf(r)
	if m.mode == nextMode && r.Leaving == 0 {
		since = board.Span(m.now.Sub(m.levelAt(r)), false, false)
	}
	waited, late := tints[r.Tint] // a review kept waiting
	if !late {
		waited = dim
	}
	since = paint(waited, since)
	if r.Leaving > 0 { // lit on its faded row while it runs
		since = yellow.Render(gLeaving + " " + timeLeft(r.Leaving))
		if m.cursorOn(r) {
			since = dim.Render(gPaused + " " + timeLeft(r.Leaving))
		}
	}
	right := "  " + padLeft(paint(dim, m.baseMark(r))+m.marks(r, fade, m.pulsing, g), c.ind) + " " + padLeft(since, c.time)
	titleW := max(width-w(left)-w(right)-1, 8)
	// In its agent's color, as its face: an idle one's dimmed, one not
	// started red as its egg.
	ts := plain()
	own := ownRow(r)
	if f, ok := agentFace(own); ok && own.Agent != "idle" {
		ts = f.style
	} else if m.eggFor(own) == eggFailed {
		ts = red
	}
	if r.Italic {
		ts = ts.Italic(true)
	}
	by := ""
	if r.Author != "" && titleW-w(pin)-w(r.Author)-3 >= 8 {
		by = " " + paint(dim, "("+r.Author+")")
	}
	room := titleW - w(pin) - w(by)
	title = slide(title, m.filterWords(), room)
	line := left + pad(pin+paint(ts, cut(title, room))+by, titleW) + right
	if selected {
		line = shade(line, width, cursorRow)
	}
	return line
}

func cardBox(lines []string, width int) []string { return cardBoxIn(lines, width, cardLine) }

// cardBoxIn: its border in line's style, faint too if it is (lipgloss's
// borders take a color alone)
func cardBoxIn(lines []string, width int, line lipgloss.Style) []string {
	inner := max(width-2, 1)
	rules := map[int]string{}
	cells := map[int][]int{}
	padded := make([]string, len(lines))
	for i, l := range lines {
		if label, ok := strings.CutPrefix(l, cardRule); ok {
			rules[i], l = label, ""
		}
		if parts := strings.Split(l, cardCell); len(parts) > 1 {
			// Its edges' columns, from the right: a space each side of
			// each cell's text
			ats := make([]int, len(parts)-1)
			end := inner
			for j := len(parts) - 1; j > 0; j-- {
				ats[j-1] = max(end-w(parts[j])-3, 2*j)
				end = ats[j-1]
			}
			cells[i] = ats
			row := pad(cut(" "+parts[0], ats[0]-1), ats[0])
			for j, at := range ats {
				next := inner
				if j+1 < len(ats) {
					next = ats[j+1]
				}
				row += line.Render("│") + pad(" "+parts[j+1], next-at-1)
			}
			padded[i] = row
			continue
		}
		padded[i] = pad(cut(" "+l, inner), inner)
	}
	edge := func(left, join, right string, ats []int) string {
		b := []rune(strings.Repeat("─", inner))
		for _, at := range ats {
			if at >= 0 && at < inner {
				b[at] = []rune(join)[0]
			}
		}
		return line.Render(left + string(b) + right)
	}
	out := []string{edge("╭", "", "╮", nil)}
	for _, l := range padded {
		out = append(out, line.Render("│")+l+line.Render("│"))
	}
	out = append(out, edge("╰", "", "╯", nil))
	for i, label := range rules {
		if label = cut(label, inner-2); label != "" {
			out[i+1] = line.Render("├─") + label + line.Render(strings.Repeat("─", inner-1-w(label))+"┤")
			continue
		}
		out[i+1] = line.Render("├" + strings.Repeat("─", inner) + "┤")
	}
	for i, at := range cells {
		switch {
		case i == 0:
			out[0] = edge("╭", "┬", "╮", at)
		case lines[i-1] == cardRule:
			out[i] = edge("├", "┬", "┤", at)
		}
		switch {
		case i == len(lines)-1:
			out[i+2] = edge("╰", "┴", "╯", at)
		case lines[i+1] == cardRule:
			out[i+2] = edge("├", "┴", "┤", at)
		}
	}
	return out
}

const cardCell = "\x00cell"

// cardRule: a line across the card; what follows it, if any, its label
const cardRule = "\x00rule"

// dimmed: s faint throughout, its styled parts too. They reset it as they
// end, so set again after each. No colors: as it is.
func dimmed(s string) string {
	set := sgrOf(dim)
	if set == "" {
		return s
	}
	return set + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+set) + "\x1b[0m"
}

// shade: line padded to width, on style's background throughout. Its styled
// parts reset it, so set again after each.
func shade(line string, width int, style lipgloss.Style) string {
	set := sgrOf(style)
	if set == "" {
		return line
	}
	line = pad(line, width)
	return set + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+set) + "\x1b[0m"
}

type mode int

const (
	stagesMode mode = iota
	projectsMode
	nextMode
	archiveMode
)

func (m *model) flat() bool { return m.mode == nextMode }

type section struct{ key, glyph, name string }

func (m *model) sectionKey(r *board.Row) string {
	if m.underHeld(r) {
		return m.held.sec
	}
	switch m.mode {
	case projectsMode:
		return r.Space
	case nextMode:
		return levelWords[r.Level]
	case archiveMode:
		return m.archiveSection(r)
	}
	return groupNames[sectionOf(r)]
}

// sections: the stages, else the spaces (a project, a team's board),
// as linear-projects lists them.
func (m *model) sections() []section {
	var out []section
	if m.mode == projectsMode {
		for _, s := range m.status.Spaces {
			out = append(out, section{s.Key, spaceGlyph(s), s.Name})
		}
		return out
	}
	if m.mode == archiveMode {
		return []section{{archivedMine, gArchive, archivedMine}, {archivedOthers, gArchive, archivedOthers}}
	}
	if m.mode == nextMode {
		for _, l := range board.Levels {
			word := levelWords[l]
			out = append(out, section{word, "", strings.ToUpper(word[:1]) + word[1:]})
		}
		return out
	}
	for _, g := range []board.Group{board.Plan, board.Mine, board.Iterate, board.Shipping} {
		out = append(out, section{groupNames[g], groupGlyphs[g], groupNames[g]})
	}
	return out
}

var groupNames = map[board.Group]string{board.Plan: "Inbox", board.Mine: "Bench", board.Iterate: "Audit", board.Shipping: "Outbox"}

var groupGlyphs = map[board.Group]string{board.Plan: gInbox, board.Mine: gBench, board.Iterate: gAudit, board.Shipping: gOutbox}

func topOf(r *board.Row) *board.Row {
	for r.Child && r.Parent != nil {
		r = r.Parent
	}
	return r
}

// sectionOf: Sentry's issues and reviews in the inbox, with Plan's tickets;
// those under way on the bench. A child: its topmost parent's.
func sectionOf(r *board.Row) board.Group {
	r = topOf(r)
	switch {
	case r.Group == board.Errors && r.Bench:
		return board.Mine
	case r.Group == board.Errors:
		return board.Plan
	case r.Group == board.Review && (r.Agent != "" || r.Drafts > 0 || r.Bench):
		return board.Mine
	case r.Group == board.Review:
		return board.Plan
	}
	return r.Group
}

// listRank: the order within a section. In the inbox: Sentry's issues,
// tickets, then reviews. On the bench: my work, Sentry's issues, then reviews.
func listRank(r *board.Row) [2]int {
	section, g := sectionOf(r), topOf(r).Group
	kind := 2 * int(g)
	switch {
	case g == board.Errors && section == board.Mine:
		kind = 2*int(board.Mine) + 1
	case g == board.Errors:
		kind = -1
	}
	return [2]int{int(section), kind}
}

// prFace: a pull request's face: what matters most about it as the glyph (its
// review's, unless closed), its CI as the color.
func prFace(r *board.Row) (face, bool) {
	name := r.Review
	if r.Closed {
		name = "CLOSED"
	}
	f, ok := faces[name]
	if c, known := faces[r.CI]; known && ciColored(r) {
		f.style = c.style
	}
	return f, ok
}

// ciColored: not a conflict, red whatever its CI, green reading as fine; nor
// one closed or merged, its CI telling nothing.
func ciColored(r *board.Row) bool {
	switch r.Review {
	case "CONFLICT", "MERGED", "DEPLOYING", "DEPLOYED":
		return false
	}
	return !r.Closed
}

// issueFace: a Sentry issue's face: its substatus as the glyph, its level as
// the color; its level's own glyph when no substatus is told.
func issueFace(r *board.Row) (face, bool) {
	level, leveled := faces[r.CI]
	f, ok := faces[r.Review]
	if !ok {
		return level, leveled
	}
	if leveled {
		f.style = level.style
	}
	return f, true
}

// checksRunning: its face pulses, red once one failed. Not a review asked of
// my team alone: a distraction, nothing there waiting on me.
func checksRunning(r *board.Row) bool {
	return r.Stage != board.StTeam && ciColored(r) && (r.CI == "PENDING" || r.CI == "FAILURE" && r.CIRunning)
}

// agentWorks: its agent's face pulses; one stuck is steady.
func agentWorks(r *board.Row) bool { return r.Agent == "running" && r.Level != board.Stuck }

// treeMark: a row's dot, the line of those under it down from there; branch:
// what it hangs from, the line of the one it's under, past the lines of those
// further up with a row still to come. A join's tickets, several, are under
// none: the first starts their line. No tree in the focus view.
func (m *model) treeMark(r *board.Row) (branch, dot string) {
	if m.flat() {
		return "", gBullet
	}
	at := slices.Index(m.visible, r)
	over := at >= 0 && at+1 < len(m.visible) && m.treeOver(m.visible[at+1]) == r // the first under it comes right after
	if m.treeOver(r) == nil {
		if over {
			return "", gBulletTie
		}
		return "", gBullet
	}
	branch, dot = gLinkLast, gBulletEnd
	if m.followed(r) {
		branch = gLinkTee
	}
	if r.Parent != nil && m.joins[r.Parent.Joined] != nil && m.joins[r.Parent.Joined].first == r && m.joins[r.Parent.Joined].many {
		branch = gLinkFirst
	}
	if over {
		dot = gBulletBend
	}
	for p := m.treeOver(r); p != nil && m.treeOver(p) != nil; p = m.treeOver(p) {
		if m.followed(p) {
			branch = "│ " + branch
		} else {
			branch = "  " + branch
		}
	}
	return branch, dot
}

// join: pull requests drawn as one tree with their tickets. over: what the pull
// requests are under there: their ticket; several: no row of the list's, those
// tickets under it too (stacked on another: the last ticket, all of them under
// that other)
type join struct {
	over  *board.Row
	first *board.Row // the first ticket
	many  bool
}

// joinUp: those with a ticket in sight; none for a row held where it no longer
// belongs, away from the others
func (m *model) joinUp() {
	m.joins, m.nests = map[*board.Row]*join{}, map[*board.Row]bool{}
	if !m.flat() && m.mode != archiveMode { // a stack's: each archived on its own
		in := map[*board.Row]bool{}
		for _, r := range m.visible {
			in[r] = true
		}
		for _, r := range m.visible {
			m.nests[r] = r.Nests() && in[r.On] && !m.strayed(r) && !m.strayed(r.On)
		}
	}
	for _, r := range m.visible {
		if r.Ticket == nil || !r.Child || r.Parent == nil || r.Parent.Joined == nil || m.torn(r) {
			continue
		}
		if j := m.joins[r.Parent.Joined]; j == nil {
			m.joins[r.Parent.Joined] = &join{over: r, first: r}
		} else if m.hung(r.Parent) {
			j.over = r
		} else if !j.many {
			j.over, j.many = &board.Row{}, true
		}
	}
}

func (m *model) strayed(r *board.Row) bool { return m.held != nil && m.held.stray && m.underHeld(r) }

// torn: strayed from the join it's in
func (m *model) torn(r *board.Row) bool { return m.strayed(r) && !m.held.whole }

// hung: r stacked on another, its own tickets between the two
func (m *model) hung(r *board.Row) bool { return m.nests[r] && !r.Shares }

// treeOver: what r is drawn under: its parent, but in a join or a stack
func (m *model) treeOver(r *board.Row) *board.Row {
	p := m.anyOver(r)
	if m.mode != archiveMode || p == nil {
		return p
	}
	in := p
	if j := m.joins[r.Joined]; j != nil && j.over == p {
		in = j.first
	} else if r.Parent != nil && m.joins[r.Parent.Joined] != nil && m.joins[r.Parent.Joined].over == p {
		in = m.joins[r.Parent.Joined].first
	}
	if m.groups[in] != m.groups[r] || m.groups[r] == "" { // a tree: those archived together alone
		return nil
	}
	return p
}

func (m *model) anyOver(r *board.Row) *board.Row {
	if m.torn(r) {
		return m.parentOf(r)
	}
	if m.nests[r] && (r.Shares || m.joins[r.Joined] == nil) {
		return r.On
	}
	if j := m.joins[r.Joined]; r.Joined != nil && j != nil {
		return j.over
	}
	if p := r.Parent; r.Ticket != nil && r.Child && p != nil && p.Joined != nil && m.joins[p.Joined] != nil {
		if m.hung(p) {
			return p.On
		}
		if j := m.joins[p.Joined]; j.many {
			return j.over
		}
		return nil
	}
	return m.parentOf(r)
}

func (m *model) followed(r *board.Row) bool {
	at := -1
	for i, x := range m.visible {
		if x == r {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	parent := m.treeOver(r)
	for _, x := range m.visible[at+1:] {
		p := m.treeOver(x)
		if p == parent {
			return true
		}
		for ; p != nil && p != r; p = m.treeOver(p) {
		}
		if p == nil {
			return false
		}
	}
	return false
}

// paintFace: f's glyph, as paint paints it; two blanks: no such face
func paintFace(paint func(lipgloss.Style, string) string, f face, ok bool) string {
	if !ok {
		return "  "
	}
	return paint(f.style, f.glyph+" ")
}

// closedTicket: a ticket done, canceled or a duplicate. Done but talked
// about since, not acknowledged, with a flag to enable, or under a pull request still open: not,
// shown for it.
func closedTicket(r *board.Row) bool {
	return r.Ticket != nil && r.Ticket.Closed() && r.Ticket.Talk == "" && len(r.ToEnable) == 0 && !underOpen(r)
}

func underOpen(r *board.Row) bool {
	p := r.Parent
	return r.Child && p != nil && p.Number != 0 && !p.Closed && p.Stage != board.StDeploying && p.Stage != board.StDeployed
}

func ticketOf(r *board.Row, who string) bool {
	return r.Ticket != nil && !r.Ticket.Closed() && r.Ticket.Assignee == who
}

func takenTicket(r *board.Row) bool {
	return r.Ticket != nil && !r.Ticket.Closed() && r.Ticket.Assignee != "" && r.Ticket.Assignee != "me"
}

func (m *model) viewList(width int) string {
	h := m.listHeight()
	c := m.settled(m.measure(), width)
	var lines []string
	cursorLine := 0
	// The cursor's row's top: its section's header's first line, the row
	// heading its section, else its own
	cursorTop, blockTop := 0, -1
	cursorEnd := -1 // to have in sight with it: the list's end
	m.rowLines = m.rowLines[:0]
	var headers []int
	rowOf := map[int]int{}
	// Only the lines in sight are drawn: a row's lines are most of the
	// frame's work.
	drawn := map[int]func() string{}
	// With none at all: why is said.
	for _, sec := range m.sections() {
		// n: its rows, counted; a closed ticket shown faded isn't open.
		n, open := 0, 0
		headed := -1 // its own row
		for i, r := range m.visible {
			if r.Head != nil {
				if r.Space == sec.key {
					headed = i
				}
				continue
			}
			if m.sectionKey(r) == sec.key && (m.flat() || m.mode == archiveMode && m.treeTop(r) || m.mode != archiveMode && m.parentOf(r) == nil) {
				n++
				if !closedTicket(r) {
					open++
				}
			}
		}
		// Its closed tickets hidden, others', a project's not mine: said so in
		// its header
		done, taken, folded := m.hiddenDone[sec.key], m.hiddenTaken[sec.key], m.hiddenOpen[sec.key]
		away := m.hiddenAway[sec.key]
		if m.mode == nextMode { // not counted there
			away = 0
		}
		if headed < 0 && (n == 0 && done+taken+folded+away == 0 || m.mode == projectsMode) {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		var told []string
		if folded > 0 {
			told = append(told, fmt.Sprintf("%d open", folded))
		}
		if done > 0 {
			told = append(told, fmt.Sprintf("%d done", done))
		}
		if taken > 0 {
			told = append(told, fmt.Sprintf("%d taken", taken))
		}
		on := awayLine
		if len(told) > 0 {
			on = doneLine
		}
		if away > 0 {
			told = append(told, m.awayTold(away))
		}
		// On a band: glyph and name, what's hidden, then the count at the far
		// right. Cut to fit: wrapped, the header would take two lines.
		count := countGlyph(open) + " "
		name := sec.name
		if sec.glyph != "" {
			name = sec.glyph + " " + name
		}
		name = cut(name, max(width-2-w(count)-1, 1))
		room, facts := width-2-w(name)-w(count)-1, ""
		if headed >= 0 {
			facts = fitted(m.headFacts(m.visible[headed]), room-1)
			room -= w(facts)
		}
		hidden := ""
		if len(told) > 0 && room > 3 {
			hidden = cut(" · "+strings.Join(told, " · "), room)
		}
		gap := strings.Repeat(" ", max(width-2-w(name)-w(hidden)-w(facts)-w(count), 1))
		ink, faded, edge := band, bandDim, bandCap
		blockTop = len(lines)
		headers = append(headers, len(lines))
		if headed >= 0 {
			m.rowLines = append(m.rowLines, len(lines))
			on = headed
			if headed == m.cursor {
				cursorLine, cursorTop = len(lines), len(lines)
				ink, faded, edge = bandLit.text, bandLit.dim, bandLit.cap
				facts = ansi.Strip(facts)
			}
		}
		if headed >= 0 || len(told) > 0 {
			rowOf[len(lines)] = on
		}
		lines = append(lines, edge.Render(gCapLeft)+ink.Bold(true).Render(name)+faded.Render(hidden+gap)+shade(facts, w(facts), faded)+ink.Bold(true).Render(count)+edge.Render(gCapRight))
		if n > 0 {
			lines = append(lines, "")
		}
		for i, r := range m.visible {
			if r.Head != nil || m.sectionKey(r) != sec.key {
				continue
			}
			if i == m.cursor {
				cursorLine, cursorTop = len(lines), len(lines)
				if blockTop >= 0 {
					cursorTop = blockTop
				}
			}
			blockTop = -1
			m.rowLines = append(m.rowLines, len(lines))
			drawn[len(lines)] = func() string { return m.lit(m.row(r, c, width, i == m.cursor), i == m.cursor) }
			lines = append(lines, "")
			rowOf[len(lines)-1] = i
		}
	}
	switch {
	case len(m.visible) > 0 && h >= listGapMin:
		// The end clear of the bottom line, scrolled to with the last row:
		// sections without one may follow, no cursor to reach them. That row
		// still in sight, under its header
		if m.cursor == len(m.visible)-1 {
			cursorEnd = max(cursorEnd, min(len(lines), cursorLine+h-3))
		}
		lines = append(lines, "")
	case len(m.visible) > 0:
	case m.filter.Value() != "":
		hint := "esc clears the filter"
		if m.awayMatch > 0 {
			hint = m.awayTold(m.awayMatch) + " · ge: see them · " + hint
		}
		lines = append(lines, empty(gNoMatch, "Nothing matches “"+m.filter.Value()+"”", hint, width, h)...)
	case m.mode == archiveMode:
		lines = append(lines, empty(gArchive, "Nothing archived", "e on a row archives it, b snoozes it", width, h)...)
	case m.mode == nextMode:
		lines = append(lines, empty(gNothing, "Nothing needs you", "", width, h)...)
	case m.mode == projectsMode && len(m.status.Spaces) > 0:
	case m.mode == projectsMode:
		lines = append(lines, empty(gNoProject, "No project under way", "", width, h)...)
	default:
		lines = append(lines, empty(gNothing, "All clear", "", width, h)...)
	}
	// The selected row keeps its line as rows come and go around it, as far
	// as the ends allow. Else it's kept in sight: its section's header with
	// it, or two lines above.
	key := ""
	if r := m.selected(); r != nil {
		key = r.Key
	}
	// The next header a line or two down: the list snaps up to it, not its
	// section's last row on top, headless. Past the end if need be.
	snap := func() {
		for _, l := range headers {
			if l == m.offset {
				return
			}
			if l > m.offset && l <= m.offset+2 && l <= cursorLine {
				m.offset = l
				return
			}
		}
	}
	if key != "" && key == m.pin.key && m.pin.line < h {
		want := max(cursorLine-m.pin.line, cursorEnd-h+1)
		m.offset = max(min(want, len(lines)-h), 0)
		if want > m.offset { // held back by the end: snapped again, else each redraw undoes it.
			snap()
		}
	} else {
		if m.cursor == 0 && h >= listGapMin { // the sections of no row above it, as many as fit
			cursorTop = min(cursorTop, max(cursorLine-h+2, 0))
		}
		if top := min(cursorTop, cursorLine-2); top < m.offset {
			m.offset = max(top, 0)
		}
		if cursorEnd = max(cursorEnd, cursorLine); cursorEnd >= m.offset+h {
			m.offset = cursorEnd - h + 1
		}
		m.offset = min(m.offset, max(len(lines)-h, 0))
		snap()
	}
	m.pin.key, m.pin.line = key, cursorLine-m.offset
	sticky := stickyHeader(headers, m.offset, h)
	stuck := ""
	if sticky >= 0 {
		stuck = lines[sticky]
	}
	lines = lines[m.offset:min(m.offset+h, len(lines))]
	clip := lipgloss.NewStyle().MaxWidth(width)
	fit := func(l string) string { return pad(clip.Render(l), width) }
	m.glowRows = map[int]func() string{}
	for i := range lines {
		if draw := drawn[m.offset+i]; draw != nil {
			lines[i] = draw()
			if at, ok := rowOf[m.offset+i]; ok && at >= 0 && (i > 0 || sticky < 0) && shippedGlows() && rowGlows(m.visible[at]) {
				m.glowRows[i] = func() string { return fit(draw()) }
			}
		}
	}
	if sticky >= 0 {
		lines[0] = stuck
	}
	m.shownRows = make([]int, len(lines))
	for i := range lines {
		m.shownRows[i] = -1
		at := m.offset + i
		if i == 0 && sticky >= 0 {
			at = sticky
		}
		if r, ok := rowOf[at]; ok {
			m.shownRows[i] = r
		}
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = fit(lines[i])
	}
	return strings.Join(lines, "\n")
}

// listGapMin: a list lower than it has no line to spare under its last row
const listGapMin = 5

// doneLine: in shownRows, a section's header saying tickets of its are
// hidden; a click shows them, as h does.
const doneLine = -2

// awayLine: telling its archived ones alone: a click goes there
const awayLine = -3

func (m *model) awayTold(n int) string {
	if m.filter.Value() == "" {
		return itoa(n) + " archived"
	} else if n == 1 {
		return "1 archived matches"
	}
	return itoa(n) + " archived match"
}

// stickyHeader: the header line pinned over the list's top (-1: none, also
// in a list too short to spare its top line).
func stickyHeader(headers []int, offset, h int) int {
	if h < 3 {
		return -1
	}
	sticky := -1
	for _, l := range headers {
		switch {
		case l < offset:
			sticky = l
		case l <= offset+2:
			return -1
		default:
			return sticky
		}
	}
	return sticky
}

func empty(glyph, text, hint string, width, h int) []string {
	center := func(s string) string {
		return strings.Repeat(" ", max((width-w(s))/2, 0)) + s
	}
	out := []string{center(accent.Render(glyph + " ")), "", center(dim.Render(text))}
	top := make([]string, max((h-len(out))/2, 0))
	if hint != "" {
		out = append(out, center(dim.Faint(true).Render(hint)))
	}
	return append(top, out...)
}

// emptyCard: a tab's empty state, lined up with the prompt's card under it
// on the Agent tab.
func emptyCard(glyph, text string, width int) []string {
	s := dim.Render(glyph + "  " + text)
	return cardBox([]string{strings.Repeat(" ", max((width-4-w(s))/2, 0)) + s}, width)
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
		return box.Render(strings.Join(empty(gNoRow, "Nothing selected", "", inner, h), "\n"))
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
			name = m.codeName(r, i)
		case tabAgent, tabJobs:
			name = m.agentName(r, i)
		}
		if fetched {
			switch i {
			case tabMain:
				count = pillCount(checksCount(d.Checks))
			case tabActivity, tabNews:
				told := m.newsOf(r).count()
				count = pillCount(told)
				if i == tabActivity {
					count = m.talkCount(r)
				}
				if n := drafts(d.Threads); n > 0 {
					name, count = gDraftComment+" "+name, strings.TrimRight(count, " ")+fmt.Sprintf(" (%d)", n)
				}
			}
		}
		names = append(names, m.sideMark(r, i)+name+count)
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
		content = empty(gNoPR, "No pull request", "", inner, h)
	case tab == tabAgent:
		content = m.agentContent(r, inner)
	case codeTab(tab):
		content = m.diffContent(r, tab, inner)
	case tab == tabJobs:
		content = m.jobsContent(r, inner)
	case !fetched && d != nil && d.err != "":
		content = underCard(wrap(d.err, inner-4, red), inner)
	case !fetched:
		content = underCard([]string{m.spin.View() + blue.Render("fetching it from GitHub")}, inner)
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

// overviewTab: a card joined to the pane's head
func overviewTab(d *detail, width int) []string {
	inner := max(width-4, 1)
	parts := checksParts(d, inner)
	if right := (inner - 3) / 2; right >= columnMin && reviewsPart(d, 1) != nil {
		left := inner - 3 - right
		var checks []string
		for i, p := range checksParts(d, right)[1:] {
			if i > 0 {
				checks = append(checks, "")
			}
			checks = append(checks, p...)
		}
		parts = [][]string{sideBySide(reviewsPart(d, left), checks, left, right)}
	}
	var card []string
	for _, p := range append(parts, descriptionLines(d, inner)) {
		if len(card) > 0 {
			card = append(card, cardRule)
		}
		card = append(card, p...)
	}
	return cardBox(card, width)
}

// columnMin: the narrowest a column of the Overview tab's reviews or checks
// may be, side by side; narrower, one under the other.
const columnMin = 56

func sideBySide(left, right []string, lw, rw int) []string {
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = pad(l, lw) + cardCell + pad(r, rw)
	}
	return out
}

// descriptionLines: a pull request's description as markdown, its images
// shown; thematic breaks are rules across the card.
func descriptionLines(d *detail, inner int) []string {
	body := cleanBody(d.Description)
	if strings.TrimSpace(body) == "" {
		return []string{dim.Render(gNote + " No description")}
	}
	hr := strings.Repeat("─", inner)
	var card []string
	for _, l := range markdown(body, inner, plain()) {
		switch {
		case ansi.Strip(l) == hr:
			card = append(trimBlank(card), cardRule)
		case l == "" && (len(card) == 0 || card[len(card)-1] == cardRule):
		default:
			card = append(card, l)
		}
	}
	card = trimBlank(card)
	if len(card) > 0 && card[len(card)-1] == cardRule {
		card = card[:len(card)-1]
	}
	if len(card) > 0 && card[0] == cardRule {
		card = card[1:]
	}
	return card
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

func wrap(s string, width int, style lipgloss.Style) []string {
	return strings.Split(style.Width(max(width, 1)).Render(s), "\n")
}

// pillCount: a tab's count after its name, as a numeric glyph (0 its own);
// past 9, one telling 9+. A space after it, styled with it, two cells wide.
func pillCount(n int) string {
	switch {
	case n <= 0:
		return " " + gZero + " "
	case n <= len(pickDigits):
		return " " + pickDigits[n-1].glyph + " "
	}
	return " " + gNinePlus + " "
}

// checksCount: the checks failing, the merge group's too, those left out of
// the CI aside.
func checksCount(checks []check) int {
	failing := 0
	for _, c := range checks {
		if !c.Ignored && c.State == "FAILURE" {
			failing++
		}
	}
	return failing
}

func unresolved(threads []thread) int {
	return count(threads, func(t thread) bool { return !t.Resolved && !t.Draft })
}

// drafts: the comments in my pending review, the threads it starts and the
// replies to others'
func drafts(threads []thread) int {
	n := 0
	for _, t := range threads {
		n += b2i(t.Draft)
		for _, c := range t.Comments {
			n += b2i(c.Draft)
		}
	}
	return n
}

// checkOrder: failing, running, cancelled (another run's, a merge queue
// entry gone: none of their own), passing (shards only, the others by workflow).
var checkOrder = map[string]int{"FAILURE": 0, "PENDING": 1, "CANCELLED": 2, "SUCCESS": 3}

func reviewsPart(d *detail, inner int) []string {
	if len(d.Reviewers) == 0 && d.ApprovalsRequired+d.OwnersMissing == 0 {
		return nil
	}
	head := []string{bold.Render("Reviews")}
	if d.ApprovalsRequired+d.OwnersMissing > 0 {
		head = approvalLines(d.Approvals, d.ApprovalsRequired, d.OwnersMissing, inner)
	}
	return append(head, reviewLines(d.Reviewers, inner)...)
}

func checksParts(d *detail, inner int) [][]string {
	var queue, own []check
	var skipped []check
	for _, c := range d.Checks {
		switch {
		case c.State == "SKIPPED":
			skipped = append(skipped, c)
		case c.Queue:
			queue = append(queue, c)
		default:
			own = append(own, c)
		}
	}
	var parts [][]string
	part := func(lines ...string) { parts = append(parts, lines) }
	if rev := reviewsPart(d, inner); rev != nil {
		part(rev...)
	}
	title := "Checks"
	if len(queue) > 0 {
		part(checksPart(bold.Render("In the merge queue"), queue, nil, inner)...)
		title = "On the pull request"
	}
	head := bold.Render(title)
	if len(d.Checks) == 0 {
		part(head, dim.Render("No checks"))
	} else {
		part(checksPart(head, own, skipped, inner)...)
	}
	return parts
}

// shardName: a job split in numbered ones: "Ruby tests (3)".
var shardName = regexp.MustCompile(`^(.+) \(\d+\)$`)

// foldShards: a job's shards still to finish on one line, those passed once
// none is, the longest's time on it; those failed or cancelled keep theirs,
// for their log.
func foldShards(checks []check) []check {
	type job struct {
		name    string
		ignored bool
	}
	jobOf := func(c check) (job, bool) {
		m := shardName.FindStringSubmatch(c.Name)
		if m == nil {
			return job{}, false
		}
		return job{m[1], c.Ignored}, true
	}
	shards, done, passed := map[job]int{}, map[job]int{}, map[job]int{}
	for _, c := range checks {
		if j, ok := jobOf(c); ok {
			shards[j]++
			done[j] += b2i(c.State != "PENDING")
			passed[j] += b2i(c.State == "SUCCESS")
		}
	}
	var out []check
	at := map[job]int{}
	for _, c := range checks {
		j, ok := jobOf(c)
		state, n := "PENDING", done[j]
		if n == shards[j] {
			state, n = "SUCCESS", passed[j] // not the failed ones, on lines of their own
		}
		if ok && c.State == "SUCCESS" && state == "PENDING" {
			continue // in that line's count
		}
		if !ok || c.State != state || shards[j] == 1 {
			out = append(out, c)
			continue
		}
		i, seen := at[j]
		if !seen {
			at[j] = len(out)
			c.Name, c.Shards, c.Done = j.name, shards[j], n
			out = append(out, c)
			continue
		}
		out[i].Running = out[i].Running || c.Running
		out[i].Took = max(out[i].Took, c.Took)
	}
	return out
}

// checksMost: a section's checks take no more lines, logs aside, unless those
// failing, running, cancelled or sharded do by themselves.
const checksMost = 15

// workflowLines: the checks passed and skipped with no line of their own: one
// per workflow with several, most passed first, the others together on the
// last, for the lines to add up to the title's counts; none when no workflow
// has several. Past most lines, the smallest workflows go with the others.
func workflowLines(checks []check, most, width int) []string {
	type tally struct {
		name            string
		passed, skipped int
	}
	by := map[string]*tally{}
	for _, c := range checks {
		t := by[c.Workflow]
		if t == nil {
			t = &tally{name: c.Workflow}
			by[c.Workflow] = t
		}
		t.passed += b2i(c.State == "SUCCESS")
		t.skipped += b2i(c.State == "SKIPPED")
	}
	var lines []*tally
	others := &tally{name: "Others"}
	fold := func(t *tally) {
		others.passed += t.passed
		others.skipped += t.skipped
	}
	for name, t := range by {
		if name != "" && t.passed+t.skipped > 1 {
			lines = append(lines, t)
		} else {
			fold(t)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	byPassed := func(a, b *tally) int {
		return cmp.Or(b.passed-a.passed, b.skipped-a.skipped, strings.Compare(a.name, b.name))
	}
	if len(lines)+b2i(others.passed+others.skipped > 0) > most {
		slices.SortFunc(lines, func(a, b *tally) int {
			return cmp.Or(b.passed+b.skipped-a.passed-a.skipped, byPassed(a, b))
		})
		kept := max(most-1, 0)
		for _, t := range lines[kept:] {
			fold(t)
		}
		lines = lines[:kept]
	}
	slices.SortFunc(lines, byPassed)
	if others.passed+others.skipped > 0 {
		lines = append(lines, others)
	}
	// In columns, one no line has left out
	cell := func(n, most int, word string) string {
		text := func(n int) string { return fmt.Sprintf("  %d %s", n, word) }
		switch {
		case most == 0:
			return ""
		case n == 0:
			return strings.Repeat(" ", w(text(most)))
		}
		return strings.Repeat(" ", w(text(most))-w(text(n))) + text(n)
	}
	var mostPassed, mostSkipped int
	for _, t := range lines {
		mostPassed, mostSkipped = max(mostPassed, t.passed), max(mostSkipped, t.skipped)
	}
	var out []string
	for _, t := range lines {
		f, style := face{glyph: gSkipped, style: dim}, dim
		if t.passed > 0 {
			f, style = faces["SUCCESS"], plain()
		}
		right := cell(t.passed, mostPassed, "passed") + cell(t.skipped, mostSkipped, "skipped")
		room := max(width-w(right)-3, 1)
		out = append(out, f.style.Render(f.glyph+" ")+" "+pad(style.Render(cut(t.name, room)), room)+dim.Render(right))
	}
	return out
}

func checksPart(head string, checks, skipped []check, inner int) []string {
	passed := count(checks, func(c check) bool { return c.State == "SUCCESS" })
	var shown []check
	tallied := slices.Clone(skipped)
	for _, c := range foldShards(checks) {
		if c.State == "SUCCESS" && c.Shards == 0 {
			tallied = append(tallied, c)
		} else {
			shown = append(shown, c)
		}
	}
	var counts []string
	if passed > 0 {
		counts = append(counts, fmt.Sprintf("%d passed", passed))
	}
	if len(skipped) > 0 {
		counts = append(counts, fmt.Sprintf("%d skipped", len(skipped)))
	}
	if len(counts) > 0 {
		head += " " + dim.Render(strings.Join(counts, ", "))
	}
	return slices.Concat([]string{head, checksBar(checks, len(skipped), inner)}, checkLines(shown, inner), workflowLines(tallied, checksMost-len(shown), inner))
}

// checksBar: checks, skipped ones too, as GitHub's merge box shows them: a
// stretch per state in order, a cell at least.
func checksBar(checks []check, skipped, width int) string {
	states := []struct {
		state string
		style lipgloss.Style
	}{{"SUCCESS", green}, {"SKIPPED", dim}, {"CANCELLED", dim}, {"PENDING", blue}, {"FAILURE", red}}
	counts := make([]int, len(states))
	for _, c := range checks {
		for i, s := range states {
			if c.State == s.state {
				counts[i]++
			}
		}
	}
	counts[1] += skipped
	var segs []barSeg
	for i, n := range counts {
		if n > 0 {
			segs = append(segs, barSeg{n, states[i].style})
		}
	}
	return stretchBar(segs, width)
}

type barSeg struct {
	n     int
	style lipgloss.Style
}

// stretchBar: each segment a cell at least; a gap between them, unless
// too narrow.
func stretchBar(segs []barSeg, width int) string {
	total := 0
	for _, s := range segs {
		total += s.n
	}
	if total == 0 || width <= 0 {
		return ""
	}
	gaps := len(segs) - 1
	if width-gaps < len(segs) {
		gaps = 0
	}
	room := width - gaps
	cells := make([]int, len(segs))
	rems := make([]int, len(segs))
	used := 0
	for i, s := range segs {
		cells[i], rems[i] = s.n*room/total, s.n*room%total
		used += cells[i]
	}
	for used < room {
		best := 0
		for i := range rems {
			if rems[i] > rems[best] {
				best = i
			}
		}
		cells[best]++
		rems[best] = -1
		used++
	}
	for i := range cells {
		for cells[i] == 0 && room >= len(segs) {
			longest := 0
			for j := range cells {
				if cells[j] > cells[longest] {
					longest = j
				}
			}
			cells[longest]--
			cells[i]++
		}
	}
	var b strings.Builder
	for i, s := range segs {
		if i > 0 && gaps > 0 {
			b.WriteString(" ")
		}
		b.WriteString(s.style.Render(strings.Repeat("━", max(cells[i], 0))))
	}
	return b.String()
}

// approvalLines: the approvals given of those required, a segment each; code
// owners still missing, a segment each, never given.
func approvalLines(given, required, owners, width int) []string {
	given = min(given, required) // more than required: all given, owners aside
	left := required - given + owners
	note := green.Render("all given")
	if left > 0 {
		note = dim.Render(fmt.Sprintf("%d still required", left))
	}
	segs := make([]barSeg, required+owners)
	for i := range segs {
		segs[i] = barSeg{1, dim}
		if i < given {
			segs[i].style = green
		}
	}
	return []string{bold.Render("Approvals") + " " + note, stretchBar(segs, width)}
}

var reviewFaces = map[string]face{
	"REQUESTED":         {gReviewRequired, yellow, "requested"},
	"APPROVED":          faces["APPROVED"],
	"CHANGES_REQUESTED": faces["CHANGES_REQUESTED"],
	"COMMENTED":         {gComment, dim, "commented"},
	"DISMISSED":         {gComment, dim, "dismissed"},
}

// reviewLines: a team's members linked under it
func reviewLines(rs []reviewer, width int) []string {
	var out []string
	var line func(r reviewer, lead string)
	line = func(r reviewer, lead string) {
		f, ok := reviewFaces[r.State]
		if !ok {
			f = face{gReviewRequired, dim, strings.ToLower(r.State)}
		}
		if r.CodeOwner {
			f.glyph = gCodeOwner
		}
		notes := []string{f.style.Render(f.word)}
		if r.CodeOwner {
			notes = append(notes, plain().Render("code owner"))
		}
		if r.Stale {
			notes = append(notes, dim.Render("older commit"))
		}
		if r.Again {
			notes = append(notes, yellow.Render("asked again"))
		}
		right := strings.Join(notes, dim.Render(" · "))
		name := r.Name
		if r.Bot {
			name += " (bot)"
		}
		style := plain()
		if r.Team {
			style = bold
		}
		if r.State != "REQUESTED" && r.State != "CHANGES_REQUESTED" && r.Stale || r.Bot {
			style = dim
		}
		room := width - w(right) - w(lead) - 4
		out = append(out, lead+f.style.Render(f.glyph+" ")+" "+
			pad(style.Render(cut(name, max(room, 1))), room+1)+right)
		for i, m := range r.Members {
			line(m, dim.Render(map[bool]string{true: gLinkLast, false: gLinkTee}[i == len(r.Members)-1]+" "))
		}
	}
	for _, r := range rs {
		line(r, "")
	}
	return out
}

func checkLines(checks []check, width int) []string {
	shown := slices.Clone(checks)
	sort.SliceStable(shown, func(i, j int) bool {
		if a, b := checkOrder[shown[i].State], checkOrder[shown[j].State]; a != b {
			return a < b
		}
		return !shown[i].Ignored && shown[j].Ignored
	})
	var out []string
	for _, c := range shown {
		f := faces[c.State]
		took := ""
		switch {
		case c.Running:
			took = "running " + board.Span(c.Took, true, false)
		case c.Took > 0:
			took = board.Span(c.Took, true, false)
		}
		name := c.Name
		style := plain()
		if c.Ignored {
			name += " (not counted)"
			style = dim
		}
		took = dim.Render(took)
		if c.Shards > 0 {
			took = strings.TrimRight(style.Render(fmt.Sprintf("%d/%d", c.Done, c.Shards))+"  "+took, " ")
		}
		out = append(out, f.style.Render(f.glyph+" ")+" "+
			pad(style.Render(cut(name, max(width-w(took)-4, 1))), width-w(took)-3)+took)
		// Its log's excerpt, wrapped, behind a bar.
		for _, l := range c.Log {
			text := strings.TrimLeft(l.Text, " ")
			indent, style := l.Text[:len(l.Text)-len(text)], dim
			if l.Strong {
				style = plain()
			}
			for _, part := range wrap(text, width-5-len(indent), plain()) {
				out = append(out, dim.Render("   │ ")+style.Render(indent+strings.TrimRight(part, " ")))
			}
		}
	}
	return out
}
