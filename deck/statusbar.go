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

// fg, bg: "": none.
type barBlock struct{ text, fg, bg string }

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

func (m *model) barModeOf() barMode {
	switch {
	case m.chord != "":
		return modeCommand
	case m.filtering || m.typingSearch() || m.picker != nil || m.ask != nil:
		return modeInsert
	case m.lineOn() && m.lines.anchor >= 0: // a range: visual, as vim's v
		return modeVisual
	case m.talkOn(), m.lineOn(): // a cursor on a comment, on a line
		return modeLines
	}
	return modeNormal
}

var modeGlyphs = map[barMode]string{modeNormal: gModeNormal, modeInsert: gModeInsert, modeVisual: gModeVisual, modeCommand: gModeCommand, modeLines: gModeLines}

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
	if branch != "" { // named for a ticket: up to it
		if t := board.BranchTicket(branch); t != branch {
			branch = t
		} else if b := []rune(branch); len(b) > 12 {
			branch = string(b[:12]) + "…"
		}
		parts = append(parts, gBranch+" "+branch)
	}
	return strings.Join(parts, " "+sepThin+" ")
}

// worktreeSlot: the slot of an agent worktree dir; "": any other checkout.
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
		return cmp.Or(faces[board.TicketFace(r.Ticket)].glyph, gTicketTodo) + " linear" // its status's glyph
	case r.Head != nil:
		return gProject + " linear"
	case r.Child && !r.Backup && !prRow(r):
		return gWorktree + " checkout"
	case r.Stage == board.StAgent:
		return gAgents + " agent"
	case r.Number > 0:
		return gGitHub + " github"
	}
	return gLocal + " branch"
}

const staleAfter = 5 * time.Minute

const failShown = 8 * time.Second

// failure: the trackers' last refresh failure, as told; "": none.
func failure(st board.Status) string {
	switch {
	case st.Unwatched != "":
		return "GitHub: " + st.Unwatched
	case st.Failed != "":
		return st.Failed + " failed"
	case st.Agents != "":
		return "Agents: " + st.Agents
	case st.Stale != "": // why, as the tracker told it: what to do, if anything
		return "GitHub: " + st.Stale
	case st.SentryStale != "":
		return "Sentry: " + st.SentryStale
	case st.LinearStale != "":
		return "Linear: " + st.LinearStale
	case st.LinearOut != "": // its way out: L
		return "Linear: " + signedOutWhy(st.LinearOut) + " · L MCP login"
	}
	return ""
}

// failed: the failure, red in the strip, for failShown after it came; not
// for good.
func (m *model) barStatus() (text string, failed bool) {
	age := updatedAgo(m.now.Sub(m.loadedAt))
	switch {
	case m.refreshing:
		return ansi.Strip(m.spin.View()) + age, false
	case m.now.Before(m.failUntil):
		if f := failure(m.status); f != "" {
			return f, true
		}
	}
	return gUpdated + " " + age, false
}

// the filter and search, kept here unless being typed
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
	if kept != "" {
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

// the filter's or search's box while typed; nil: neither.
func (m *model) typedBox() []string {
	glyph, in, count := gFilter, m.filter, ""
	switch {
	case m.search.typing:
		glyph, in, count = m.search.glyph(), m.search.input, m.search.count(red, m.searchPartial())
	case !m.filtering:
		return nil
	}
	inner := max(min(typedWide, m.width-8), 1)
	bar := fg(barTones.ink).Background(lipgloss.Color(barTones.dark))
	lead := promptLead(glyph)
	typed := typedTerms
	if m.search.typing {
		typed = typedIn
	}
	line := lead + typed(in.Value(), in.Position(), max(inner-w(lead)-w(count)-2, 1))
	line += strings.Repeat(" ", max(inner+1-w(line)-w(count), 0)) + count
	blank := shade(strings.Repeat(" ", inner+2), inner+2, bar)
	return []string{blank, shade(pad(line, inner+2), inner+2, bar), blank}
}

// typedUp: how far up the window the boxes typed in are: a fraction of its
// height.
const typedUp = 0.15

// typedWide: how wide they are: a bit more than the narrowest picker.
const typedWide = 58

func (m *model) typedRows() (from, to int) {
	to = m.height - int(math.Round(typedUp*float64(m.height)))
	from = max(to-3, 0)
	return from, from + 3
}

func (m *model) overTyped(frame string) (over string, typing bool) {
	box := m.typedBox()
	if box == nil {
		return frame, false
	}
	top, _ := m.typedRows()
	return overlay(frame, box, max((m.width-w(box[0]))/2, 0), top), true
}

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
	case m.poolDoing != "" && m.pool == nil: // a worktrees' action, the view closed
		return " " + accent.Render(cut(m.poolDoing+"…", max(room-2, 1)))
	}
	return ""
}

