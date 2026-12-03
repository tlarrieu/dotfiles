package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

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

func cut(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if w(s) <= width {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && w(string(r))+1 > width {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func plain() lipgloss.Style { return lipgloss.NewStyle() }

// The time column: since when, or time left to merge
func when(r *board.Row, now time.Time) string {
	switch {
	case r.ETA > 0:
		return board.Span(r.ETA, false, true)
	case !r.Since.IsZero():
		return board.Span(now.Sub(r.Since), r.Seconds, false)
	}
	return ""
}

// Faded: needs nothing from me
func faded(r *board.Row) bool { return r.Faded }

// The list's room: the hints, a blank line, then the list, then the status
func (m *model) listHeight() int { return max(m.height-3, 1) }

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	listW, detailW := m.width, 0
	if m.detailOpen {
		if m.width >= 120 {
			listW = m.width * 52 / 100
			detailW = m.width - listW
		} else {
			listW, detailW = 0, m.width
		}
	}
	var body string
	switch {
	case m.confirm != nil:
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, m.viewConfirm(m.width))
	case m.ask != nil:
		body = lipgloss.Place(m.width, m.listHeight(), lipgloss.Center, lipgloss.Center, m.viewAsk(m.width))
	case detailW == 0:
		body = m.viewList(listW)
	case listW == 0:
		body = m.viewDetail(detailW)
	default:
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.viewList(listW), m.viewDetail(detailW))
	}
	// The hints (and the filter, notes) on top, the status at the bottom
	return lipgloss.JoinVertical(lipgloss.Left, m.viewHints(), "", body, m.viewStatus())
}

func (m *model) viewStatus() string {
	var prs, agents, todo int
	for _, r := range m.rows {
		if r.Number != 0 && !r.Child {
			prs++
		}
		if r.Agent != "" {
			agents++
		}
		if r.NeedsMe {
			todo++
		}
	}
	// Filtering: the line is the input, as in vim; once done, the filter
	// stays in sight, after the name
	if m.filtering {
		return pad(" "+m.filter.View(), m.width)
	}
	left := accent.Bold(true).Render(" deck")
	if v := m.filter.Value(); v != "" {
		left += "  " + accent.Render("/"+v)
	}
	left += dim.Render("  ·  ") +
		fmt.Sprintf("%d pull requests  %d agents  ", prs, agents) + yellow.Render(fmt.Sprintf("%d need you", todo))
	var right string
	switch {
	case m.working != "":
		right = m.spin.View() + " " + blue.Render(m.working+"…")
	case m.refreshing:
		right = m.spin.View() + " " + blue.Render("refreshing from GitHub")
	case m.status.Unwatched != "":
		right = red.Render("GitHub not watched: " + m.status.Unwatched)
	case m.status.Failed != "":
		right = red.Render(m.status.Failed + " failed")
	case m.status.Stale:
		right = red.Render("Could not reach GitHub: the last known state")
	default:
		ago := board.Span(m.now.Sub(m.loadedAt), true, false)
		right = dim.Render("updated " + ago + " ago")
	}
	right += " "
	// What an action just told, right after the counts, in what room is left
	if m.note != "" && time.Now().Before(m.noteUntil) {
		style := cyan
		if m.noteFailed {
			style = red
		}
		if room := m.width - w(left) - w(right) - 6; room > 1 {
			left += dim.Render("  ·  ") + style.Render(cut(m.note, room))
		}
	}
	// Too narrow: the right side goes first, then the left gets cut
	if w(left)+w(right)+1 > m.width {
		return lipgloss.NewStyle().MaxWidth(m.width).Render(left)
	}
	return left + strings.Repeat(" ", m.width-w(left)-w(right)) + right
}

func (m *model) viewHints() string {
	hints := [][2]string{{"j/k", "move"}, {"tab", "details"}, {"h/l", "tabs"}, {"é", "filter"}, {"enter", "go"},
		{"o", "browser"}, {"f", "fix/review"}, {"s", "prompt"}, {"m", "queue"}, {"M", "queue page"}, {"p", "push"},
		{"r", "refresh"}, {"q", "quit"}}
	// The keys plain, what they do dimmed; as many as fit, whole
	line := ""
	for _, h := range hints {
		hint := " " + h[0] + " " + dim.Render(h[1])
		if line != "" {
			hint = " " + hint
		}
		if w(line)+w(hint) > m.width {
			break
		}
		line += hint
	}
	return line
}

