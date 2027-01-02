package main

import (
	"cmp"
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) barModeOf() theme.Mode {
	switch {
	case m.chord != "":
		return theme.ModeCommand
	case m.filtering || m.typingSearch() || m.picker != nil || m.ask != nil || m.newticket != nil:
		return theme.ModeInsert
	case m.lineOn() && m.lines.anchor >= 0: // a range: visual, as vim's v
		return theme.ModeVisual
	case m.talkOn(), m.lineOn(): // a cursor on a comment, on a line
		return theme.ModeLines
	}
	return theme.ModeNormal
}

var modeGlyphs = map[theme.Mode]string{theme.ModeNormal: glyphs.ModeNormal, theme.ModeInsert: glyphs.ModeInsert, theme.ModeVisual: glyphs.ModeVisual, theme.ModeCommand: glyphs.ModeCommand, theme.ModeLines: glyphs.ModeLines}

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
		parts = append(parts, glyphs.Repo+" "+cmp.Or(shorts[repo], repo))
	}
	if slot := worktreeSlot(dir); slot != "" {
		parts = append(parts, glyphs.Worktree+" "+slot)
	}
	if branch != "" { // named for a ticket: up to it
		if t := board.BranchTicket(branch); t != branch {
			branch = t
		} else if b := []rune(branch); len(b) > 12 {
			branch = string(b[:12]) + "…"
		}
		parts = append(parts, glyphs.Branch+" "+branch)
	}
	return strings.Join(parts, " "+glyphs.SepThin+" ")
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
		k := glyphs.OfFile(m.focusSpans[m.focusAt].Path)
		return k.Glyph + " " + k.Filetype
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
		return glyphs.Worktree + " checkout"
	case r.Stage == board.StAgent:
		return gAgents + " agent"
	case r.Number > 0:
		return glyphs.GitHub + " github"
	}
	return glyphs.Local + " branch"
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
	return glyphs.Updated + " " + age, false
}

// the filter and search, kept here unless being typed
func (m *model) barStrip(room int, after bool) string {
	kept, slant := "", " "+theme.Dim.Render(glyphs.SepThin)
	if m.filter.Value() != "" && !m.filtering {
		kept = ui.KeptPill(glyphs.Filter, m.filter.Value())
	}
	if pill := m.searchPill(); pill != "" && !m.search.Typing {
		if kept != "" {
			kept += slant
		}
		kept += pill
	}
	if kept != "" && after {
		kept = slant + kept
	}
	if kept != "" {
		if told := m.barTold(room - ui.Width(kept) - ui.Width(slant)); told != "" {
			return kept + slant + told
		}
		return kept
	}
	if after {
		if told := m.barTold(room - ui.Width(slant)); told != "" {
			return slant + told
		}
		return ""
	}
	return m.barTold(room)
}

// the filter's or search's box while typed; nil: neither.
func (m *model) typedIn() []string {
	glyph, in, count := glyphs.Filter, m.filter, ""
	switch {
	case m.search.Typing:
		glyph, in, count = m.search.Glyph(), m.search.Input, m.searchCount()
	case !m.filtering:
		return nil
	}
	return ui.TypedBox(glyph, in, count, !m.search.Typing, m.width)
}

// typedUp: how far up the window the boxes typed in are: a fraction of its
// height.
const typedUp = 0.15

func (m *model) typedRows() (from, to int) {
	to = m.height - int(math.Round(typedUp*float64(m.height)))
	from = max(to-3, 0)
	return from, from + 3
}

func (m *model) overTyped(frame string) (over string, typing bool) {
	box := m.typedIn()
	if box == nil {
		return frame, false
	}
	top, _ := m.typedRows()
	return ui.Overlay(frame, box, max((m.width-ui.Width(box[0]))/2, 0), top), true
}

func (m *model) barTold(room int) string {
	switch {
	case m.note != "" && time.Now().Before(m.noteUntil) && m.chord == "":
		style := theme.Cyan
		if m.noteFailed {
			style = theme.Red
		}
		return " " + style.Render(ui.Cut(m.note, max(room-2, 1)))
	case m.answer != nil:
		return " " + ui.KeyHints(m.answerKeys(), max(room-2, 1))
	case m.newticket != nil:
		return " " + ui.KeyHints(m.newTicketKeys(), max(room-2, 1))
	case m.poolDoing != "" && m.pool == nil: // a worktrees' action, the view closed
		return " " + theme.Accent.Render(ui.Cut(m.poolDoing+"…", max(room-2, 1)))
	}
	return ""
}

