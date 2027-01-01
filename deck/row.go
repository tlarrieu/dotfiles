package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var sizeStyles = map[string]lipgloss.Style{"XS": theme.Green.Faint(true), "S": theme.Green, "M": theme.Yellow, "L": theme.Red, "XL": theme.Red.Bold(true)}

var tints = map[string]lipgloss.Style{"yellow": theme.Yellow, "red": theme.Red}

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
		c.ind = max(c.ind, ui.Width(m.baseMark(r))+ui.Width(m.marks(r, false, plainly, 0)))
		if !faced(r) && !r.Child {
			c.lead = max(c.lead, ui.Width(m.projectMark(r)))
		}
		c.time = max(c.time, ui.Width(m.timeOf(r)))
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
func (m *model) marks(r *board.Row, fade bool, pulse func(lipgloss.Style) lipgloss.Style, g theme.Glow) string {
	r = ownRow(r)
	loader := ""
	if m.pushing(r) {
		loader = m.spin.View()
	}
	out := indicators(m.withSubagents(m.withNewsCounts(r)), fade, m.eggFor(r), m.newMark(r), m.drafted(r), m.suspendedOn(r) != nil, loader, pulse, g)
	out = m.verifyMark(r, pulse) + out
	if put := m.putMark(r); put != "" {
		return theme.Glowed(theme.Dim, g).Render(put+" ") + out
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
		return glyphs.Archive
	}
	return glyphs.Snooze + " " + board.Span(e.Until.Sub(m.now), false, true)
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
func indicators(r *board.Row, fade bool, e egg, unseen string, drafted, nvim bool, pushing string, pulse func(lipgloss.Style) lipgloss.Style, g theme.Glow) string {
	paint := func(s lipgloss.Style, t string) string {
		s = theme.Glowed(s, g)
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
		out = append(out, paint(theme.Dim, glyphs.Auto))
	}
	count(theme.Dim, glyphs.QueuePos, r.QueuePos)
	if r.Mention != "" {
		out = append(out, paint(map[bool]lipgloss.Style{true: theme.Accent, false: theme.Dim}[r.Asks()], glyphs.Mention))
	}
	count(theme.Accent, glyphs.DraftComment, r.Drafts)
	if drafted {
		out = append(out, paint(theme.Accent, gPromptUnsent))
	}
	count(theme.Dim, glyphs.Comment, r.Comments)
	count(theme.Dim, glyphs.Thread, r.Threads)
	// A stacked pull request's place in its stack (1: on the base branch)
	if r.Stack != "" {
		out = append(out, paint(theme.Dim, glyphs.Stack+" "+r.Stack))
	}
	if r.Redone { // to delete, not to push
		out = append(out, paint(theme.Yellow, gLeftover))
	} else if pushing != "" {
		out = append(out, pushing+paint(theme.Blue, itoa(r.Pushing)))
	} else {
		count(theme.Yellow, glyphs.Unpushed, r.Ahead)
	}
	if r.Changed > 0 {
		for _, c := range changeMarks(shortCount, r.Changed, r.Lines.Added, r.Lines.Changed, r.Lines.Removed) {
			out = append(out, paint(c.style.Faint(r.Tended || r.Session != ""), c.text))
		}
	}
	if nvim {
		out = append(out, paint(theme.Green, glyphs.Nvim))
	}
	// Labels' glyphs, projects' view only. Then its assignee: me in the
	// accent (stages' view: none), someone else by first name.
	if len(r.Glyphs) > 0 && r.Group == board.Projects {
		out = append(out, paint(theme.Dim, strings.Join(r.Glyphs, " ")))
	}
	if t := r.Ticket; t != nil && t.Assignee != "" && (t.Assignee != "me" || r.Group == board.Projects) {
		if t.Assignee == "me" {
			out = append(out, paint(theme.Accent, glyphs.Assignee+" me"))
		} else {
			out = append(out, paint(theme.Dim, glyphs.Assignee+" "+strings.Fields(t.Assignee)[0]))
		}
	}
	if is := r.Issue; is != nil {
		count(theme.Dim, gEvents, is.Day)
		count(theme.Dim, gUsers, is.Users)
	}
	// A Linear ticket's due date: red past it, yellow within two days
	if t := r.Ticket; t != nil && !t.Due.IsZero() {
		out = append(out, paint(dueStyle(t.Due, time.Now(), theme.Dim), glyphs.Due+" "+t.Due.Format("Jan 2")))
	}
	if t := r.Ticket; t != nil && t.Subs > 0 {
		s := theme.Dim
		if t.Done == t.Subs {
			s = theme.Green
		}
		out = append(out, paint(s, fmt.Sprintf("%s %d/%d", gProgress, t.Done, t.Subs)))
	}
	// A ticket shipped (its pull requests merged): to mark done, once
	// landed; still deploying: dim. Under a pull request, its row tells.
	if t := r.Ticket; t != nil && t.Shipped() && !(r.Child && r.Parent != nil && r.Parent.Number != 0) {
		out = append(out, paint(map[bool]lipgloss.Style{false: theme.Magenta, true: theme.Dim}[t.Landing], glyphs.Merged))
	}
	if r.Subagents > 0 { // lit on a faded row too, as its agent's face
		out = append(out, pulse(theme.Blue).Render(gSubagents+" "+itoa(r.Subagents)+" "))
	}
	// The agent's face, by its state, last: an egg on its way; a red one not
	// started.
	switch f, ok := agentFace(r); {
	case ok && agentWorks(r): // lit on a faded row too
		out = append(out, pulse(f.style).Render(f.glyph+" "))
	case ok:
		out = append(out, paint(f.style, f.glyph))
	case r.Agent != "":
		out = append(out, paint(theme.Dim, gAgentDone))
	case e == eggSpawning:
		out = append(out, paint(theme.Dim, gAgentSpawning))
	case e == eggFailed:
		out = append(out, paint(theme.Red, gAgentSpawning))
	}
	if unseen != "" {
		out = append(out, paint(theme.Accent, unseen))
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
		return glyphs.Stack + " " + r.On.Label() + " "
	}
	return glyphs.Stack + " "
}

func (m *model) row(r *board.Row, c columns, width int, selected bool) string {
	// The selection shows by its mark alone. A blinking row glows, all but
	// its mark, with the theme's colors; without them, it fades every other
	// second. In the focus view, others' work to review fades too, mine lit.
	fade := r.Faded || r.Blink && !theme.Glows() && m.now.Unix()%2 == 1 || m.mode == nextMode && r.Group == board.Review ||
		m.mode != archiveMode && m.mode != projectsMode && m.put(r) || // for a row under it
		m.held != nil && m.held.stray && m.underHeld(r) // held where it no longer belongs, the rows under it too.
	g := m.shippedGlow(r)
	paint := func(s lipgloss.Style, t string) string {
		s = theme.Glowed(s, g)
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
		dot = ui.PillInk().Render(dot)
	case m.now.Before(m.flash[r.Key]):
		dot = theme.Cyan.Render(dot)
	case !r.NeedsMe:
		dot = theme.CardLine.Render(dot)
	}
	if branch != "" { // as faint on a faded row: a line runs through several
		branch = theme.CardLine.Render(branch)
	}

	size := ""
	if r.Sized {
		s := board.PrSize(r.Add, r.Del)
		st := sizeStyles[s]
		if r.PlainSize {
			st = theme.Plain()
		}
		size = paint(st, glyphs.Sizes[s]+" ")
	}

	var num string
	switch {
	case m.syncing[syncKey(r)] > 0 && !m.pushing(r): // refreshed alone
		num = ui.Pad(m.spin.View(), c.lead)
	case r.Issue != nil:
		f, ok := issueFace(r)
		num = ui.Pad(paintFace(paint, f, ok), c.lead)
	case r.Ticket != nil:
		num = ui.Pad(named(r.CI), c.lead)
	case r.Child && !prRow(r):
		num = strings.Repeat(" ", c.lead)
	case r.Number != 0:
		f, ok := prFace(r)
		lit := paint
		if checksRunning(r) { // on a faded row too, where a faint blue reads as grey
			lit = func(s lipgloss.Style, t string) string { return m.pulsing(s).Render(t) }
		}
		num = ui.Pad(paintFace(lit, f, ok), c.lead)
	default:
		num = ui.Pad(paint(theme.Dim, m.projectMark(r)), c.lead)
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
		pin = paint(theme.Dim, gAnnotation+" ") + pin
	}
	if r.Main {
		pin += paint(theme.Dim, glyphs.Main+" ")
	}
	if r.Bot {
		pin += paint(theme.Dim, gAppUser+" ")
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
		waited = theme.Dim
	}
	since = paint(waited, since)
	if r.Leaving > 0 { // lit on its faded row while it runs
		since = theme.Yellow.Render(gLeaving + " " + timeLeft(r.Leaving))
		if m.cursorOn(r) {
			since = theme.Dim.Render(gPaused + " " + timeLeft(r.Leaving))
		}
	}
	right := "  " + ui.PadLeft(paint(theme.Dim, m.baseMark(r))+m.marks(r, fade, m.pulsing, g), c.ind) + " " + ui.PadLeft(since, c.time)
	titleW := max(width-ui.Width(left)-ui.Width(right)-1, 8)
	// In its agent's color, as its face: an idle one's dimmed, one not
	// started red as its egg.
	ts := theme.Plain()
	own := ownRow(r)
	if f, ok := agentFace(own); ok && own.Agent != "idle" {
		ts = f.style
	} else if m.eggFor(own) == eggFailed {
		ts = theme.Red
	}
	if r.Italic {
		ts = ts.Italic(true)
	}
	by := ""
	if r.Author != "" && titleW-ui.Width(pin)-ui.Width(r.Author)-3 >= 8 {
		by = " " + paint(theme.Dim, "("+r.Author+")")
	}
	room := titleW - ui.Width(pin) - ui.Width(by)
	title = ui.Slide(title, m.filterWords(), room)
	line := left + ui.Pad(pin+paint(ts, ui.Cut(title, room))+by, titleW) + right
	if selected {
		line = ui.Shade(line, width, theme.CursorRow)
	}
	return line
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
