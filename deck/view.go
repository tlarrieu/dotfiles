package main

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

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

// cut: s within width, an ellipsis for what's left out; its styles kept
// whole (each closed), in time linear in s (a minified file's line, say)
func cut(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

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

// The time column: since when, or time left to merge; nothing on a
// ticket's row but in the projects' view (the Ticket tab tells)
func when(r *board.Row, now time.Time) string {
	switch {
	case r.Ticket != nil && r.Group != board.Projects:
		return ""
	case r.ETA > 0:
		return board.Span(r.ETA, false, true)
	case !r.Since.IsZero():
		return board.Span(now.Sub(r.Since), r.Seconds, false)
	}
	return ""
}

// The list's room: all but the top line, a blank one under it, and the
// bottom line
func (m *model) listHeight() int { return max(m.height-3, 1) }

// splitMin: the narrowest window the list and the details share
const splitMin = 120

// panes: the list's width and the details' (0: not shown), side by side
// from splitMin columns, the list alone below it; the details alone, made
// full (tab)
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

// detailInset: the details' text from the pane's left edge: past a cell
// of padding (beside the list, no rule parting them: their cards do)
const detailInset = 1

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	useMode(m.barModeOf()) // (the pills, the bands, the cursor's row, the frame: in the mode's color)
	listW, detailW := m.panes()
	var body string
	switch {
	case m.help:
		help := lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.listHeight()).Render(m.viewHelp(m.listHeight()))
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, help)
	case m.confirm != nil:
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, m.viewConfirm(m.width))
	case m.ask != nil && !m.ask.pane && m.ask.talk == nil: // (inline: in the Agent tab, comment mode's tab, see paneBody)
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, m.viewAsk(m.width, m.listHeight()))
	case detailW == 0:
		body = m.viewList(listW)
	case listW == 0:
		body = m.viewDetail(detailW)
	default:
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.viewList(listW), m.viewDetail(detailW))
	}
	// What's there on top, where the data stands (and the filter) at the
	// bottom
	frame := lipgloss.JoinVertical(lipgloss.Left, m.viewTop(), "", body, m.viewBottom())
	if m.peekShown() != nil { // (a link peeked at, over it: see peek.go)
		frame = m.viewPeek(frame)
	}
	if m.pool != nil && m.confirm == nil && !m.help { // (over it: see worktrees.go)
		frame = m.overPool(frame)
	}
	if m.picker != nil { // (over it, near its top: see viewPicker)
		frame = m.overPicker(frame)
	}
	frame, spots := notePics(frame)
	m.picSpots = append(spots, noteLinks(frame)...)
	return placeCursor(frame)
}

// overPicker: the picker drawn over frame, centered, right over the
// bottom line (as high as it opened: it stays put as it filters); where,
// kept for the mouse (see pickerMouse)
func (m *model) overPicker(frame string) string {
	box := strings.Split(m.viewPicker(m.width), "\n")
	p := m.picker
	p.wide = lipgloss.Width(box[0])
	p.left = max((m.width-p.wide)/2, 0)
	p.top = max(strings.Count(frame, "\n")-len(box), lipgloss.Height(m.viewTop())+2) // (on the bottom line, as snacks' on nvim's statusline)
	return overlay(frame, box, p.left, p.top)
}

// overlay: box's lines drawn over frame's, from column left of line top
// on (what's beside them kept; the bottom line left as it is)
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

// viewTop: the name, what needs me (the most urgent level's count, then
// all), the agents at work (the sections count the rest); at its right,
// dimmed, ? keys (room for it)
func (m *model) viewTop() string {
	var todo int
	states := map[string]int{}
	levels := map[board.Level]int{}
	for _, r := range m.rows {
		if r.Agent != "" {
			states[r.Agent]++
		}
		if r.NeedsMe && r.Group != board.Projects {
			todo++
			levels[r.Level]++
		}
	}
	sep := dim.Render(" · ")
	// Its glyph, the view's, then deck's name, past it the view's (the
	// stages' none)
	v := modes[m.mode]
	line := accent.Bold(true).Render(" " + v.glyph + " deck")
	if v.name != "" {
		line += dim.Render(" › ") + accent.Render(v.name)
	}
	line += sep
	m.todoSpot = [2]int{}
	if todo > 0 {
		what := ""
		for _, l := range board.Levels { // the most urgent one, first
			if n := levels[l]; n > 0 {
				f := levelFaces[l]
				what = f.style.Render(fmt.Sprintf("%d %s", n, f.word)) + sep
				break
			}
		}
		what += yellow.Render(fmt.Sprintf("%d need you", todo))
		m.todoSpot = [2]int{w(line), w(line) + w(what)} // (a click: the next, see click)
		line += what
	} else {
		line += dim.Render("nothing needs you")
	}
	if n := agentCount(states); n > 0 {
		line += sep + plural(n, "agent") + dim.Render(": ") + agentBreakdown(states)
	}
	if keys := dim.Render("? keys "); w(line)+1+w(keys) <= m.width { // (at its right, room for it)
		line = pad(line, m.width-w(keys)) + keys
	}
	return pad(lipgloss.NewStyle().MaxWidth(m.width).Render(line), m.width)
}

func agentCount(states map[string]int) int {
	n := 0
	for _, c := range states {
		n += c
	}
	return n
}

// agentBreakdown: how many agents in each state, in the agents' view's
// order, each in its face's color
func agentBreakdown(states map[string]int) string {
	var parts []string
	other := agentCount(states)
	for _, s := range agentStates {
		if n := states[s]; n > 0 {
			parts = append(parts, agentFaces[s].style.Render(fmt.Sprintf("%d %s", n, agentFaces[s].word)))
			other -= n
		}
	}
	if other > 0 {
		parts = append(parts, dim.Render(fmt.Sprintf("%d other", other)))
	}
	return strings.Join(parts, dim.Render(" · "))
}

// filterWidth: the filter's pill at least, inside its caps
const filterWidth = 32

// filterPill: the filter as it's typed, on a pill like a section's header
// (see viewList), its glyph first, growing with what's typed. Drawn here,
// the terminal's cursor in it (see cursor.go), not the input's block. Kept
// (enter), off the pill: its glyph and text alone, where they were
func (m *model) filterPill() string {
	text := []rune(m.filter.Value())
	if !m.filtering {
		return " " + accent.Render(gFilter+" "+string(text)) // the cap's cell
	}
	pos := min(m.filter.Position(), len(text))
	typed := band.Render(string(text[:pos]) + cursorMark + string(text[pos:]))
	if len(text) == 0 {
		typed = cursorMark + band.Faint(true).Render(m.filter.Placeholder)
	}
	inner := band.Render(gFilter+" ") + typed
	inner += band.Render(strings.Repeat(" ", max(filterWidth-w(inner), 1)))
	return banded(inner)
}

// banded: s between the band's rounded ends (a pill: a section's header,
// the filter, the active tab)
func banded(s string) string { return bandCap.Render(gCapLeft) + s + bandCap.Render(gCapRight) }

// tabSpot: a tab's pill on screen, its columns (from x, to before end, in
// the pane's content) and the tab it stands for (see click)
type tabSpot struct{ x, end, tab int }

// tabBar: the pills, as paneBody lays them (two cells apart), their spots
// noted (tabs: the tab each stands for); too many for width, the last
// ones dropped, the active one's kept (on, see shownTab): on a line, each
// shown where a click finds it
func (m *model) tabBar(pills []string, tabs []int, on, width int) []string {
	total := func() int {
		n := 0
		for _, p := range pills {
			n += w(p) + 2
		}
		return n - 2
	}
	for i := len(pills) - 1; i >= 0 && len(pills) > 1 && total() > width; i-- {
		if tabs[i] != on {
			pills, tabs = slices.Delete(pills, i, i+1), slices.Delete(tabs, i, i+1)
		}
	}
	m.tabSpots = m.tabSpots[:0]
	x := 0
	for i, p := range pills {
		m.tabSpots = append(m.tabSpots, tabSpot{x, x + w(p), tabs[i]})
		x += w(p) + 2
	}
	return pills
}

// tabPill: a tab's name (its count after a bar), the active one on a pill
// (as a section's header), the others on a dim one (no theme: a cell in on
// each side), so that none moves
func tabPill(name string, on bool) string {
	style, tinted := pill, pill.GetBackground() != (lipgloss.NoColor{})
	if on {
		style = band.Bold(true)
	}
	text := style.Render(name)
	// A mark before it (a glyph: "✎ Discussion 0 (2)"), apart
	mark := ""
	if r, _ := utf8.DecodeRuneInString(name); r >= 0xe000 && r <= 0xf8ff || r >= 0xf0000 {
		mark, name, _ = strings.Cut(name, " ")
		mark += " "
	}
	// Its count apart ("Overview │ 1"): a box's bar, the cell's height
	// whole, in the background's color, a hole through the pill
	if tab, count, ok := strings.Cut(name, " "); ok {
		bar := style.Render("│")
		if fadeBg != "" && (on || tinted) {
			bar = style.Faint(false).Foreground(lipgloss.Color(fadeBg)).Render("│") // (not faint: the hole whole)
		}
		text = style.Render(mark+tab+" ") + bar + style.Render(" "+count)
	} else {
		text = style.Render(mark + name)
	}
	switch {
	case on:
		return banded(text)
	case !tinted: // (no theme: no tint)
		return " " + dim.Render(ansi.Strip(text)) + " "
	}
	return pillCap.Render(gCapLeft) + text + pillCap.Render(gCapRight)
}