// stripLeast: room kept for the row's uncommitted lines, told before the
// others.
const stripLeast = 12

func (m *model) viewBottom() string {
	t := barTones
	mode := m.barModeOf()
	ink, dark, midInk, mid := t.ink, t.dark, t.ink, t.mid
	if c, ok := t.modes[mode]; ok {
		dark, midInk, mid = c[0], t.modeInk, c[1]
	}
	glyph := modeGlyphs[mode]
	if m.lineOn() { // who c writes to
		to := gGitHub
		if m.lines.agent {
			to = gAgents
		}
		glyph += " " + to
	}
	if m.chord != "" {
		glyph += " " + m.chord
	}
	if r := m.selected(); r != nil && m.detailShown() && m.notesHere(r, m.shownTab()) { // notes for its agent waiting
		if n := m.unsentNotes(r); n > 0 {
			glyph += " " + plural(n, "note")
		}
	}
	left := []barBlock{{" " + glyph + " ", ink, dark}} // a cell more on each side, as nvim's
	if row := barRow(m.selected(), m.shortNames); row != "" {
		left = append(left, barBlock{row, midInk, mid})
	}
	status, failed := m.barStatus()
	var right []barBlock
	switch {
	case failed: // red, in the strip: told, not a block
	case !m.refreshing && m.now.Sub(m.loadedAt) > staleAfter: // not loaded for long: told
		right = append(right, barBlock{status, t.ink, t.stale})
	default:
		right = append(right, barBlock{status, midInk, mid})
	}
	if kind := m.barKind(); kind != "" {
		right = append(right, barBlock{kind, ink, dark})
	}
	mark, serious := m.incidentMark()
	incident := t.stale
	if serious {
		incident = t.fail
	}
	incident = legible(incident, midInk, mid)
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
			text := " " + b.text + " "
			r += barStyle(b.bg, prev).Render(sepLeft)
			if rest, ok := strings.CutPrefix(text, " "+gIncident+" "); ok { // its glyph alone colored: seen, not shouting
				r += barStyle(incident, b.bg).Render(" " + gIncident + " ")
				text = rest
			}
			r += barStyle(b.fg, b.bg).Render(text)
			prev = b.bg
		}
		return l, r
	}
	// before: b, in one block with the next one when of its color
	before := func(b barBlock, right []barBlock) []barBlock {
		if b.text == "" {
			return right
		}
		if len(right) > 0 && right[0].bg == b.bg {
			return append([]barBlock{{b.text + " " + sepThinRight + " " + right[0].text, b.fg, b.bg}}, right[1:]...)
		}
		return append([]barBlock{b}, right...)
	}
	// Too narrow (a strip of 12 cells at least): duty goes first, then an
	// incident, a failing service, the row's block, then where the data stands.
	l, r := draw(left, right)
	duty := barBlock{m.dutyMark(), midInk, mid}
	failing := barBlock{m.failingMark(), t.ink, t.stale}
	for _, marks := range [][3]barBlock{{failing, {mark, midInk, mid}, duty}, {failing, {mark, midInk, mid}}, {failing}} {
		with := before(marks[0], before(marks[1], before(marks[2], right)))
		if dl, dr := draw(left, with); w(dl)+w(dr)+12 <= m.width {
			l, r, right = dl, dr, with
			break
		}
	}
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
	if failed {
		if told != "" {
			told += " " + dim.Render(sepThin)
		}
		told += " " + barStyle(t.fail, "").Render(cut(status, max(room-w(told)-2, 1)))
	}
	told += cut(m.barStrip(room-w(told), told != ""), room-w(told))
	if on := m.runsOn(); on != "" && w(told)+w(on)+3 <= room {
		told = pad(told, room-w(on)-1) + on
	}
	strip := shade(pad(told, room), room, barStyle(t.stripInk, t.strip))
	return lipgloss.NewStyle().MaxWidth(m.width).Render(l + strip + r)
}