// stripLeast: room kept for the row's uncommitted lines, told before the
// others.
const stripLeast = 12

func (m *model) viewBottom() string {
	t := theme.Bar
	mode := m.barModeOf()
	ink, dark, midInk, mid := t.Ink, t.Dark, t.Ink, t.Mid
	if c, ok := t.Modes[mode]; ok {
		dark, midInk, mid = c[0], t.ModeInk, c[1]
	}
	glyph := modeGlyphs[mode]
	if m.lineOn() { // who c writes to
		to := glyphs.GitHub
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
			glyph += " " + ui.Plural(n, "note")
		}
	}
	left := []ui.Block{{Text: " " + glyph + " ", Fg: ink, Bg: dark}} // a cell more on each side, as nvim's
	if row := barRow(m.selected(), m.shortNames); row != "" {
		left = append(left, ui.Block{Text: row, Fg: midInk, Bg: mid})
	}
	status, failed := m.barStatus()
	var right []ui.Block
	switch {
	case failed: // red, in the strip: told, not a block
	case !m.refreshing && m.now.Sub(m.loadedAt) > staleAfter: // not loaded for long: told
		right = append(right, ui.Block{Text: status, Fg: t.Ink, Bg: t.Stale})
	default:
		right = append(right, ui.Block{Text: status, Fg: midInk, Bg: mid})
	}
	if kind := m.barKind(); kind != "" {
		right = append(right, ui.Block{Text: kind, Fg: ink, Bg: dark})
	}
	mark, serious := m.incidentMark()
	incident := t.Stale
	if serious {
		incident = t.Fail
	}
	// Too narrow (a strip of 12 cells at least): duty goes first, then an
	// incident, a failing service, the row's block, then where the data stands.
	l, r := ui.DrawBlocks(left, right)
	duty := ui.Block{Text: m.dutyMark(), Fg: midInk, Bg: mid}
	failing := ui.Block{Text: m.failingMark(), Fg: t.Ink, Bg: t.Stale}
	trouble := ui.Block{Text: mark, Fg: midInk, Bg: mid, Lead: gIncident, LeadFg: theme.Legible(incident, midInk, mid)} // its glyph alone colored: seen, not shouting
	for _, marks := range [][3]ui.Block{{failing, trouble, duty}, {failing, trouble}, {failing}} {
		with := marks[0].Before(marks[1].Before(marks[2].Before(right)))
		if dl, dr := ui.DrawBlocks(left, with); ui.Width(dl)+ui.Width(dr)+12 <= m.width {
			l, r, right = dl, dr, with
			break
		}
	}
	if ui.Width(l)+ui.Width(r)+12 > m.width && len(left) > 1 {
		left = left[:1]
		l, r = ui.DrawBlocks(left, right)
	}
	if ui.Width(l)+ui.Width(r)+12 > m.width && len(right) > 0 {
		right = right[1:]
		l, r = ui.DrawBlocks(left, right)
	}
	room := max(m.width-ui.Width(l)-ui.Width(r), 0)
	told := ""
	if d := m.dirtyMark(); d != "" && ui.Width(d)+1+stripLeast <= room {
		told = " " + d
	}
	if j := m.jobsMark(); j != "" && ui.Width(told)+ui.Width(j)+1+stripLeast <= room {
		if told != "" {
			told += " " + theme.Dim.Render(glyphs.SepThin)
		}
		told += " " + j
	}
	if failed {
		if told != "" {
			told += " " + theme.Dim.Render(glyphs.SepThin)
		}
		told += " " + theme.Tones(t.Fail, "").Render(ui.Cut(status, max(room-ui.Width(told)-2, 1)))
	}
	told += ui.Cut(m.barStrip(room-ui.Width(told), told != ""), room-ui.Width(told))
	if on := m.runsOn(); on != "" && ui.Width(told)+ui.Width(on)+3 <= room {
		told = ui.Pad(told, room-ui.Width(on)-1) + on
	}
	strip := ui.Shade(ui.Pad(told, room), room, theme.Tones(t.StripInk, t.Strip))
	return lipgloss.NewStyle().MaxWidth(m.width).Render(l + strip + r)
}