// agentContent: the Agent tab's lines: its agent's transcript, else why
// none was started
func (m *model) agentContent(r *board.Row, width int) []string {
	switch {
	case m.eggFor(r) == eggFailed:
		return unspawnedTab(m.unspawnedWhy(r), width)
	case r.Session == "": // (on its way, see spawnFor): its first prompt, as a turn to come, glowing as a turn at work (see agentTab)
		// Not known yet (agent-pr's, once it fetched the pull request): what for
		text := gPrompt + " " + m.spawnPrompt(r)
		if text == gPrompt+" " {
			text = "Its prompt on its way"
			if r.Task != "" && r.Number != 0 {
				text = "Its prompt to " + r.Task + " it on its way, once agent-pr has fetched #" + itoa(r.Number)
			}
		}
		card, _ := m.glowCard(wrap(text, max(width-4, 1), dim.Faint(true)), starting, width)
		return card
	}
	// At work on a prompt sent, not in its transcript yet: Thinking… on
	// that prompt's card, not on its last turn's (see promptTail)
	typing := m.inlineOn(r) != nil
	running := r.Agent == "running"
	onSent := running && m.sending(r.Session) >= 0
	return m.agentTab(r.Session, running && !onSent, typing, width)
}

// agentFoot: what the Agent tab pins under its transcript, whatever its
// scroll (see paneBody), as tall as it is: what its agent asks of me,
// then my prompts pending (sending, queued), its draft
func (m *model) agentFoot(r *board.Row, width int) []string {
	if r == nil || r.Session == "" || m.eggFor(r) == eggFailed {
		return nil
	}
	onSent := r.Agent == "running" && m.sending(r.Session) >= 0 // (Thinking… on it: see agentContent)
	foot := m.requestCard(r.Session, width)
	if m.peekOn != nil { // (a peek's: to look, no prompt to type, see peek.go)
		return foot
	}
	return append(foot[:len(foot):len(foot)], m.promptTail(r.Session, onSent, width)...)
}

