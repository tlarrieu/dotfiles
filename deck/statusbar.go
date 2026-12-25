package main

import (
	"cmp"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// The bottom line, as my nvim's statusline is (lualine, see
// config/nvim/lua/plug/statusline.lua): at its left a dark block, what
// keys do now (its mode, see barModeOf: the chord begun told in it), then
// a mid one, the selected row's repository and branch (a ticket's id, a
// Sentry issue's); at its right a mid block, where the data stands
// (gUpdated, how long ago; stale: yellow; a failure: red, first in the strip), then a dark one, what's
// shown (see barKind). Between them a strip, the row's uncommitted lines (see
// dirty.go), then the filter, the search, kept
// (typed: in a box over deck, see typedBox), then what an action just told, else a request's card's keys;
// at its right, room left, what the row's agent runs on (see runsOn).
// Blocks apart by powerline's slants, their colors by mode as nvim's (see
// barColors). Too narrow: the row's block goes first, then where the data
// stands

// barBlock: a block of the bottom line, its text, its colors ("": none)
type barBlock struct{ text, fg, bg string }

// barStyle: fg on bg, either "" none
func barStyle(fg, bg string) lipgloss.Style {
	s := lipgloss.NewStyle()
	if fg != "" {
		s = s.Foreground(lipgloss.Color(fg))
	}
	if bg != "" {
		s = s.Background(lipgloss.Color(bg))
	}
	return s
}

// barModeOf: what keys do now: a chord's second (command), typing
// (insert: the filter, the search, a picker's, a prompt's), comment mode's (visual),
// line mode's (select, see lines.go),
// else as ever (normal)
func (m *model) barModeOf() barMode {
	switch {
	case m.chord != "":
		return modeCommand
	case m.filtering || m.typingSearch() || m.picker != nil || m.ask != nil:
		return modeInsert
	case m.lineOn() && m.lines.anchor >= 0: // (a range: visual, as vim's v)
		return modeVisual
	case m.talkOn(), m.lineOn(): // (a cursor on a comment, on a line)
		return modeLines
	}
	return modeNormal
}

// modeGlyphs: each mode's glyph, as nvim's statusline has them
var modeGlyphs = map[barMode]string{modeNormal: gModeNormal, modeInsert: gModeInsert, modeVisual: gModeVisual, modeCommand: gModeCommand, modeLines: gModeLines}

// barRow: the selected row's block's text: its repository (its short
// name, if shorts has one), its agent worktree's slot, its branch (named
// for a ticket: up to it, "tl/taxco-576"; else 12 characters at most), a slant
// apart; a ticket's id, a Sentry issue's ("": none)
func barRow(r *board.Row, shorts map[string]string) string {
	switch {
	case r == nil:
		return ""
	case r.Issue != nil:
		return r.Issue.Short
	case r.Ticket != nil:
		return r.Ticket.ID
	}
	repo, branch, dir := r.Repo, r.Branch, r.Dir
	if p := detailRow(r); p != nil {
		repo, branch, dir = cmp.Or(repo, p.Repo), cmp.Or(branch, p.Branch), cmp.Or(dir, p.Dir)
	}
	repo = repo[strings.LastIndex(repo, "/")+1:]
	if repo == "" && r.Dir != "" {
		repo = filepath.Base(r.Dir)
	}
	var parts []string
	if repo != "" {
		parts = append(parts, gRepo+" "+cmp.Or(shorts[repo], repo))
	}
	if slot := worktreeSlot(dir); slot != "" {
		parts = append(parts, gWorktree+" "+slot)
	}
	if branch != "" { // (named for a ticket: up to it, see board.BranchTicket)
		if t := board.BranchTicket(branch); t != branch {
			branch = t
		} else if b := []rune(branch); len(b) > 12 {
			branch = string(b[:12]) + "…"
		}
		parts = append(parts, gBranch+" "+branch)
	}
	return strings.Join(parts, " "+sepThin+" ")
}

// worktreeSlot: the slot of the agent worktree dir is (see agent-worktree:
// <repo>-agents/<repo>-<slot>), "" for any other checkout
func worktreeSlot(dir string) string {
	parent := filepath.Base(filepath.Dir(dir))
	repo, ok := strings.CutSuffix(parent, "-agents")
	if !ok {
		return ""
	}
	slot, ok := strings.CutPrefix(filepath.Base(dir), repo+"-")
	if _, err := strconv.Atoi(slot); !ok || err != nil {
		return ""
	}
	return slot
}

// barKind: the dark block's text, as nvim's filetype: full screen on a
// diff's tab, a file shown, its glyph and filetype; else the selected
// row's kind, its glyph (a ticket's: its status's) and word ("": no row)
func (m *model) barKind() string {
	if m.focused() && m.focusAt >= 0 && m.focusAt < len(m.focusSpans) {
		k := fileKindOf(m.focusSpans[m.focusAt].path)
		return k.glyph + " " + k.filetype
	}
	r := m.selected()
	switch {
	case r == nil:
		return ""
	case r.Issue != nil:
		return gLevel + " sentry"
	case r.Ticket != nil:
		return cmp.Or(faces[board.TicketFace(r.Ticket)].glyph, gTicketTodo) + " linear" // (its status's glyph)
	case r.Child:
		return gWorktree + " checkout"
	case r.Stage == board.StAgent:
		return gAgents + " agent"
	case r.Number > 0:
		return gGitHub + " github"
	}
	return gLocal + " branch"
}

// staleAfter: how old the data gets before its block turns yellow
const staleAfter = 5 * time.Minute

// failShown: how long a failure stays told, as it comes (or changes)
const failShown = 8 * time.Second

// failure: what the trackers' last refresh failed at, as told ("": none)
func failure(st board.Status) string {
	switch {
	case st.Unwatched != "":
		return "GitHub: " + st.Unwatched
	case st.Failed != "":
		return st.Failed + " failed"
	case st.Agents != "":
		return "Agents: " + st.Agents
	case st.Stale != "": // (why, as the tracker told it: what to do, if anything)
		return "GitHub: " + st.Stale
	case st.SentryStale != "":
		return "Sentry: " + st.SentryStale
	case st.LinearStale != "":
		return "Linear: " + st.LinearStale
	case st.LinearOut != "": // (its way out: L, see signin.go)
		return "Linear: " + signedOutWhy(st.LinearOut) + " · L MCP login"
	}
	return ""
}

// barStatus: where the data stands, its block's text; failed: what
// failed told (red, in the strip), for failShown after it came (see
// setRows), not for good
func (m *model) barStatus() (text string, failed bool) {
	ago := gUpdated + " " + updatedAgo(m.now.Sub(m.loadedAt))
	switch {
	case m.refreshing: // (a loading bar: refreshing, as it is; as wide as when it was)
		return wideBar(ansi.Strip(m.spin.View()), ansi.StringWidth(ago)), false
	case m.now.Before(m.failUntil):
		if f := failure(m.status); f != "" {
			return f, true
		}
	}
	return ago, false
}

// barStrip: the strip's text: the filter, the search, kept (typed: in a
// box, see typedBox), what else is told after them,
// a slant before each (after: something's told in the strip already):
// the note an action just told (not while typing, a chord begun), else a
// request's card's keys (see answerKeys), else a worktrees' action
// running, its view closed
func (m *model) barStrip(room int, after bool) string {
	kept, slant := "", " "+dim.Render(sepThin)
	if m.filter.Value() != "" && !m.filtering {
		kept = keptPill(gFilter, m.filter.Value())
	}
	if pill := m.searchPill(); pill != "" && !m.search.typing {
		if kept != "" {
			kept += slant
		}
		kept += pill
	}
	if kept != "" && after {
		kept = slant + kept
	}
	if kept != "" { // (what's told after them, room left, a slant between)
		if told := m.barTold(room - w(kept) - w(slant)); told != "" {
			return kept + slant + told
		}
		return kept
	}
	if after {
		if told := m.barTold(room - w(slant)); told != "" {
			return slant + told
		}
		return ""
	}
	return m.barTold(room)
}

// typedBox: the filter's box, the search's, as it's typed: drawn over deck,
// as a file picker's filter (see viewPicker): a dark block three lines high,
// its glyph, what's typed, the search's matches counted at its right; nil:
// neither
func (m *model) typedBox() []string {
	glyph, in, count := gFilter, m.filter, ""
	switch {
	case m.search.typing:
		glyph, in, count = m.search.glyph(), m.search.input, m.search.count(red, m.searchPartial())
	case !m.filtering:
		return nil
	}
	inner := max(min(typedWide, m.width-8), 1)
	bar := lipgloss.NewStyle().Foreground(lipgloss.Color(barTones.ink)).Background(lipgloss.Color(barTones.dark))
	lead := " " + glyph + "  "
	line := lead + typedIn(in.Value(), in.Position(), max(inner-w(lead)-w(count)-2, 1))
	line += strings.Repeat(" ", max(inner+1-w(line)-w(count), 0)) + count
	blank := shade(strings.Repeat(" ", inner+2), inner+2, bar)
	return []string{blank, shade(pad(line, inner+2), inner+2, bar), blank}
}

// typedUp: how far up the window the boxes typed in are, what's under them:
// of its height
const typedUp = 0.15

// typedWide: how wide they are, but a cell each side (a bit more than the
// narrowest picker)
const typedWide = 58

// typedRows: the frame's rows they take (from, past the last)
func (m *model) typedRows() (from, to int) {
	to = m.height - int(math.Round(typedUp*float64(m.height)))
	from = max(to-3, 0)
	return from, from + 3
}

// barTold: what's told in the strip, but for the filter, the search
func (m *model) barTold(room int) string {
	switch {
	case m.note != "" && time.Now().Before(m.noteUntil) && m.chord == "":
		style := cyan
		if m.noteFailed {
			style = red
		}
		return " " + style.Render(cut(m.note, max(room-2, 1)))
	case m.answer != nil:
		return " " + keyHints(m.answerKeys(), max(room-2, 1))
	case m.poolDoing != "" && m.pool == nil: // (a worktrees' action, the view closed: see poolDoing)
		return " " + accent.Render(cut(m.poolDoing+"…", max(room-2, 1)))
	}
	return ""
}

// stripLeast: the room left the strip's others for the row's uncommitted
// lines to be told before them
const stripLeast = 12

func (m *model) viewBottom() string {
	t := barTones
	mode := m.barModeOf()
	ink, dark, midInk, mid := t.ink, t.dark, t.ink, t.mid
	if c, ok := t.modes[mode]; ok {
		dark, midInk, mid = c[0], t.modeInk, c[1]
	}
	glyph := modeGlyphs[mode]
	if m.chord != "" {
		glyph += " " + m.chord
	}
	if r := m.selected(); r != nil && m.detailShown() && m.notesHere(r, m.shownTab()) { // (notes for its agent waiting, see worknotes.go)
		if n := m.unsentNotes(r); n > 0 {
			glyph += " " + plural(n, "note")
		}
	}
	left := []barBlock{{" " + glyph + " ", ink, dark}} // (a cell more on each side, as nvim's)
	if row := barRow(m.selected(), m.shortNames); row != "" {
		left = append(left, barBlock{row, midInk, mid})
	}
	status, failed := m.barStatus()
	var right []barBlock
	switch {
	case failed: // (red, in the strip: told, not a block, see failure below)
	case !m.refreshing && m.now.Sub(m.loadedAt) > staleAfter: // (not loaded for long: told)
		right = append(right, barBlock{status, t.ink, t.stale})
	default:
		right = append(right, barBlock{status, midInk, mid})
	}
	if kind := m.barKind(); kind != "" {
		right = append(right, barBlock{kind, ink, dark})
	}
	draw := func(left, right []barBlock) (l, r string) {
		for i, b := range left {
			next := t.strip
			if i+1 < len(left) {
				next = left[i+1].bg
			}
			l += barStyle(b.fg, b.bg).Render(" "+b.text+" ") + barStyle(b.bg, next).Render(sepRight)
		}
		prev := t.strip
		for _, b := range right {
			r += barStyle(b.bg, prev).Render(sepLeft) + barStyle(b.fg, b.bg).Render(" "+b.text+" ")
			prev = b.bg
		}
		return l, r
	}
	// Too narrow (a strip of 12 cells at least): the row's block goes, then
	// where the data stands
	l, r := draw(left, right)
	if w(l)+w(r)+12 > m.width && len(left) > 1 {
		left = left[:1]
		l, r = draw(left, right)
	}
	if w(l)+w(r)+12 > m.width && len(right) > 0 {
		right = right[1:]
		l, r = draw(left, right)
	}
	room := max(m.width-w(l)-w(r), 0)
	told := ""
	if d := m.dirtyMark(); d != "" && w(d)+1+stripLeast <= room {
		told = " " + d
	}
	if j := m.jobsMark(); j != "" && w(told)+w(j)+1+stripLeast <= room {
		if told != "" {
			told += " " + dim.Render(sepThin)
		}
		told += " " + j
	}
	if failed { // (first in the strip, what's left told after it; the row's agent's at its end, by its block)
		if told != "" {
			told += " " + dim.Render(sepThin)
		}
		told += " " + barStyle(t.fail, "").Render(cut(status, max(room-w(told)-2, 1)))
	}
	told += cut(m.barStrip(room-w(told), told != ""), room-w(told))
	if on := m.runsOn(); on != "" && w(told)+w(on)+3 <= room { // (what's told there first)
		told = pad(told, room-w(on)-1) + on
	}
	strip := shade(pad(told, room), room, barStyle(t.stripInk, t.strip))
	return lipgloss.NewStyle().MaxWidth(m.width).Render(l + strip + r)
}