// Column widths over the visible rows (rofi-github's measure_columns)
type columns struct{ ind, num, time int }

func (m *model) measure() columns {
	var c columns
	for _, r := range m.visible {
		c.ind = max(c.ind, w(indicators(r, false)))
		if !r.Child {
			c.num = max(c.num, w(r.Label()))
		}
		c.time = max(c.time, w(when(r, m.now)))
	}
	return c
}

// Each glyph styled with the cell after it: kitty draws Nerd Font glyphs
// over two cells, each in its own style
func indicators(r *board.Row, fade bool) string {
	paint := func(s lipgloss.Style, t string) string {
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
	if r.Comments > 0 {
		out = append(out, paint(dim, fmt.Sprintf("%s %d", gComment, r.Comments)))
	}
	if r.Threads > 0 {
		out = append(out, paint(dim, fmt.Sprintf("%s %d", gThread, r.Threads)))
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
	if f, ok := agentFaces[r.Agent]; ok {
		out = append(out, paint(f.style, f.glyph))
	} else if r.Agent != "" {
		out = append(out, paint(dim, gAgentDone))
	}
	return strings.Join(out, "")
}

func (m *model) row(r *board.Row, c columns, width int, selected bool) string {
	fade := faded(r) && !selected
	paint := func(s lipgloss.Style, t string) string {
		if fade {
			s = s.Faint(true)
		}
		return s.Render(t)
	}
	face := func(name string, tint string) string {
		f, ok := faces[name]
		if !ok {
			return "   "
		}
		s := f.style
		if t, ok := tints[tint]; ok {
			s = t
		}
		return paint(s, f.glyph+" ") + " "
	}

	// Filled on the selected row, else empty (cyan on rows a reload just
	// changed)
	gutter := dim.Render(gCursorOff + " ")
	switch {
	case selected:
		gutter = accent.Render(gCursor + " ")
	case m.now.Before(m.flash[r.Key]):
		gutter = cyan.Render(gCursorOff + " ")
	}

	size := "  "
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
	case r.Child:
		num = padLeft(paint(dim, "└"), c.num)
	case r.Number != 0:
		num = pad(paint(plain(), r.Label()), c.num)
	default:
		num = pad(paint(dim, r.Project), c.num)
	}
	title := r.Title
	if r.Child {
		title = r.Project + " — " + title
	}

	main := "   "
	if r.Main {
		main = paint(dim, gMain+" ") + " "
	}

	left := gutter + face(r.CI, "") + face(r.Review, r.Tint) + size + num + " " + main
	// The indicators (auto-merge, queue, comments, threads, local work, the
	// agent) right-aligned, then the time, last: in a column of its own at
	// the far right
	right := "  " + padLeft(indicators(r, fade), c.ind) + " " + padLeft(paint(dim, when(r, m.now)), c.time) + " "
	titleW := max(width-w(left)-w(right)-1, 8)
	ts := plain()
	if selected {
		ts = bold
	}
	if r.Italic {
		ts = ts.Italic(true)
	}
	// The author after the title, dimmed, as long as some title shows
	by := ""
	if r.Author != "" && titleW-w(r.Author)-3 >= 8 {
		by = " " + paint(dim, "("+r.Author+")")
	}
	return left + pad(paint(ts, cut(title, titleW-w(by)))+by, titleW) + right
}

var groupNames = map[board.Group]string{board.Mine: "Mine", board.Review: "To review", board.Shipping: "Deploy"}

func (m *model) viewList(width int) string {
	h := m.listHeight()
	c := m.measure()
	var lines []string
	cursorLine := 0
	// The sections holding rows (empty ones hidden): their header across
	// the list, then their rows (the visible ones come grouped, see
	// refilter). With none at all: why
	for _, g := range []board.Group{board.Mine, board.Review, board.Shipping} {
		n := 0
		for _, r := range m.visible {
			if r.Group == g && !r.Child {
				n++
			}
		}
		if n == 0 {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		// Its count (a glyph, see countGlyph), then its name, on a band
		// with rounded ends
		title := band.Bold(true).Width(max(width-2, 1)).Render(countGlyph(n) + " " + groupNames[g])
		lines = append(lines, bandCap.Render(gCapLeft)+title+bandCap.Render(gCapRight))
		lines = append(lines, "") // room under it
		for i, r := range m.visible {
			if r.Group != g {
				continue
			}
			if i == m.cursor {
				cursorLine = len(lines)
			}
			lines = append(lines, m.row(r, c, width, i == m.cursor))
		}
	}
	switch {
	case len(m.visible) > 0:
	case m.filter.Value() != "":
		lines = append(lines, dim.Render("  Nothing matches"))
	default:
		lines = append(lines, dim.Render("  No agent, no open pull request, nothing lying here, nothing waiting on your review"))
	}
	// Keep the cursor in sight, with its section's header when possible
	if cursorLine < m.offset+2 {
		m.offset = max(cursorLine-2, 0)
	}
	if cursorLine >= m.offset+h {
		m.offset = cursorLine - h + 1
	}
	m.offset = min(m.offset, max(len(lines)-h, 0))
	lines = lines[m.offset:min(m.offset+h, len(lines))]
	for len(lines) < h {
		lines = append(lines, "")
	}
	clip := lipgloss.NewStyle().MaxWidth(width)
	for i := range lines {
		lines[i] = pad(clip.Render(lines[i]), width)
	}
	return strings.Join(lines, "\n")
}

func (m *model) viewDetail(width int) string {
	h := m.listHeight()
	inner := width - 4
	r := m.selected()
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).
		Padding(0, 1).Width(width - 2).Height(max(h-2, 0))
	if r == nil {
		return box.Render(dim.Render("Nothing selected"))
	}
	d := m.details[r.Key]

	var tabs []string
	for i, name := range tabNames {
		count := ""
		if d != nil {
			switch i {
			case tabChecks:
				count = fmt.Sprintf(" %d", len(d.Checks))
			case tabThreads:
				count = fmt.Sprintf(" %d", len(d.Threads))
			case tabFiles:
				count = fmt.Sprintf(" %d", len(d.Files))
			}
		}
		if i == m.tab {
			tabs = append(tabs, accent.Bold(true).Underline(true).Render(name)+accent.Render(count))
		} else {
			tabs = append(tabs, dim.Render(name+count))
		}
	}

	var content []string
	switch {
	case m.tab == tabOverview:
		content = m.overview(r, d, inner)
	case r.Number == 0 && !r.Child:
		content = []string{"", dim.Render("No pull request")}
	case d == nil:
		content = []string{"", dim.Render("Not fetched from GitHub yet: coming next")}
	case m.tab == tabChecks:
		content = checksTab(d, inner)
	case m.tab == tabThreads:
		content = threadsTab(d, inner)
	case m.tab == tabFiles:
		content = filesTab(d, inner)
	}
	room := max(h-4, 0)
	m.scroll = min(m.scroll, max(len(content)-room, 0))
	content = content[m.scroll:min(m.scroll+room, len(content))]
	clip := lipgloss.NewStyle().MaxWidth(inner)
	for i := range content {
		content[i] = clip.Render(content[i])
	}
	return box.Render(strings.Join(tabs, "   ") + "\n" + dim.Render(strings.Repeat("─", max(inner, 0))) + "\n" +
		strings.Join(content, "\n"))
}

func wrap(s string, width int, style lipgloss.Style) []string {
	return strings.Split(style.Width(max(width, 1)).Render(s), "\n")
}

func field(name, value string) string { return dim.Render(pad(name, 9)) + value }

func faceLine(name string) string {
	f, ok := faces[name]
	if !ok {
		return dim.Render("—")
	}
	return f.style.Render(f.glyph+" ") + f.word
}

func (m *model) overview(r *board.Row, d *detail, width int) []string {
	out := wrap(r.Title, width, bold)
	sub := r.Project
	if r.Number != 0 {
		sub = fmt.Sprintf("%s #%d", r.Repo, r.Number)
	}
	if r.Author != "" {
		sub += " · by " + r.Author
	}
	if t := when(r, m.now); t != "" {
		sub += " · " + t
	}
	out = append(out, dim.Render(sub), "")
	if r.Number != 0 {
		out = append(out, field("CI", faceLine(r.CI)), field("Review", faceLine(r.Review)))
		if r.Auto {
			out = append(out, field("Merge", gAuto+" auto-merge on"))
		}
		if r.QueuePos > 0 {
			out = append(out, field("Queue", fmt.Sprintf("%s %d in line", gQueuePos, r.QueuePos)))
		}
		if r.Threads > 0 || r.Comments > 0 {
			out = append(out, field("Feedback", fmt.Sprintf("%d unresolved threads, %d open comments", r.Threads, r.Comments)))
		}
		s := board.PrSize(r.Add, r.Del)
		out = append(out, field("Size", sizeStyles[s].Render(sizeGlyphs[s]+" "+s)+"  "+
			green.Render(fmt.Sprintf("+%d", r.Add))+" "+red.Render(fmt.Sprintf("−%d", r.Del))))
	}
	if r.Ahead > 0 || r.Changed > 0 {
		out = append(out, field("Local", fmt.Sprintf("%d commits to push, %d files changed", r.Ahead, r.Changed)))
	}
	if r.Dir != "" {
		out = append(out, field("Where", r.Dir))
	}
	if f, ok := agentFaces[r.Agent]; ok {
		out = append(out, field("Agent", f.style.Render(f.glyph+" "+f.word)))
	}
	if d != nil {
		if len(d.Labels) > 0 {
			var ls []string
			for _, l := range d.Labels {
				ls = append(ls, lipgloss.NewStyle().Background(lipgloss.Color("8")).Padding(0, 1).Render(l))
			}
			out = append(out, field("Labels", strings.Join(ls, " ")))
		}
		if d.Body != "" {
			out = append(out, "")
			for _, para := range strings.Split(d.Body, "\n") {
				out = append(out, wrap(para, width, plain())...)
			}
		}
	}
	return out
}

func checksTab(d *detail, width int) []string {
	var out []string
	for _, c := range d.Checks {
		f := faces[c.State]
		took := dim.Render(fmt.Sprintf("%ds", int(c.Took.Seconds())))
		out = append(out, pad(f.style.Render(f.glyph+" ")+c.Name, width-w(took))+took)
		for _, l := range c.Log {
			out = append(out, dim.Render("  │ "+l))
		}
	}
	if len(out) == 0 {
		out = []string{dim.Render("No checks")}
	}
	return out
}

func threadsTab(d *detail, width int) []string {
	var out []string
	for _, t := range d.Threads {
		st := plain()
		state := yellow.Render(gThread + " open")
		if t.Resolved {
			st, state = dim, dim.Render("resolved")
		}
		out = append(out, st.Render(fmt.Sprintf("%s:%d", t.Path, t.Line))+"  "+cyan.Render(t.Author)+"  "+state)
		for _, l := range wrap(t.Body, width-2, st) {
			out = append(out, "  "+l)
		}
		if t.Replies > 0 {
			out = append(out, dim.Render(fmt.Sprintf("  %s %d replies", gComment, t.Replies)))
		}
		out = append(out, "")
	}
	if len(out) == 0 {
		out = []string{dim.Render("No review threads")}
	}
	return out
}

func filesTab(d *detail, width int) []string {
	most := 1
	for _, f := range d.Files {
		most = max(most, f.Add+f.Del)
	}
	const bar = 12
	var out []string
	for _, f := range d.Files {
		a, dl := (f.Add*bar+most-1)/most, (f.Del*bar+most-1)/most
		stats := green.Render(fmt.Sprintf("+%d", f.Add)) + " " + red.Render(fmt.Sprintf("−%d", f.Del)) + " " +
			green.Render(strings.Repeat("■", a)) + red.Render(strings.Repeat("■", dl)) + dim.Render(strings.Repeat("·", max(bar*2-a-dl, 0)))
		out = append(out, pad(cut(f.Path, width-w(stats)-1), width-w(stats))+stats)
	}
	if len(out) == 0 {
		out = []string{dim.Render("No files")}
	}
	return out
}