// paneBody: a detail pane: its tabs; then what's shown (see paneHead),
// in a card pinned right under them (none: a blank line instead); then its content,
// scrolled (see m.scroll; the Agent tab's, a ticket's Discussion tab's: up
// from its end, see fromEnd) to fit
// height, clipped to width. Joined (join: the content a card), the head's
// bottom border a rule while the card's under it, its top border gone;
// else closed, the content straight under it
func (m *model) paneBody(tabs, head []string, join bool, content []string, agent, sticky bool, width, height int) string {
	var follow *stop         // (comment mode's cursor, moved: scrolled to, see talk.go)
	var border string        // (the card's top border, joined: its cells' edges on the head's bottom, see below)
	lineAt := -1             // (line mode's cursor, moved: in sight, see lines.go)
	boxFrom, boxTo := -1, -1 // (comment mode's box: in sight, see talkbox.go)
	if !agent {
		content, boxFrom, boxTo = m.talkBoxes(content) // (first: what's under them moved, the cursors' frames as drawn)
		content, follow = m.talkFrame(content)
		content, lineAt = m.lineFrame(content)
	}
	m.paneDrop = 0
	var top []string
	if len(tabs) > 0 {
		top = []string{strings.Join(tabs, "  "), ""}
	}
	card := len(content) > 0 && strings.HasPrefix(ansi.Strip(content[0]), "╭")
	switch {
	case len(head) > 0 && join && card && !agent: // (its top border the head's bottom)
		border, content = content[0], content[1:]
		m.paneHunks, m.paneFiles = shiftedLines(m.paneHunks), shiftedFiles(m.paneFiles) // (their lines as drawn, see hunks.go)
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
	if agent && m.selected() != nil { // (what its agent is at, under its title)
		head = headPrompt(head, m.latestPrompt(m.selected().Session), width)
	}
	if len(head) > 0 { // (right under the tabs, no blank line)
		top = append(append(top[:min(len(top), 1)], head...), "") // (its bottom, see below)
	}
	// The Agent tab's foot, pinned under the transcript (see agentFoot),
	// as tall as it is (its top cut, past the pane: its choices, my
	// prompts last kept); its input box under it, always (see agentBox),
	// its rows kept for it. Focused (i, see inline.go), as many as it
	// took unfocused: what it grows by drawn over what's above it, nothing
	// moving (what it hides seen scrolling past the end, see
	// detailDown); its skills over what's right above it
	// Else a tab's own foot (a file at a time's, see focus.go), pinned
	// at the pane's bottom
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
		} else if m.peekOn == nil { // (a peek's: no input box, see peek.go)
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
	if a := m.newBoxOn(); a != nil && !agent { // (a new comment's, at the Discussion tab's bottom: see talkbox.go)
		foot = m.newBoxFoot(a, width)
		reserve = len(foot)
	} else if d, ok := m.newDraftOn(); ok && !agent { // (left: dimmed there)
		foot = newDraftFoot(d, width)
		reserve = len(foot)
	}
	avail := max(height-len(top), 0)
	room := max(avail-len(pinned)-reserve, 0)
	// What the prompt hides (all of it, but its own rows: as tall as it
	// is), scrolled past the end at most; none open, none
	hides := max(min(len(content), room)+len(pinned)-max(avail-len(foot), 0), 0)
	m.pastEnd = 0
	if len(foot) > 0 && m.fromEnd() {
		m.pastEnd = hides
	}
	if follow != nil { // (under what's above told; a file's head pinned, see stickyHead)
		m.scroll = talkScroll(*follow, len(content), room, 1+2*b2i(sticky), m.fromEnd())
	}
	if lineAt >= 0 && follow == nil {
		m.scroll = lineScroll(m.scroll, lineAt, room, hunkTop*b2i(sticky))
	}
	if boxFrom >= 0 { // (all of it, its top first: taller than the window, its input's last lines kept in sight)
		flip := func(s int) int { return len(content) - room - s } // (from the end: from the top, and back)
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
	jumped := sticky && m.hunkJump != 0 && m.landHunk(len(content), room)           // (see hunks.go)
	jumped = sticky && m.fileJump != "" && m.landFile(len(content), room) || jumped // (see viewed.go)
	if a := m.newBoxOn(); a != nil && !agent && !m.fromEnd() {                      // (at its end as it opened, kept there as the box grows; from its end, there as is)
		end := max(len(content)-room, 0)
		if a.talk.end < 0 || m.scroll >= a.talk.end {
			m.scroll = end
		}
		a.talk.end = end
	}
	m.scroll = max(min(m.scroll, max(len(content)-room, 0)), -m.pastEnd)
	if sticky { // (past what's left of a file under its pinned head, see snapSticky; not off the cursor)
		if follow == nil && !jumped && lineAt < 0 && !m.lineOn() {
			m.scroll = max(min(snapSticky(content, m.scroll, room, m.scroll >= m.drawnScroll), max(len(content)-room, 0)), 0)
		}
		m.drawnScroll = m.scroll
	}
	past := max(-m.scroll, 0) // (blank under it, all shown above it once)
	start, end := m.scroll, min(m.scroll+room, len(content))
	if m.fromEnd() { // (its latest last: up from its end)
		end = len(content) - max(m.scroll, 0)
		start = max(end-(room-past), 0)
	}
	all, full := len(content), content
	m.paneFrom, m.paneTo = start, end
	content = content[start:end]
	// What's hidden above, below, told on the window's edges (see torn);
	// joined, above on the head's bottom rule, no line of the card's
	// taken for it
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
	if sticky { // (the topmost file's head, pinned over the window's first lines, see stickyHead)
		content = stickyHead(full, start, content, width)
		content = hunkArrow(content, start, m.hunkShown(start, start+len(content))) // (see hunks.go)
	}
	if len(head) > 0 && headGlyph(head) { // (its glyph's rule, down to its bottom)
		top[len(top)-1] = joint(top[len(top)-1], headSplit, "┴")
	}
	if len(head) > 0 { // (a badge's cell's edge, down to its bottom too, see paneHeadBadge)
		last := []rune(ansi.Strip(head[len(head)-1]))
		for col := headSplit + 1; col < len(last)-1; col++ {
			if last[col] == '│' {
				top[len(top)-1] = joint(top[len(top)-1], col, "┴")
			}
		}
	}
	if joined && border != "" { // (the card's cells' edges, up to it too: its first line's in sight)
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
	// The Agent tab's box at the bottom (a new comment's), however short its tab: the
	// room left blank over what's pinned (right over the box, as ever)
	gap := 0
	if len(foot) > 0 || !agent && len(pinned) > 0 {
		gap = max(avail-reserve-len(content)-len(pinned)-past, 0)
	}
	body := append(append(append(content, make([]string, gap)...), pinned...), make([]string, past)...)
	under := max(min(len(body), avail-len(foot)), 0) // (past it: hidden by the prompt)
	content = append(overPop(body[:under], pop, under), foot...)
	clip := lipgloss.NewStyle().MaxWidth(width)
	lines := append([]string{}, top...)
	for _, l := range content {
		lines = append(lines, clip.Render(l))
	}
	return strings.Join(lines, "\n")
}

// stickyCard: the card full[start] is in, scrolled past its top (its
// top, its bottom border's line); ok false: none (between cards, its own
// top in sight)
func stickyCard(full []string, start int) (top, bottom int, ok bool) {
	if start <= 0 || start >= len(full) {
		return 0, 0, false
	}
	top = -1
	for i := start; i >= 0; i-- {
		if strings.HasPrefix(ansi.Strip(full[i]), "╭") {
			top = i
			break
		}
		if !inCard(full[i]) { // (between cards)
			return 0, 0, false
		}
	}
	if top < 0 || top >= start || top+1 >= len(full) {
		return 0, 0, false
	}
	bottom = top + 1
	for bottom < len(full)-1 && !strings.HasPrefix(ansi.Strip(full[bottom]), "╰") {
		bottom++
	}
	return top, bottom, true
}

// stickyContent: the last row of a card's content in a window room tall
// on full from start (before its bottom border, before the window's last
// line when that tells what's below: see torn); its head pinned over the
// rows above it (see stickyHead), 3
func stickyContent(full []string, start, bottom, room int) int {
	return min(bottom-1-start, room-1-b2i(start+room < len(full)))
}

// snapSticky: the scroll of a window room tall on full, start, where a
// file's pinned head (see stickyHead) has none of its content left under
// it: on to the next card's top (down), else back to where its content
// last showed under it (its own top, too short a card)
func snapSticky(full []string, start, room int, down bool) int {
	top, bottom, ok := stickyCard(full, start)
	if !ok || room-1-b2i(start+room < len(full)) < 4 || stickyContent(full, start, bottom, room) >= 3 {
		return start // (a window too short for its head and a line: as it is)
	}
	if down {
		return bottom + 1
	}
	if up := bottom - 4; up > top && stickyContent(full, up, bottom, room) >= 3 {
		return up
	}
	return top
}

// stickyHead: lines, full[start:] in a window (torn already: its first
// line telling what's hidden above, its last what's below if more is),
// the topmost card's top pinned over its first three (a file's, in the
// Code and Pending tabs): its border (what's hidden above told on it),
// its head (its name, its counts), its rule into its content. While that
// card's own top is scrolled past and some of its content shows under it
// (else snapped past, see snapSticky)
func stickyHead(full []string, start int, lines []string, width int) []string {
	top, bottom, ok := stickyCard(full, start)
	if !ok || len(lines) < 4 || stickyContent(full, start, bottom, len(lines)) < 3 {
		return lines
	}
	lines = append([]string{}, lines...)
	lines[0] = cellJoined(dashed("╭", "╮", hidden("↑", start), width), full[top], '┬')
	lines[1] = full[top+1]
	lines[2] = cardLine.Render("├" + strings.Repeat("─", max(width-2, 0)) + "┤")
	if rule := full[top+2]; strings.HasPrefix(ansi.Strip(rule), "├") { // (its own: its cell's edge joined, see cardCell)
		lines[2] = rule
	}
	return lines
}

// cellJoined: border, drawn over was (a card's border, a rule), its joins
// kept (join: ┬, a cell's edge under it; ┴, over it: see cardCell) where
// it has a dash (not its label)
func cellJoined(border, was string, join rune) string {
	plain, old := []rune(ansi.Strip(border)), []rune(ansi.Strip(was))
	for at := 1; at < min(len(plain), len(old))-1; at++ {
		if old[at] == join && (plain[at] == '┄' || plain[at] == '─') {
			border = ansi.Cut(border, 0, at) + cardLine.Render(string(join)) + ansi.Cut(border, at+1, len(plain))
		}
	}
	return border
}

// inCard: whether line is a card's, within it (its side border first; a
// rule across it): what the head joins (see paneBody)
func inCard(line string) bool {
	l := ansi.Strip(line)
	return strings.HasPrefix(l, "│") || strings.HasPrefix(l, "├") || strings.HasPrefix(l, "╰")
}

// torn: lines, a window of a longer whole (above, below: its lines
// hidden over, under it), told so on its edges: its first line, its last,
// as a card's border, dashed, how many lines are hidden in it (that line
// one of them); out of a card, a line of its own, centered. Too short
// (under 3 lines), as is
func torn(lines []string, above, below, width int) []string {
	if above == 0 && below == 0 || len(lines) < 3 {
		return lines
	}
	lines = append([]string{}, lines...) // (a tab's cached lines: kept)
	edge := func(l string, n int, up bool) string {
		arrow := map[bool]string{true: "↑", false: "↓"}[up]
		s := ansi.Strip(l)
		switch {
		case strings.HasPrefix(s, "╭") || up && !strings.HasPrefix(s, "╰") && inCard(l):
			return dashed("╭", "╮", hidden(arrow, n), width)
		case strings.HasPrefix(s, "╰") || !up && inCard(l):
			return dashed("╰", "╯", hidden(arrow, n), width)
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

// hidden: how many lines a window hides, which way: "↑ 3 lines"
func hidden(arrow string, n int) string {
	return dim.Render(arrow + " " + plural(n, "line"))
}

// dashed: a card's border, width wide, between left and right, dashed,
// label at its middle (too narrow for it: none)
func dashed(left, right, label string, width int) string {
	n := max(width-2, 0)
	if w(label)+4 > n {
		return cardLine.Render(left + strings.Repeat("┄", n) + right)
	}
	side := (n - w(label) - 2) / 2
	return cardLine.Render(left+strings.Repeat("┄", side)+" ") + label + cardLine.Render(" "+strings.Repeat("┄", n-side-w(label)-2)+right)
}

// headBottom: the head's bottom border (see paneHead): a rule, joined to
// the card under it, else closed
func headBottom(joined bool, width int) string {
	inner := strings.Repeat("─", max(width-2, 0))
	if joined {
		return cardLine.Render("├" + inner + "┤")
	}
	return cardLine.Render("╰" + inner + "╯")
}

// paneHead: what a detail pane shows, atop its content whatever the tab
// (see paneBody): its stage's glyph (what's expected of me: to start, to
// build, to iterate on, to review, to ship; see groupGlyphs) in a cell of
// its own, a rule parting it (see headSplit); then its id dimmed (a pull
// request's number, a ticket's, an issue's), its title strong, wrapped
// whole, who opened it after (by: "" none) dimmed, in parens. In a card,
// its bottom border left to paneBody
func paneHead(glyph, id, title, by, note string, width int) []string {
	return paneHeadBadge(glyph, id, title, by, note, nil, width)
}

// paneHeadBadge: paneHead, badges (styled) in cells of their own at its
// title's end, side by side, their edges down the title's lines (see
// cardCell); its title wrapped beside them, a line of their own under it
// instead, past a rule (its title the whole width)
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
		cell = "  " + cardLine.Render("│") + " " // (the glyph's cell, its rule; the glyph in it on the first line)
	}
	full := width - 4 - w(cell)
	room := full
	var badge, blank string // (on its first line; on the others, blank, their edges kept)
	for _, b := range badges {
		badge, blank = badge+cardCell+b, blank+cardCell+strings.Repeat(" ", w(b))
		room -= w(b) + 3 // (its cell's edge, a space each side)
	}
	wrapped := func(room int) []string {
		lines := strings.Split(ansi.Wrap(text, max(room, 1), ""), "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
		return lines
	}
	lines := wrapped(room)
	below := ""                        // (its badges' line, under its title)
	if badge != "" && len(lines) > 1 { // (wrapped beside them: under it, the title the whole width)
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
	sizes := -1 // (the rule over its badges' line, in the box)
	if below != "" {
		sizes = len(lines) + 1
		lines = append(lines, cardRule, cell+below)
	}
	// My note (see notes.go): a part of its own under it, a rule across
	// between them, as markdown, its glyph (dimmed) in the glyph's cell
	rule := -1 // (the rule's line, in the box: under its top border)
	noteW := width - 4 - w(cell)
	if glyph == "" { // (its glyph before it, the lines under it in as far)
		noteW -= 2
	}
	if body := noteLines(note, max(noteW, 1)); len(body) > 0 {
		rule = len(lines) + 1
		lines = append(lines, cardRule)
		for i, l := range body {
			switch {
			case i == 0 && glyph != "":
				l = dim.Render(gAnnotation+" ") + cell[2:] + l // (its second cell dimmed too: kitty draws it over both)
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

// noteLines: a note's lines, its markdown rendered width wide (blank:
// none)
func noteLines(note string, width int) []string {
	if strings.TrimSpace(note) == "" {
		return nil
	}
	return trimBlank(markdown(note, width, plain()))
}

// headSplit: the column of the rule parting a head's glyph from its title
// (its card's border, a cell of padding, the glyph, another)
const headSplit = 4

// joint: line (a card's border), its cell at col a joint instead (r):
// where a rule across meets one down. Not a border's line there (cut, or
// a label over it), as is
func joint(line string, col int, r string) string {
	if cells := []rune(ansi.Strip(line)); col >= len(cells) || !strings.ContainsRune("─┄", cells[col]) {
		return line
	}
	return ansi.Cut(line, 0, col) + cardLine.Render(r) + ansi.Cut(line, col+1, w(line))
}

// rowHead: paneHead of a row's pane (a pull request's child: its
// parent's), its stage's glyph first
func (m *model) rowHead(r *board.Row, width int) []string {
	note := m.noteOf(r)
	switch {
	case r.Issue != nil:
		return paneHead(groupGlyphs[sectionOf(r)], r.Issue.Short, r.Title, "", note, width)
	case r.Ticket != nil:
		return paneHead(groupGlyphs[sectionOf(r)], r.Ticket.ID, r.Title, r.Ticket.Creator, note, width)
	}
	r = detailRow(r)
	id := ""
	if r.Number != 0 {
		id = fmt.Sprintf("#%d", r.Number)
	}
	glyph := groupGlyphs[sectionOf(r)]
	if r.Group == board.Review { // (a review, in whichever section: the loupe)
		glyph = gLoupe
	}
	return paneHeadBadge(glyph, id, r.Title, r.Creator, note, m.diffSize(r), width)
}

// diffSize: how much r's code changes, told on its pane's head (see
// rowHead) as a file's head tells its own (see diffTabStops), whatever its
// tab: its diff's once fetched whole, a cell each, its code's, its specs'
// (see github.specs, after gSpecMode), its noise's (see noise.go, after
// gNoiseHidden), each left out at nothing, dimmed while its Code tab
// doesn't show it (specs: a line each but full screen, see focus.go;
// noise: hidden, h); a pull request's before (its
// diff cut short, or empty: all of it, as GitHub counts it, a cell). None:
// not known, not code (a ticket's, an issue's)
func (m *model) diffSize(r *board.Row) []string {
	p := detailRow(r)
	pr := p != nil && prRow(p)
	if !pr && (!workDiff(r) || r.Ticket != nil || r.Issue != nil) {
		return nil
	}
	counts := func(n [2]int) string {
		return green.Render(fmt.Sprintf("+%d", n[0])) + " " + red.Render(fmt.Sprintf("−%d", n[1]))
	}
	cell := func(glyph string, n [2]int, shown bool) string { // (not shown: dimmed whole)
		if !shown {
			return dim.Render(fmt.Sprintf("%s +%d −%d", glyph, n[0], n[1]))
		}
		return dim.Render(glyph+" ") + counts(n)
	}
	if d := m.diffs[diffKey(r)]; d != nil && !d.at.IsZero() && d.left == 0 && (len(d.files) > 0 || !pr) {
		view := m.codeView(r)
		noise, spec := view.noise, noiseMatcher(m.specs) // (local work's specs too: apart, though shown as code)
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
		inFull := view.specs == nil || view.focus // (else a line each)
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

// keyHints: keys, each plain, what it does dimmed, apart by a dot, as many
// as fit room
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

// updatedAgo: how long since the data was read, under a minute by steps
// (<5s, <1m: not a count each second), then as rows tell it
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

// The keys, by where they work (the help page, ?): a row each, broad to
// specific (anywhere, on a row, in the side pane, in a mode), its name
// atop; in a group, a key that opens a mode where it's pressed (a tab),
// the mode's keys only those within it
var keyRows = []struct {
	name   string
	groups []keyGroup
}{
	{"Anywhere", []keyGroup{
		{"General", [][2]string{{"I", "new agent"}, {"ç", "worktrees"}, {"r", "refresh"}, {"L", "MCP login"},
			{"ctrl+,", "settings"}, {"?", "help"}, {"esc", "clear filter"}, {"q/à", "quit"}}, nil},
		{"Move", [][2]string{{"j/k", "next / prev row"}, {"ctrl+d/u", "half page down / up"}, {"gg/G", "top / bottom"},
			{"zz", "center"}, {"þ/ß", "next / prev needing you"}, {"Þ/ẞ", "next / prev section"}, {"é", "filter"}}, nil},
		{"Views", [][2]string{{"space", "agents"}, {"$", "projects"}, {"u", "focus"},
			{"za", "show / hide done"}, {"gp", "pin projects"}}, nil},
	}},
	{"On a row", []keyGroup{
		{"Actions", [][2]string{{"t", "jump to agent"}, {"T", "open in nvim"}, {"o", "open in browser"}, {"yy", "copy link"},
			{"A", "my note"},
			{"f", "agent: fix, review, investigate, start"}, {"i", "prompt agent"}, {"x", "close agent / dismiss failed"}}, nil},
		{"GitHub", [][2]string{{"v", "verdict"}, {"a", "reviewers"}, {"s", "status"}, {"e", "acknowledge"},
			{"p", "agent: push, resolve"}, {"O", "merge queue in browser"}}, nil},
		{"Linear", [][2]string{{"e", "acknowledge"}, {"s", "status"}, {"p", "priority"},
			{"a", "assignee"}, {"l", "labels"}, {"P", "project"}}, nil},
		{"Sentry", [][2]string{{"s", "resolve / archive"}, {"a", "assignee"}}, nil},
	}},
	{"Side pane", []keyGroup{
		{"Pane", [][2]string{{"tab", "full screen / back"}, {"ctrl+(shift+)tab", "next / prev tab"},
			{"ctrl+n/p", "next / prev row"}, {"pgdn/pgup", "scroll down / up"}, {"home/end", "top / end"},
			{"ctrl+t", "pick a diff file"}}, nil},
		{"Full screen", [][2]string{{"j/k gg/G", "scroll"}, {"þ/ß", "next / prev hunk"}, {"ctrl+n/p", "next / prev file"},
			{"c", "Code: line mode"}, {"ctrl+k", "Code: spec / code"}}, nil},
		{"Tabs", [][2]string{{"c", "edit description"}, {"c", "comment mode"}, {"cc", "edit my latest"}, {"C", "new comment"},
			{"h", "show / hide noise"}, {"w", "mark viewed"}},
			[]string{"Overview", "Discussion", "", "", "Code", ""}},
	}},
	{"Modes", []keyGroup{
		{"Line mode", [][2]string{{"j/k", "next / prev line"}, {"h/l", "old / new side"}, {"þ/ß", "next / prev hunk"},
			{"v", "range"}, {"c", "comment (agent's work: note)"}, {"c/x", "on a comment: reply / resolve"},
			{"x", "on a note: drop"}, {"i", "send notes to agent"}, {"T", "nvim on this line"}, {"esc", "leave"}}, nil},
		{"Comment mode", [][2]string{{"j/k", "next / prev comment"}, {"J/K", "next / prev thread"},
			{"c", "reply / edit mine"}, {"C", "new comment"}, {"x", "resolve, hide / delete mine"},
			{"+", "react"}, {"y/o", "copy / open link"}, {"esc", "leave"}}, nil},
	}},
}

// keyGroup: its keys, what each does; tabs (when set), beside each key
// the tab it works in (blank: the one above's)
type keyGroup struct {
	name string
	keys [][2]string
	tabs []string
}

// agentWord: "agent", "agents" in a key's description (see helpDesc)
var agentWord = regexp.MustCompile(`\bagents?\b`)

// helpDesc: what a key does, dimmed, "agent" in it magenta (not dimmed:
// the agents' keys standing out among the others)
func helpDesc(s string) string {
	out, at := "", 0
	for _, m := range agentWord.FindAllStringIndex(s, -1) {
		out += dim.Render(s[at:m[0]]) + magenta.Render(s[m[0]:m[1]])
		at = m[1]
	}
	return out + dim.Render(s[at:])
}

// viewHelp: the keys, a line of groups for each of keyRows (in as many
// lines as it takes), its name beside them; in a group, the keys plain
// (the tabs they work in, if so, before them), what they do dimmed (see
// helpDesc)
func (m *model) viewHelp(h int) string {
	block := func(g keyGroup, airy bool) string {
		keyW, tabW := 0, 0
		for i, k := range g.keys {
			keyW = max(keyW, w(k[0]))
			if g.tabs != nil {
				tabW = max(tabW, w(g.tabs[i])+2)
			}
		}
		lines := []string{accent.Bold(true).Render(g.name)}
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
	// Side by side when they fit, else in lines of as many as do, within
	// margins of an eighth of the width each side (a centered page, not
	// one across a wide screen); higher than h so: across the width, the
	// margins dropped; still higher: no line under the groups' names
	// (higher yet: cut, see View)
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

// Column widths over the visible rows: the indicators, what's before the
// title (CI and review, or the project), the time
type columns struct{ ind, lead, time int }

// colsSettle: how long the list's columns stay as wide as they were, the
// rows needing less room (see settled)
const colsSettle = 30 * time.Second

// settled: the columns c measured, as wide as they were at least for a
// while (a reload, a clock's tick dropping a row's widest indicator, its
// time: every row shifting back and forth, else); wider at once, as wide
// as they were until colsSettle passed narrower. Anew in another view,
// another width
func (m *model) settled(c columns, width int) columns {
	k := &m.cols
	if k.mode != m.mode || k.width != width {
		*k = colsKept{c: c, mode: m.mode, width: width}
		return c
	}
	wide := columns{max(c.ind, k.c.ind), max(c.lead, k.c.lead), max(c.time, k.c.time)}
	switch {
	case wide == c: // (as wide as it needs: no room to give back)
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

// colsKept: the list's columns as drawn last (see settled): in view mode,
// width wide, narrower ones measured since (zero: none)
type colsKept struct {
	c        columns
	mode     mode
	width    int
	narrower time.Time
}

func (m *model) measure() columns {
	var c columns
	for _, r := range m.visible {
		c.ind = max(c.ind, w(indicators(r, false, m.eggFor(r), m.unseen(r), m.drafted(r), 0)))
		switch {
		case r.Number != 0 || r.Issue != nil || r.Ticket != nil:
			c.lead = max(c.lead, statusW)
		case !r.Child:
			c.lead = max(c.lead, w(r.Project))
		}
		c.time = max(c.time, w(when(r, m.now)))
	}
	if m.mode == agentsMode { // the lines of what agents are on, in line with them (see relatedLine)
		c.lead = max(c.lead, statusW)
	}
	return c
}

// statusW: a pull request's CI and review faces, a cell apart (where its
// row's project would be, see row); a Sentry issue's level and substatus
const statusW = 5

// Each glyph styled with the cell after it: kitty draws Nerd Font glyphs
// over two cells, each in its own style
func indicators(r *board.Row, fade bool, e egg, unseen, drafted bool, g glow) string {
	paint := func(s lipgloss.Style, t string) string {
		s = glowed(s, g)
		if fade {
			s = s.Faint(true)
		}
		return s.Render(t + " ")
	}
	var out []string
	if r.Auto {
		out = append(out, paint(dim, gAuto))
	}
	if r.QueuePos > 0 {
		out = append(out, paint(dim, fmt.Sprintf("%s %d", gQueuePos, r.QueuePos)))
	}
	if r.Drafts > 0 { // (mine to submit: lit)
		out = append(out, paint(accent, fmt.Sprintf("%s %d", gDraftComment, r.Drafts)))
	}
	if drafted { // its agent's prompt, kept (see inline.go)
		out = append(out, paint(accent, gDraftComment))
	}
	if r.Comments > 0 {
		out = append(out, paint(dim, fmt.Sprintf("%s %d", gComment, r.Comments)))
	}
	if r.Threads > 0 {
		out = append(out, paint(dim, fmt.Sprintf("%s %d", gThread, r.Threads)))
	}
	// A stacked pull request's place in its stack (1: on the base branch)
	if r.Stack != "" {
		out = append(out, paint(dim, gStack+" "+r.Stack))
	}
	if r.Ahead > 0 {
		out = append(out, paint(yellow, fmt.Sprintf("%s %d", gUnpushed, r.Ahead)))
	}
	if r.Changed > 0 {
		s := yellow
		if r.Tended {
			s = dim
		}
		out = append(out, paint(s, fmt.Sprintf("%s %d", gChangesLocal, r.Changed)))
	}
	// A ticket's labels' glyphs, those set (in the projects' view: all its
	// labels in the Ticket tab, as the stages' view's), then its assignee (in either view): me in the
	// accent (in the projects' view only: the stages' view's are mine),
	// someone else by their first name, no one: nothing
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
	// Its delegate, an agent (in either view): its glyph alone (its name in
	// the Ticket tab), in its session's color, as deck's own agents' faces
	if t := r.Ticket; t != nil && t.Delegate != "" {
		out = append(out, paint(sessionStyle(t.Session), gAppUser))
	}
	// A Sentry issue's events today, and the users it hit
	if is := r.Issue; is != nil {
		if is.Day > 0 {
			out = append(out, paint(dim, fmt.Sprintf("%s %d", gEvents, is.Day)))
		}
		if is.Users > 0 {
			out = append(out, paint(dim, fmt.Sprintf("%s %d", gUsers, is.Users)))
		}
	}
	// A Linear ticket's due date: red past it, yellow within two days
	if t := r.Ticket; t != nil && !t.Due.IsZero() {
		out = append(out, paint(dueStyle(t.Due, time.Now(), dim), gDue+" "+t.Due.Format("Jan 2")))
	}
	// A ticket's sub-issues: how many are done of all (mine open: its
	// Ticket tab tells)
	if t := r.Ticket; t != nil && t.Subs > 0 {
		s := dim
		if t.Done == t.Subs {
			s = green
		}
		out = append(out, paint(s, fmt.Sprintf("%s %d/%d", gProgress, t.Done, t.Subs)))
	}
	// A ticket shipped (its pull requests merged): to mark done, once
	// landed (one still deploying: dim, see Ticket.Landing); under a pull
	// request (deploying, say): its row tells
	if t := r.Ticket; t != nil && t.Shipped() && !(r.Child && r.Parent != nil && r.Parent.Number != 0) {
		out = append(out, paint(map[bool]lipgloss.Style{false: magenta, true: dim}[t.Landing], gMerged))
	}
	// The agent's face, by its state, last (one on its way: an egg; one not
	// started: a red one)
	switch f, ok := agentFaces[r.Agent]; {
	case ok:
		out = append(out, paint(f.style, f.glyph))
	case r.Agent != "":
		out = append(out, paint(dim, gAgentDone))
	case e == eggSpawning:
		out = append(out, paint(dim, gAgentSpawning))
	case e == eggFailed:
		out = append(out, paint(red, gAgentSpawning))
	}
	// Its activity new since I last looked (see seen.go), last of all
	if unseen {
		out = append(out, paint(accent, gUnseen))
	}
	return strings.Join(out, "")
}

func (m *model) row(r *board.Row, c columns, width int, selected bool) string {
	// The selection shows by its mark alone (see gutter). One blinking: all
	// of it but its mark glowing, each part in its own color (see glowed);
	// without the theme's colors, faded every other second (by the clock, see clockMsg). In the focus view
	// (by level, not stage), someone else's work (to review) faded too, mine
	// lit: told apart
	fade := r.Faded || r.Blink && !shippedGlows() && m.now.Unix()%2 == 1 || m.mode == nextMode && r.Group == board.Review ||
		m.held != nil && m.held.stray && m.underHeld(r) // (held where it no longer belongs, the rows under it too: see keepHeld)
	g := m.shippedGlow(r)
	paint := func(s lipgloss.Style, t string) string {
		s = glowed(s, g)
		if fade {
			s = s.Faint(true)
		}
		return s.Render(t)
	}
	// A face: its glyph, drawn over two cells (see indicators)
	face := func(name, tint string) string { return paintFace(paint, name, tint) }

	// Filled on the selected row, else empty: lit on rows needing me,
	// dimmed on the others; cyan on rows a reload just changed
	gutter := dim.Render(gCursorOff + " ")
	switch {
	case selected:
		gutter = accent.Render(gCursor + " ")
	case m.now.Before(m.flash[r.Key]):
		gutter = cyan.Render(gCursorOff + " ")
	case r.NeedsMe:
		gutter = gCursorOff + " "
	}

	// Its size (a pull request's), before its title
	size := ""
	if r.Sized {
		s := board.PrSize(r.Add, r.Del)
		st := sizeStyles[s]
		if r.PlainSize {
			st = plain()
		}
		size = paint(st, sizeGlyphs[s]+" ")
	}

	// A row under a pull request's (a checkout of it, an issue it links):
	// its mark first, in from it (in the agents' view, on its own: none,
	// as rows under nothing)
	link := ""
	if m.parentOf(r) != nil && !m.flat() {
		link = paint(dim, m.linkMark(r)) + " "
	}
	var num string
	switch {
	case m.syncing[syncKey(r)] > 0: // refreshed alone: the loading bar, over its faces
		num = pad(m.spin.View(), c.lead)
	case r.Issue != nil || r.Ticket != nil: // a Sentry issue's level and substatus, a ticket's state and priority
		num = pad(face(r.CI, "")+" "+face(r.Review, r.Tint), c.lead)
	case r.Child:
		num = strings.Repeat(" ", c.lead)
	case r.Number != 0:
		num = pad(face(ciFace(r, m.now), "")+" "+face(r.Review, r.Tint), c.lead)
	default:
		num = pad(paint(dim, r.Project), c.lead)
	}
	title := r.Title
	if r.Child && r.Issue == nil && r.Ticket == nil {
		title = r.Project + " — " + title
	}

	// The selection's mark, a linked row's, then a pull request's CI and
	// review (else its project)
	left := gutter + " " + link + num + " "
	// The indicators (auto-merge, queue, comments, threads, local work, the
	// agent) right-aligned, then the time, last: in a column of its own at
	// the far right
	since := when(r, m.now)
	if m.mode == nextMode { // how long it has waited, at its level
		since = board.Span(m.now.Sub(m.levelAt(r)), false, false)
	}
	right := "  " + padLeft(indicators(r, fade, m.eggFor(r), m.unseen(r), m.drafted(r), g), c.ind) + " " + padLeft(paint(dim, since), c.time)
	titleW := max(width-w(left)-w(right)-1, 8)
	// In its agent's color, as its face (an idle one's, dimmed: no color);
	// red, as its egg, for one not started
	ts := plain()
	if f, ok := agentFaces[r.Agent]; ok && r.Agent != "idle" {
		ts = f.style
	} else if m.eggFor(r) == eggFailed {
		ts = red
	}
	if r.Italic {
		ts = ts.Italic(true)
	}
	// The size, then my main checkout's pin before the title, a bot's
	// glyph (its pull request), the author after it, dimmed, as long as
	// some title shows
	pin := size
	if m.noteOf(r) != "" { // (my note on it, first: see notes.go)
		pin = paint(dim, gAnnotation+" ") + pin
	}
	if r.Main {
		pin += paint(dim, gMain+" ")
	}
	if r.Bot {
		pin += paint(dim, gAppUser+" ")
	}
	by := ""
	if r.Author != "" && titleW-w(pin)-w(r.Author)-3 >= 8 {
		by = " " + paint(dim, "("+r.Author+")")
	}
	room := titleW - w(pin) - w(by)
	title = slide(title, m.filterWords(), room) // (what the filter matched in sight, past the cut)
	line := left + pad(pin+paint(ts, cut(title, room))+by, titleW) + right
	if selected {
		line = shade(line, width, cursorRow)
	}
	return line
}

// cardBox: lines, a card width wide: in a rounded border (cardLine's
// color), a cell in from it each side; a cardRule line, a rule across it,
// joining its border
func cardBox(lines []string, width int) []string {
	inner := max(width-2, 1)
	var rules []int
	cells := map[int][]int{}             // (a line's cells: where their edges are, left to right, see cardCell)
	padded := make([]string, len(lines)) // (lines its caller's still, as given: see promptTail)
	for i, l := range lines {
		if l == cardRule {
			rules, l = append(rules, i), ""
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
			line := pad(cut(" "+parts[0], ats[0]-1), ats[0])
			for j, at := range ats {
				next := inner
				if j+1 < len(ats) {
					next = ats[j+1]
				}
				line += cardLine.Render("│") + pad(" "+parts[j+1], next-at-1)
			}
			padded[i] = line
			continue
		}
		padded[i] = pad(" "+l, inner)
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cardLine.GetForeground())
	out := strings.Split(box.Render(strings.Join(padded, "\n")), "\n")
	edge := func(left, join, right string, ats []int) string {
		b := []rune(strings.Repeat("─", inner))
		for _, at := range ats {
			if at >= 0 && at < inner {
				b[at] = []rune(join)[0]
			}
		}
		return cardLine.Render(left + string(b) + right)
	}
	for _, i := range rules {
		out[i+1] = cardLine.Render("├" + strings.Repeat("─", inner) + "┤") // (under its top border)
	}
	// A cell's edge joining the borders above and under it (the card's, a
	// rule's)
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

// cardCell: a card line's cell apart: what's after it, in a box of its own
// at the line's end, its edge joining the card's borders (see cardBox);
// a few on a line, a box each, side by side
const cardCell = "\x00cell"

// cardBoxIn: as cardBox, its border (its rules) in line's style, faint
// too if it is (lipgloss's borders: a color alone). Lines too long: cut
func cardBoxIn(lines []string, width int, line lipgloss.Style) []string {
	inner := max(width-2, 1)
	edge := strings.Repeat("─", inner)
	out := []string{line.Render("╭" + edge + "╮")}
	for _, l := range lines {
		if l == cardRule {
			out = append(out, line.Render("├"+edge+"┤"))
			continue
		}
		out = append(out, line.Render("│")+pad(cut(" "+l, inner), inner)+line.Render("│"))
	}
	return append(out, line.Render("╰"+edge+"╯"))
}

// cardRule: a line of a card drawn as a rule across it (see cardBox)
const cardRule = "\x00rule"

// dimmed: s faint throughout, its styled parts too (they reset it as
// they end: set again after each); no colors, as it is
func dimmed(s string) string {
	on := dim.Render(" ")
	i := strings.Index(on, " ")
	if i <= 0 {
		return s
	}
	set := on[:i]
	return set + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+set) + "\x1b[0m"
}

// shade: line, padded to width, on style's background throughout (its
// styled parts reset it as they end: set again after each)
func shade(line string, width int, style lipgloss.Style) string {
	on := style.Render(" ")
	i := strings.Index(on, " ")
	if i <= 0 { // no background (no theme, no colors)
		return line
	}
	set := on[:i]
	line = pad(line, width)
	return set + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+set) + "\x1b[0m"
}

// mode: a view of the rows, as the title names it (see viewTop)
type mode int

const (
	stagesMode   mode = iota // all rows, by stage
	agentsMode               // the agents', see model.mode
	projectsMode             // by Linear project
	nextMode                 // what needs me, by level (see board.Level), the most urgent first
)

// flat: whether the view lists rows on their own, not under the rows
// they're under (the agents', the next view)
func (m *model) flat() bool { return m.mode == agentsMode || m.mode == nextMode }

var modes = map[mode]struct{ name, glyph string }{
	stagesMode:   {"", gDeck},
	agentsMode:   {"agents", gAgents},
	projectsMode: {"projects", gProjects},
	nextMode:     {"focus", gNext},
}

// section: one of the list's, as its header shows it
type section struct{ key, glyph, name string }

// sectionKey: the section r shows in: its stage's (see sectionOf), in the
// projects' view its space's (see board.Space)
func (m *model) sectionKey(r *board.Row) string {
	if m.underHeld(r) { // (in the section it was in, see keepHeld)
		return m.held.sec
	}
	switch m.mode {
	case projectsMode:
		return r.Space
	case nextMode:
		return levelFaces[r.Level].word
	}
	return groupNames[sectionOf(r)]
}

// sections: the list's, in order: the stages', else the spaces (a project
// of mine, a team's board), as linear-projects lists them
func (m *model) sections() []section {
	var out []section
	if m.mode == projectsMode {
		for _, s := range m.status.Spaces {
			glyph := gProject
			if s.Team {
				glyph = gTeam
			}
			if s.Pinned { // (see linear.pinned, gp)
				glyph = gPinned
			}
			out = append(out, section{s.Key, glyph, s.Name})
		}
		return out
	}
	if m.mode == nextMode {
		for _, l := range board.Levels {
			f := levelFaces[l]
			out = append(out, section{f.word, "", strings.ToUpper(f.word[:1]) + f.word[1:]})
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

// sectionOf: the section r shows in, its group's: Sentry's issues and
// reviews in the inbox, with Plan's tickets; a review under way (an agent
// on it, my pending review holding drafts) on the bench, after my own
// work (see listRank). A child: its parent's
func sectionOf(r *board.Row) board.Group {
	if r.Child && r.Parent != nil {
		r = r.Parent
	}
	switch {
	case r.Group == board.Errors:
		return board.Plan
	case r.Group == board.Review && (r.Agent != "" || r.Drafts > 0):
		return board.Mine
	case r.Group == board.Review:
		return board.Plan
	}
	return r.Group
}

// listRank: where r goes in the list: by section (see sectionOf), then
// by kind: in the inbox Sentry's issues, tickets, then reviews; on the
// bench my work, then reviews
func listRank(r *board.Row) [2]int {
	g := r.Group
	if r.Child && r.Parent != nil {
		g = r.Parent.Group
	}
	kind := int(g)
	if g == board.Errors {
		kind = -1
	}
	return [2]int{int(sectionOf(r)), kind}
}

// agentStates: in the order the header counts them (see agentBreakdown),
// and the agents' view lists them in a section (see agentRank): what needs
// me first
var agentStates = []string{"attention", "done", "running", "monitoring", "idle"}

// agentRank: a state's place in agentStates (one unknown: last)
func agentRank(state string) int {
	for i, s := range agentStates {
		if s == state {
			return i
		}
	}
	return len(agentStates)
}

// related: in the agents' view, what r's agent works on, but r itself:
// the row r's a checkout of (a pull request, a ticket, an issue), else r;
// its pull request (the nearest above it, a sub-issue's parent ticket not
// followed: its own work; else the first listed of those its issue or
// ticket names); then the tickets and issues under either, sub-issues
// left out (the parent's, its own)
func (m *model) related(r *board.Row) []*board.Row {
	owner := r
	if r.Child && r.Parent != nil && r.Number == 0 && r.Issue == nil && r.Ticket == nil {
		owner = r.Parent
	}
	var pr *board.Row
	for p := owner; p != nil && pr == nil; p = p.Parent {
		if p.Number != 0 {
			pr = p
		}
		if p.Ticket != nil && p.Parent != nil && p.Parent.Ticket != nil {
			break
		}
	}
	if pr == nil {
		var refs []string
		if owner.Issue != nil {
			refs = owner.Issue.PRs
		}
		if owner.Ticket != nil {
			for ref := range owner.Ticket.PRs {
				refs = append(refs, ref)
			}
			sort.Strings(refs)
		}
		for _, ref := range refs {
			for _, x := range m.rows {
				if pr == nil && x.Key == "pr:"+ref {
					pr = x
				}
			}
		}
	}
	var out, tickets, issues []*board.Row
	for _, x := range []*board.Row{pr, owner} {
		if x != nil && x != r && (len(out) == 0 || out[0] != x) {
			out = append(out, x)
		}
	}
	for _, x := range m.rows {
		under := x.Parent != nil && (x.Parent == owner || x.Parent == pr)
		if x == r || x == owner || (x.Issue == nil && x.Ticket == nil) || !under || x.Parent.Ticket != nil {
			continue
		}
		if x.Ticket != nil {
			tickets = append(tickets, x)
		} else {
			issues = append(issues, x)
		}
	}
	return append(append(out, tickets...), issues...)
}

// ciFace: a pull request's CI face; failing, its checks not all done
// yet: blinking, the running one every other second (see FAILING)
func ciFace(r *board.Row, now time.Time) string {
	if r.CI == "FAILURE" && r.CIRunning && now.Unix()%2 == 1 {
		return "FAILING"
	}
	return r.CI
}

// linkMark: a linked row's mark, a tree's: in from the rows it's under
// (a rule down past those with a row under the same one still to come),
// then its tee, its corner when the last under its own
func (m *model) linkMark(r *board.Row) string {
	mark := gLinkLast
	if m.followed(r) {
		mark = gLinkTee
	}
	for p := m.parentOf(r); p != nil && m.parentOf(p) != nil; p = m.parentOf(p) {
		if m.followed(p) {
			mark = "│  " + mark
		} else {
			mark = "   " + mark
		}
	}
	return mark
}

// followed: whether another row under the one r is under shows after it
// (past those under r)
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
	parent := m.parentOf(r)
	for _, x := range m.visible[at+1:] {
		p := m.parentOf(x)
		if p == parent {
			return true
		}
		for ; p != nil && p != r; p = m.parentOf(p) {
		}
		if p == nil { // past r's tree, under none of it
			return false
		}
	}
	return false
}

// paintFace: face name's glyph, as paint paints it, in tint's style when
// one is given (see tints), else its own; two blanks: no such face
func paintFace(paint func(lipgloss.Style, string) string, name, tint string) string {
	f, ok := faces[name]
	if !ok {
		return "  "
	}
	s := f.style
	if t, ok := tints[tint]; ok {
		s = t
	}
	return paint(s, f.glyph+" ")
}

// relatedLine: a row related's (see related), as a child row, faded: its
// faces (a pull request's CI and review, an issue's level and substatus,
// a ticket's state and priority), its number or id, its title
func (m *model) relatedLine(r *board.Row, last bool, c columns, width int) string {
	paint := func(s lipgloss.Style, t string) string { return s.Faint(true).Render(t) }
	face := func(name, tint string) string { return paintFace(paint, name, tint) }
	id := r.Label()
	switch {
	case r.Issue != nil:
		id = r.Issue.Short
	case r.Ticket != nil:
		id = r.Ticket.ID
	}
	ci := r.CI
	if r.Number != 0 {
		ci = ciFace(r, m.now)
	}
	left := "  " + " " + paint(dim, map[bool]string{true: gLinkLast, false: gLinkTee}[last]) + " " + pad(face(ci, "")+" "+face(r.Review, r.Tint), c.lead) + " "
	return left + paint(dim, cut(id+"  "+r.Title, max(width-w(left)-1, 8)))
}

// closedTicket: whether r is a ticket done, canceled or a duplicate (done
// but talked about since, Talk: not, shown to answer)
func closedTicket(r *board.Row) bool {
	return r.Ticket != nil && r.Ticket.Closed() && r.Ticket.Talk == ""
}

// ticketOf: whether r is an open ticket of who's (as Linear tells its
// assignee: "me", a name)
func ticketOf(r *board.Row, who string) bool {
	return r.Ticket != nil && !r.Ticket.Closed() && r.Ticket.Assignee == who
}

// takenTicket: whether r is an open ticket someone else has (the projects'
// view: folded, as closed ones, see list)
func takenTicket(r *board.Row) bool {
	return r.Ticket != nil && !r.Ticket.Closed() && r.Ticket.Assignee != "" && r.Ticket.Assignee != "me"
}

func (m *model) viewList(width int) string {
	h := m.listHeight()
	c := m.settled(m.measure(), width)
	var lines []string
	cursorLine := 0
	// The cursor's row's top: its section's header's first line, the row
	// heading its section (see blockTop), else its own
	cursorTop, blockTop := 0, -1
	cursorEnd := -1 // its bottom, past its line: its section's done line (see below)
	m.rowLines = m.rowLines[:0]
	var headers []int      // the lines the sections' headers are on
	rowOf := map[int]int{} // the row each line of a row's is of (see clicked)
	// The rows' lines, drawn once in sight alone (a row's: the frame's
	// most work, some hundreds listed, a few dozen shown)
	drawn := map[int]func() string{}
	// The sections holding rows (empty ones hidden): their header across
	// the list, then their rows (the visible ones come grouped, see
	// refilter). With none at all: why
	for _, sec := range m.sections() {
		// n: its rows; counted, the open ones (a closed ticket shown faded
		// isn't)
		n, open := 0, 0
		for _, r := range m.visible {
			if m.sectionKey(r) == sec.key && (m.flat() || m.parentOf(r) == nil) {
				n++
				if !closedTicket(r) {
					open++
				}
			}
		}
		done, taken := m.hiddenDone[sec.key], m.hiddenTaken[sec.key]                         // (its closed tickets hidden, others': said so, under its rows)
		if n == 0 && done+taken == 0 && (m.mode != projectsMode || m.filter.Value() != "") { // (a space: shown empty too, unfiltered)
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		// On a band with rounded ends: its glyph and name, then its count
		// (a glyph, see countGlyph) at the far right, each glyph with the
		// cell kitty draws it over
		// (its name cut to fit: wrapped, the header would take two lines)
		count := countGlyph(open) + " "
		name := sec.name
		if sec.glyph != "" { // (the next view's levels: none)
			name = sec.glyph + " " + name
		}
		name = cut(name, max(width-2-w(count)-1, 1))
		gap := strings.Repeat(" ", max(width-2-w(name)-w(count), 1))
		title := band.Bold(true).Render(name + gap + count)
		blockTop = len(lines)
		headers = append(headers, len(lines))
		lines = append(lines, banded(title))
		lines = append(lines, "") // room under it
		if n == 0 {
			lines = append(lines, dim.Render("  Nothing open"))
		}
		for i, r := range m.visible {
			if m.sectionKey(r) != sec.key {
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
			if m.mode == agentsMode { // what its agent's on, under it
				rels := m.related(r)
				for k, rel := range rels {
					drawn[len(lines)] = func() string { return m.lit(m.relatedLine(rel, k == len(rels)-1, c, width), false) }
					lines = append(lines, "")
					rowOf[len(lines)-1] = i
				}
				if i == m.cursor {
					cursorLine = len(lines) - 1 // in sight with them
				}
			}
		}
		if done+taken > 0 {
			if cursorLine == len(lines)-1 { // (the cursor on its last row: in sight with it)
				cursorEnd = len(lines)
			}
			var told []string
			if done > 0 {
				told = append(told, fmt.Sprintf("%d done", done))
			}
			if taken > 0 {
				told = append(told, fmt.Sprintf("%d taken", taken))
			}
			lines = append(lines, dim.Render("  "+strings.Join(told, " · ")+" · za: show"))
			rowOf[len(lines)-1] = doneLine
		}
	}
	switch {
	case len(m.visible) > 0:
	case m.filter.Value() != "":
		lines = append(lines, empty(gNoMatch, "Nothing matches “"+m.filter.Value()+"”", "esc clears the filter", width, h)...)
	case m.mode == agentsMode:
		lines = append(lines, empty(gNoAgent, "No agent at work", "", width, h)...)
	case m.mode == nextMode:
		lines = append(lines, empty(gNothing, "Nothing needs you", "", width, h)...)
	case m.mode == projectsMode && len(m.status.Spaces) > 0: // (drawn empty)
	case m.mode == projectsMode:
		lines = append(lines, empty(gNoProject, "No project under way", "", width, h)...)
	default:
		lines = append(lines, empty(gNothing, "All clear", "", width, h)...)
	}
	// The selected row as it was drawn last, still: on the same line
	// (rows come and gone around it, the list scrolled under it, as far
	// as its ends allow). Else, kept in sight, with its section's header
	// when it heads one, else two lines above it
	key := ""
	if r := m.selected(); r != nil {
		key = r.Key
	}
	// The next header a line or two down: the list snapped up to it,
	// rather than its section's last row on top, headless (see
	// stickyHeader), past the end if need be
	snap := func() {
		for _, l := range headers {
			if l > m.offset && l <= m.offset+2 && l <= cursorLine {
				m.offset = l
			}
		}
	}
	if key != "" && key == m.pin.key && m.pin.line < h {
		want := cursorLine - m.pin.line
		m.offset = max(min(want, len(lines)-h), 0)
		if want > m.offset { // (held back by the end: snapped again, as when it got there, else each redraw undoes it)
			snap()
		}
	} else {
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
	// A long section scrolled past its header: the header pinned on top
	sticky := stickyHeader(headers, m.offset, h)
	stuck := ""
	if sticky >= 0 {
		stuck = lines[sticky]
	}
	lines = lines[m.offset:min(m.offset+h, len(lines))]
	for i := range lines {
		if draw := drawn[m.offset+i]; draw != nil {
			lines[i] = draw()
		}
	}
	if sticky >= 0 {
		lines[0] = stuck
	}
	// The rows on screen, by line (see click; doneLine: a section's closed
	// tickets hidden), but under a header pinned
	m.shownRows = make([]int, len(lines))
	for i := range lines {
		m.shownRows[i] = -1
		if r, ok := rowOf[m.offset+i]; ok && (i > 0 || sticky < 0) {
			m.shownRows[i] = r
		}
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	clip := lipgloss.NewStyle().MaxWidth(width)
	for i := range lines {
		lines[i] = pad(clip.Render(lines[i]), width)
	}
	return strings.Join(lines, "\n")
}

// doneLine: in shownRows, a section's line saying its closed tickets
// hidden (a click: shown, as h)
const doneLine = -2

// stickyHeader: the line of the header to pin over the list's top, its
// section scrolled past it (-1: none): the last one above offset, while
// a line of its section shows under it (the next header two lines down:
// over its last row, the gap's blank under it, none does)
// (and none in a list too short to spare its top line: the cursor, kept
// two lines under it, see viewList)
func stickyHeader(headers []int, offset, h int) int {
	if h < 3 {
		return -1
	}
	sticky := -1
	for _, l := range headers {
		switch {
		case l < offset:
			sticky = l
		case l <= offset+2: // its section all scrolled by
			return -1
		default:
			return sticky
		}
	}
	return sticky
}

// empty: a view's empty state, its glyph over its text, a hint under them
// (how out of it, "": none), centered both ways in width × h
func empty(glyph, text, hint string, width, h int) []string {
	center := func(s string) string {
		return strings.Repeat(" ", max((width-w(s))/2, 0)) + s
	}
	out := []string{center(accent.Render(glyph + " ")), "", center(dim.Render(text))}
	top := make([]string, max((h-len(out))/2, 0)) // (the hint under, not counted: empty states side by side alike)
	if hint != "" {
		out = append(out, center(dim.Faint(true).Render(hint)))
	}
	return append(top, out...)
}

// emptyCard: a tab's empty state: its glyph and text, dim, centered in a
// card of a line, where its content's cards would be (a prompt's card
// under it, the Agent tab's, lined up as under them)
func emptyCard(glyph, text string, width int) []string {
	s := dim.Render(glyph + "  " + text)
	return cardBox([]string{strings.Repeat(" ", max((width-4-w(s))/2, 0)) + s}, width)
}

func (m *model) viewDetail(width int) string {
	m.tabSpots = m.tabSpots[:0]
	m.paneStops, m.paneFoot = nil, nil // (the tab drawn's, see tabStops, focusOn)
	h := m.listHeight()
	inner := width - 1 - detailInset
	r := m.selected()
	// Its tabs on the first section header's row; no rule parting it
	// from the list (its cards do)
	box := lipgloss.NewStyle().Padding(0, 1).Width(width).Height(h)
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
	fetched := d != nil && (d.static || !d.at.IsZero() && d.err == "" || d.Checks != nil)

	// Its tabs, in the order its task wants (see tabOrder)
	tab := m.shownTab()
	var tabs []string
	var ids []int
	for _, i := range m.tabOrder(r) {
		name := tabNames[i]
		// Its count: the checks failing (else all those that ran), the threads
		// unresolved
		count := ""
		switch i {
		case tabDiff: // its files
			count = m.diffCount(r)
		case tabPending:
			count = m.pendingCount(r)
		}
		if fetched {
			switch i {
			case tabMain:
				count = fmt.Sprintf(" %d", checksCount(d.Checks))
			case tabDiscussion:
				count = fmt.Sprintf(" %d", unresolved(d.Threads))
				if n := drafts(d.Threads); n > 0 { // (my drafts: the tab marked, their count after)
					name, count = gDraftComment+" "+name, count+fmt.Sprintf(" (%d)", n)
				}
			}
		}
		tabs = append(tabs, tabPill(name+count, i == tab))
		ids = append(ids, i)
	}
	tabs = m.tabBar(tabs, ids, tab, inner)

	var content []string
	switch {
	case tab < 0: // (no tab at all: as a view's empty state, centered)
		content = empty(gNoPR, "No pull request", "", inner, h)
	case tab == tabAgent:
		content = m.agentContent(r, inner)
	case tab == tabDiff: // (fetched apart from the details, see difftab.go)
		content = m.diffContent(r, inner)
	case tab == tabPending: // (as the Code tab, see pending.go)
		content = m.pendingContent(r, inner)
	case !fetched && d != nil && d.err != "":
		content = underCard(wrap(d.err, inner-4, red), inner)
	case !fetched:
		content = underCard([]string{m.spin.View() + " " + blue.Render("fetching it from GitHub")}, inner)
	case tab == tabMain:
		content = m.tabLines(r.Key, tab, inner, func() []string { return overviewTab(d, inner) })
	case tab == tabDiscussion:
		content = m.tabStops(r.Key, tab, inner, func() ([]string, []stop) { return discussionStops(d, inner, m.now, m.lookSince, m.talkOpen()) })
	}
	join := tab == tabMain // (its card: see paneBody)
	return box.Render(m.paneBody(tabs, m.rowHead(r, inner), join, content, tab == tabAgent, tab == tabDiff || tab == tabPending, inner, h))
}

// overviewTab: a pull request's Overview tab, a card (joined to the
// pane's head, see paneBody), as a ticket's (see ticketTab): its reviews
// and checks (see checksParts; short, passing: see checksPart), its
// description under them (see descriptionLines), each part under a rule
func overviewTab(d *detail, width int) []string {
	inner := max(width-4, 1) // (see cardBox)
	parts := checksParts(d, inner)
	if right := (inner - 3) / 2; right >= columnMin && reviewsPart(d, 1) != nil { // (right: the narrower)
		// Wide: its reviews and its checks side by side, a column each
		left := inner - 3 - right
		var checks []string
		for i, p := range checksParts(d, right)[1:] { // (its reviews first: see checksParts)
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

// columnMin: how wide a column of the Overview tab's at least, its
// reviews' and its checks' side by side (see overviewTab): a reviewer's
// name, its state, whether on an older commit; narrower, one under the
// other
const columnMin = 56

// sideBySide: left and right side by side in a card (see cardBox), as wide as
// told (the edge between them a cell's, see cardCell), the shorter's
// bottom blank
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

// descriptionLines: a pull request's description, as markdown (its
// images shown, see picLines), else so; inner wide, its thematic breaks
// rules across its card, no blank line around them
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
	if len(card) > 0 && card[0] == cardRule { // (its part's own rule above it)
		card = card[1:]
	}
	return card
}

// tabKey: what a tab's lines are built from: what came since (see gen),
// its row, which tab, how wide, the minute (its "3m ago"s)
type tabKey struct {
	gen, tab, width int
	row             string
	minute          int64
	open            string // what comment mode's cursor unfolds (see talkOpen)
	full            bool   // full screen (a diff's: a file at a time, see focus.go)
}

// tabLines: a detail tab's lines (build), as built last while nothing but
// the clock and the spinner came since (each second, each spinner frame:
// its cards, its markdown, built again otherwise); a minute old at most,
// its "ago"s
func (m *model) tabLines(row string, tab, width int, build func() []string) []string {
	lines, _ := m.tabBuilt(row, tab, width, func() ([]string, []stop) { return build(), nil })
	return lines
}

// tabBuilt: as tabLines, the tab's stops kept with its lines (see stop)
func (m *model) tabBuilt(row string, tab, width int, build func() ([]string, []stop)) ([]string, []stop) {
	k := tabKey{m.gen, tab, width, row, m.now.Unix() / 60, m.talkOpen(), m.full()}
	if m.tabCache.lines == nil || m.tabCache.key != k {
		m.tabCache.key, m.tabCache.marks = k, diffMarks{} // (a diff's: see diffBuilt)
		m.tabCache.lines, m.tabCache.stops = build()
	}
	return m.tabCache.lines, m.tabCache.stops
}

func wrap(s string, width int, style lipgloss.Style) []string {
	return strings.Split(style.Width(max(width, 1)).Render(s), "\n")
}

// checksCount: the checks failing (its merge group's too), else those
// cancelled, else all those of the pull request that ran (skipped ones and
// those left out of the CI aside)
func checksCount(checks []check) int {
	failing, cancelled, ran := 0, 0, 0
	for _, c := range checks {
		if c.Ignored || c.State == "SKIPPED" {
			continue
		}
		if !c.Queue {
			ran++
		}
		switch c.State {
		case "FAILURE":
			failing++
		case "CANCELLED":
			cancelled++
		}
	}
	if failing > 0 {
		return failing
	}
	if cancelled > 0 {
		return cancelled
	}
	return ran
}

// unresolved: the threads unresolved, but my drafts (see drafts)
func unresolved(threads []thread) int {
	n := 0
	for _, t := range threads {
		if !t.Resolved && !t.Draft {
			n++
		}
	}
	return n
}

// drafts: the comments in my pending review, the threads it starts and the
// replies to others'
func drafts(threads []thread) int {
	n := 0
	for _, t := range threads {
		n += boolInt(t.Draft)
		for _, c := range t.Comments {
			n += boolInt(c.Draft)
		}
	}
	return n
}

// The order checks show in: failing first, then running, then cancelled
// (another run, a failure elsewhere, the merge queue's entry gone: none
// of their own), then passing (those left out of the CI after the others
// of their state); skipped ones counted, at the end
var checkOrder = map[string]int{"FAILURE": 0, "PENDING": 1, "CANCELLED": 2, "SUCCESS": 3}

// reviewsPart: a pull request's reviews, inner wide: its approvals (those
// required), each reviewer's; none: nil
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

// checksParts: a pull request's reviews (see reviewsPart), then its merge
// group's checks (in the merge queue), then its own, each a part of its
// card (see overviewTab), inner wide (see checksPart)
func checksParts(d *detail, inner int) [][]string {
	var queue, own []check
	skipped := 0
	for _, c := range d.Checks {
		switch {
		case c.State == "SKIPPED":
			skipped++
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
	// The skipped told by the pull request's checks' title
	title := "Checks"
	if len(queue) > 0 {
		part(checksPart(bold.Render("In the merge queue"), queue, 0, inner)...)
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

// checksPart: checks under their title (head), their bar, each on a line
// (see checkLines); none failing nor running, their bar alone, how many
// passed (and were skipped) by their title; those not counted (see
// check.Ignored) deciding nothing
func checksPart(head string, checks []check, skipped, inner int) []string {
	settled := !slices.ContainsFunc(checks, func(c check) bool { return !c.Ignored && (c.State == "FAILURE" || c.State == "PENDING") })
	var shown []check // (settled: those cancelled, those not counted failing or running, alone)
	for _, c := range checks {
		if !settled || c.State != "SUCCESS" {
			shown = append(shown, c)
		}
	}
	var counts []string
	if passed := len(checks) - len(shown); passed > 0 {
		counts = append(counts, fmt.Sprintf("%d passed", passed))
	}
	if skipped > 0 {
		counts = append(counts, fmt.Sprintf("%d skipped", skipped))
	}
	if len(counts) > 0 {
		head += " " + dim.Render(strings.Join(counts, ", "))
	}
	return append([]string{head, checksBar(checks, skipped, inner)}, checkLines(shown, inner)...)
}

// checksBar: checks (and skipped ones), as GitHub's merge box shows them: a
// bar width wide, a stretch for each state in its order (passing, skipped,
// cancelled, running, failing), as long as its share of them (a cell at least), apart
// by a gap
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

// barSeg: a stretch of a bar: how much of it, its color
type barSeg struct {
	n     int
	style lipgloss.Style
}

// stretchBar: segs over a bar width wide, each as long as its share (a cell
// at least, the cells left to the largest remainders), a gap between them
// (none, too narrow)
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
	for used < room { // the cells left: the largest remainders first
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
	for i := range cells { // a cell at least, taken from the longest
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

// approvalLines: the approvals given out of those required, as GitHub's
// merge box tells them: how many still required, a bar of one segment each;
// owners: the code owners' still missing, a segment each (never given)
func approvalLines(given, required, owners, width int) []string {
	given = min(given, required) // (more than required: all given, owners aside)
	left := required - given + owners
	note := green.Render("all given")
	if left > 0 {
		note = dim.Render(fmt.Sprintf("%d still required", left))
	}
	segs := make([]barSeg, required+owners) // one an approval, equal (see stretchBar)
	for i := range segs {
		segs[i] = barSeg{1, dim}
		if i < given {
			segs[i].style = green
		}
	}
	return []string{bold.Render("Approvals") + " " + note, stretchBar(segs, width)}
}

// reviewFaces: a reviewer's state, as reviewLines shows it
var reviewFaces = map[string]face{
	"REQUESTED":         {gReviewRequired, yellow, "requested"},
	"APPROVED":          faces["APPROVED"],
	"CHANGES_REQUESTED": faces["CHANGES_REQUESTED"],
	"COMMENTED":         {gComment, dim, "commented"},
	"DISMISSED":         {gComment, dim, "dismissed"},
}

// reviewLines: the reviewers (see reviewers), a team's members under it,
// linked to it: their state (a code owner's glyph its shield, see
// gCodeOwner), what qualifies it (a code owner, an older commit's, asked
// again)
func reviewLines(rs []reviewer, width int) []string {
	var out []string
	var line func(r reviewer, lead string)
	line = func(r reviewer, lead string) {
		f, ok := reviewFaces[r.State]
		if !ok {
			f = face{gReviewRequired, dim, strings.ToLower(r.State)}
		}
		if r.CodeOwner { // (its own glyph, its state's color)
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
		for i, m := range r.Members { // linked as the list's children (see gLinkTee)
			line(m, dim.Render(map[bool]string{true: gLinkLast, false: gLinkTee}[i == len(r.Members)-1]+" "))
		}
	}
	for _, r := range rs {
		line(r, "")
	}
	return out
}

// checkLines: checks, in order (see checkOrder), with their logs' excerpts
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
		out = append(out, f.style.Render(f.glyph+" ")+" "+
			pad(style.Render(cut(name, max(width-w(took)-4, 1))), width-w(took)-3)+took)
		// Its log's excerpt (see checklog.go), wrapped, behind a bar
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
