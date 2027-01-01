package main

import (
	"deck/board"
	"deck/clean"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"deck/work"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const diffFresh = time.Minute

const (
	diffMaxFiles = 100
	diffMaxLines = 4000
)

type rowDiff struct {
	files []diffFile
	left  int
	code  work.Code // where it's from, but for its diffs
	fresh *rowDiff  // what's new in it since I marked it seen; nil: nothing
	// what it was asked with: its pull request's commit
	askedHead string
	head      string // a pull request's: the commit its diff is of, read before the diff; "": not known
	fetched
}

type diffFile struct {
	path, from string
	add, del   int
	note       string // binary, new, deleted: its kind, told by its path
	local      int    // its lines not pushed
	unpushed   bool   // it, no lines to count
	hunks      []diffHunk
}

type diffHunk struct {
	in    string
	lines []ui.DiffLine
	old   int // its first line's number in the old code
}

type diffMsg struct {
	key  string
	d    *rowDiff
	err  string
	took time.Duration // a checkout's
}

// diffKey: what r's diff is kept by, "": none to show.
func diffKey(r *board.Row) string {
	switch {
	case r == nil:
		return ""
	case r.Issue == nil && r.Ticket == nil && detailKey(r) != "":
		return "diff:" + detailKey(r)
	case r.Dir != "" && dirExists(r.Dir):
		return "work:" + r.Dir
	}
	return ""
}

func workDiff(r *board.Row) bool { return strings.HasPrefix(diffKey(r), "work:") }

// diffPR: the pull request whose diff r shows; nil: none, local work's
func diffPR(r *board.Row) *board.Row {
	if pr := detailRow(r); pr != nil && prRow(pr) && !workDiff(r) {
		return pr
	}
	return nil
}

// fetchDiff: the shown row's diff from GitHub, whatever its tab
func (m *model) fetchDiff() tea.Cmd {
	r := m.selected()
	key := diffKey(r)
	if key == "" {
		return nil
	}
	var f *fetched
	if d := m.diffs[key]; d != nil {
		f = &d.fetched
	}
	pr := diffPR(r)
	if pr == nil || !m.toFetch(key, f, diffFresh) {
		return nil
	}
	m.fetching[key] = true
	sh, args := m.sh, []string{pr.Repo, strconv.Itoa(pr.Number)}
	return tea.Batch(m.seedNoise(pr.Repo), m.fetchViewed(r), func() tea.Msg {
		head, _ := sh("github_pr_head_oid", args...) // its commit first: the diff is of it
		out, err := sh("github_pr_diff", args...)
		if err != nil {
			return diffMsg{key: key, err: "Could not fetch it from GitHub: " + whyOf(out, err)}
		}
		d := parseDiff(out)
		d.head = strings.TrimSpace(head)
		return diffMsg{key: key, d: d}
	})
}

func (m *model) gotDiff(msg diffMsg) {
	delete(m.fetching, msg.key)
	if msg.took > 0 {
		if m.codeNext == nil {
			m.codeNext = map[string]time.Time{}
		}
		m.codeNext[msg.key] = time.Now().Add(codeShare * msg.took)
	}
	if m.diffs == nil {
		m.diffs = map[string]*rowDiff{}
	}
	if msg.err == "" {
		m.landedMarking(msg.key, msg.d)
	}
	asked := ""
	if msg.d != nil {
		asked = msg.d.askedHead
	}
	landed(m.diffs, msg.key, msg.d, msg.err, m.now)
	m.diffs[msg.key].askedHead = asked // failed: that one's not asked again at once
	if msg.err == "" {
		m.followNotes(msg.key, msg.d)
	}
}

// parseDiff: a unified diff's files, from its diff --git headers, up to the
// caps
func parseDiff(text string) *rowDiff {
	text = clean.String(text) // others' text: any byte, so cleaned
	d := &rowDiff{}
	var f *diffFile
	var h *diffHunk
	lines, oldN, newN := 0, 0, 0
	full := func() bool { return len(d.files) >= diffMaxFiles || lines >= diffMaxLines }
	for _, l := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			if full() {
				d.left++
				f, h = nil, nil
				continue
			}
			d.files = append(d.files, diffFile{})
			f, h = &d.files[len(d.files)-1], nil
			f.path = work.DiffPath(l)
		case f == nil:
		case h == nil && strings.HasPrefix(l, "rename from "):
			f.from = work.Unquoted(strings.TrimPrefix(l, "rename from "))
		case h == nil && strings.HasPrefix(l, "rename to "):
			f.path = work.Unquoted(strings.TrimPrefix(l, "rename to "))
		case h == nil && strings.HasPrefix(l, "new file"):
			f.note = "new"
		case h == nil && strings.HasPrefix(l, "deleted file"):
			f.note = "deleted"
		case h == nil && strings.HasPrefix(l, "Binary files"):
			f.note = "binary"
		case h == nil && strings.HasPrefix(l, "+++ "), h == nil && strings.HasPrefix(l, "--- "):
		case strings.HasPrefix(l, "@@"):
			oldN, newN = hunkStarts(l)
			_, in, _ := strings.Cut(strings.TrimPrefix(l, "@@"), "@@")
			f.hunks = append(f.hunks, diffHunk{in: strings.TrimSpace(in), old: oldN})
			h = &f.hunks[len(f.hunks)-1]
		case h == nil || l == "" || l[0] == '\\':
		default:
			if lines >= diffMaxLines { // its counts still told
				f.add += b2i(l[0] == '+')
				f.del += b2i(l[0] == '-')
				continue
			}
			lines++
			switch l[0] {
			case '+':
				f.add++
				h.lines = append(h.lines, ui.DiffLine{Sign: '+', Num: newN, Text: l[1:]})
				newN++
			case '-':
				f.del++
				h.lines = append(h.lines, ui.DiffLine{Sign: '-', Num: oldN, Text: l[1:]})
				oldN++
			default:
				h.lines = append(h.lines, ui.DiffLine{Sign: ' ', Num: newN, Text: l[1:]})
				oldN++
				newN++
			}
		}
	}
	return d
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// hunkStarts: a hunk header's @@ -a,b +c,d @@ first lines, old and new
func hunkStarts(l string) (int, int) {
	var old, new int
	for _, f := range strings.Fields(l) {
		n, _, _ := strings.Cut(f[min(1, len(f)):], ",")
		switch {
		case strings.HasPrefix(f, "-") && old == 0:
			old, _ = strconv.Atoi(n)
		case strings.HasPrefix(f, "+") && new == 0:
			new, _ = strconv.Atoi(n)
		}
	}
	return old, new
}

// codeView: how the Code tab shows a pull request's files: noise last, faded
// or hidden; specs a line each, or in full in focus (one file at a time).
type codeView struct {
	noise, specs func(path string) bool
	hideNoise    bool
	focus        bool
	viewed       func(path string) (viewed, dismissed bool) // nil: none
	// marked, open: the search's. Rows told apart; a file on a line opened,
	// a line of code shown from further on.
	marked bool
	open   string
	slid   ui.Slid
}

func (m *model) codeView(r *board.Row) codeView {
	key := detailKey(r)
	view := codeView{noise: m.prNoise(r), specs: m.prSpecs(r), hideNoise: m.noiseHidden.on(key), focus: m.full()}
	if view.noise != nil || view.specs != nil || diffPR(r) != nil {
		view.viewed = m.viewedState(key)
	}
	return m.searchView(view)
}

// codeEntry: of: the code a spec tests ("": none in the pull request).
type codeEntry struct {
	file              int
	faded, line       bool
	untested          bool
	viewed, dismissed bool // viewed: a line, but in focus; dismissed: changed since
	spec              bool
	of                string
	specs             int
}

func codeLayout(d *rowDiff, threads []thread, view codeView) (out, hidden []codeEntry) {
	talked := map[string]bool{}
	for _, t := range threads {
		talked[t.Path] = talked[t.Path] || !t.Outdated
	}
	is := func(match func(string) bool, f diffFile) bool {
		return match != nil && (match(f.path) || f.from != "" && match(f.from))
	}
	noisy, spec := map[int]bool{}, map[int]bool{}
	for i, f := range d.files {
		switch {
		case !talked[f.path] && is(view.noise, f):
			noisy[i] = true
		case is(view.specs, f):
			spec[i] = true
		}
	}
	paths := make([]string, len(d.files))
	for i, f := range d.files {
		paths[i] = f.path
	}
	pairs := specPairs(paths, func(i int) bool { return spec[i] }, func(i int) bool { return noisy[i] })
	tests, paired := map[int][]int{}, map[int]bool{}
	for i := range d.files {
		if c, ok := pairs[i]; ok {
			tests[c], paired[i] = append(tests[c], i), true
		}
	}
	var noise []codeEntry
	for i := range d.files {
		switch {
		case noisy[i]:
			noise = append(noise, codeEntry{file: i, faded: true})
		case paired[i]:
		case spec[i]:
			out = append(out, codeEntry{file: i, line: !view.focus, spec: true})
		default:
			alone := view.focus && view.specs != nil && len(tests[i]) == 0
			out = append(out, codeEntry{file: i, untested: alone && d.files[i].note == "new", specs: len(tests[i])})
			for _, s := range tests[i] {
				out = append(out, codeEntry{file: s, line: !view.focus, spec: true, of: d.files[i].path})
			}
		}
	}
	if view.hideNoise {
		hidden = noise
	} else {
		out = append(out, noise...)
	}
	for i, e := range out {
		if view.viewed == nil {
			break
		}
		f := d.files[e.file]
		out[i].viewed, out[i].dismissed = view.viewed(f.path)
		out[i].line = out[i].line || out[i].viewed && !view.focus
	}
	for i, e := range out {
		if view.open != "" && d.files[e.file].path == view.open {
			out[i].line = false
		}
	}
	return out, hidden
}

// diffMarks: where a diff's tab has its hunks (their first lines), and its
// files' cards.
type diffMarks struct {
	hunks  []int
	files  []fileSpan
	hidden []fileSpan
	codes  []codeRow
	texts  [][]ui.RowText
}

type fileSpan struct {
	path         string
	top, bottom  int
	viewed, spec bool
	faded        bool
	line         bool
	untested     bool
	of           string
}

// shifted: m, its lines moved by n (n < 0: up)
func (m diffMarks) shifted(n int) diffMarks {
	out := diffMarks{hunks: make([]int, len(m.hunks)), files: make([]fileSpan, len(m.files)), hidden: m.hidden, texts: m.texts,
		codes: make([]codeRow, len(m.codes))}
	for i, c := range m.codes {
		c.at += n
		out.codes[i] = c
	}
	for i, h := range m.hunks {
		out.hunks[i] = h + n
	}
	for i, f := range m.files {
		f.top, f.bottom = f.top+n, f.bottom+n
		out.files[i] = f
	}
	return out
}

func (e codeEntry) span(path string, top, bottom int) fileSpan {
	return fileSpan{path: path, top: top, bottom: bottom, viewed: e.viewed, spec: e.spec, faded: e.faded, line: e.line,
		untested: e.untested, of: e.of}
}

// diffTabHunks: d's files as cards, width wide, their hunks a rule apart.
// Threads whose lines this diff doesn't show (outdated) are the Activity
// tab's alone.
func diffTabHunks(d *rowDiff, threads []thread, width int, now, seen time.Time, view codeView) ([]string, []stop, diffMarks) {
	if len(d.files) == 0 {
		return ui.EmptyCard(glyphs.ChangesLocal, "No changes", width), nil, diffMarks{}
	}
	var marks diffMarks
	diffMarksOf := &marks // marks is shadowed in a hunk: its lines' colors
	view.hideNoise = view.hideNoise && view.noise != nil
	entries, hidden := codeLayout(d, threads, view)
	for _, e := range hidden {
		marks.hidden = append(marks.hidden, e.span(d.files[e.file].path, -1, -1))
	}
	var all, stops []stop
	group := 0
	inner := max(width-4, 1)
	byPath := map[string][]thread{}
	for _, t := range threads {
		if t.Path != "" {
			byPath[t.Path] = append(byPath[t.Path], t)
		}
	}
	var out []string
	for _, e := range entries {
		f := d.files[e.file]
		counts := theme.Green.Render(fmt.Sprintf("+%d", f.add)) + " " + theme.Red.Render(fmt.Sprintf("−%d", f.del))
		switch {
		case e.untested:
			counts = theme.Yellow.Render("untested") + theme.Dim.Render(" · ") + counts
		case !view.focus || view.specs == nil || e.faded:
		case e.of != "":
			counts = theme.Dim.Render("tests "+filepath.Base(e.of)+" · ") + counts
		case e.specs > 0:
			counts = theme.Dim.Render(ui.Plural(e.specs, "spec")+" · ") + counts
		case !e.spec:
			counts = theme.Dim.Render("no spec · ") + counts
		}
		if f.note != "" {
			counts = theme.Dim.Render(f.note+" · ") + counts
		}
		switch {
		case f.local > 0:
			counts = theme.Yellow.Render(itoa(f.local)+" local") + theme.Dim.Render(" · ") + counts
		case f.unpushed:
			counts = theme.Yellow.Render("local") + theme.Dim.Render(" · ") + counts
		}
		if e.dismissed {
			counts = theme.Yellow.Render("changed since viewed") + theme.Dim.Render(" · ") + counts
		}
		// its path cut from the left, its name kept
		room := max(inner-ui.Width(counts)-3, 1)
		mark := ""
		if e.viewed {
			mark, room = theme.Green.Render(glyphs.Viewed+" ")+theme.CardLine.Render("│")+" ", max(room-4, 1)
		}
		headed := ui.RowText{Text: f.headText(), Col: 2 + 4*b2i(e.viewed), Room: room, Skip: ui.TailSkip(f.headText(), room)}
		name := theme.Bold.Render(ui.CutLeft(f.path, room))
		if f.from != "" {
			name = ui.CutLeft(theme.Dim.Render(f.from+" → ")+name, room)
		}
		name = mark + name
		card := []string{name + ui.CardCell + counts}
		if view.marked {
			card[0] = marks.markTexts(card[0], headed)
		}
		if e.line {
			box := ui.CardBox(card, width)
			if e.viewed {
				box[0], box[len(box)-1] = ui.Joint(box[0], headSplit, "┬"), ui.Joint(box[len(box)-1], headSplit, "┴")
			}
			marks.files = append(marks.files, e.span(f.path, len(out), len(out)+len(box)-1))
			out = append(out, box...)
			continue
		}
		// Its head a code row, for line mode; the threads on the whole file
		// under it.
		diffMarksOf.codes = append(diffMarksOf.codes, codeRow{at: len(out) + 1, hunk: -1, path: f.path, file: true})
		for _, t := range byPath[f.path] {
			if t.markOnly {
				continue
			}
			if t.note > 0 && t.Outdated { // a note whose code's gone: shown as it was
				inline, at := threadWithCodeStops(t, inner, now, seen)
				card = append(card, ui.CardRule)
				stops = append(stops, grouped(shifted(at, len(card)), &group)...)
				card = append(card, inline...)
				continue
			}
			if onFile(t) {
				inline, at := threadInlineStops(t, inner, now, seen)
				card = append(card, ui.CardRule)
				stops = append(stops, grouped(shifted(at, len(card)), &group)...)
				card = append(card, inline...)
			}
		}
		placed := map[int]bool{}
		for nth, h := range f.hunks {
			card = append(card, ui.CardRule)
			marks.hunks = append(marks.hunks, len(out)+1+len(card))
			if h.in != "" {
				in := theme.Dim.Render(ui.Cut("⋯ "+h.in, inner))
				if view.marked {
					in = marks.markTexts(in, ui.RowText{Text: h.in, Col: 4, Room: max(inner-2, 1)})
				}
				card = append(card, in)
			}
			lines := slices.Clone(h.lines)
			if at := view.slid; at.Path == f.path && at.Hunk == nth && at.Line < len(lines) {
				lines[at.Line].Show = at.At + 1
			}
			marks := make([]lipgloss.Style, len(lines))
			marked := make([]int, len(lines))
			after := map[int][]thread{}
			for i, t := range byPath[f.path] {
				if placed[i] {
					continue
				}
				if at := threadAt(t, lines); at >= 0 {
					placed[i] = true
					if !t.markOnly {
						after[at] = append(after[at], t)
					}
					for _, k := range markThread(t, lines, at) {
						if rank := threadRank(t); rank > marked[k] {
							marked[k], marks[k] = rank, threadBar(t)
						}
					}
				}
			}
			hunk := len(diffMarksOf.hunks) - 1
			if inner >= splitMinWidth {
				rows, at, codes := splitHunk(lines, marks, after, h.old, f.path, inner, now, seen, &group)
				stops = append(stops, shifted(at, len(card))...)
				for _, c := range codes {
					if view.marked {
						for i := range c.texts {
							c.texts[i].Hunk = nth
						}
						rows[c.at] = diffMarksOf.markTexts(rows[c.at], c.texts...)
					}
					c.texts = nil
					c.at += len(out) + 1 + len(card)
					c.hunk, c.path = hunk, f.path
					diffMarksOf.codes = append(diffMarksOf.codes, c)
				}
				card = append(card, rows...)
				continue
			}
			texts, lead := ui.LineTexts(lines), ui.CodeCols(lines, true).Lead()
			for k, row := range ui.DiffLines(lines, f.path, inner, theme.Plain(), true, marks) {
				if view.marked {
					t := ui.RowText{Text: texts[k], Col: 2 + lead, Room: max(inner-lead, 1), Hunk: nth, Line: k, Slides: true}
					t.Skip = lines[k].SlidTo(t.Text, t.Room)
					row = diffMarksOf.markTexts(row, t)
				}
				c := codeRow{at: len(out) + 1 + len(card), hunk: hunk, path: f.path}
				if l := lines[k]; l.Sign == '-' {
					c.left = lineRef{"LEFT", l.Num}
				} else {
					c.right = lineRef{"RIGHT", l.Num}
				}
				diffMarksOf.codes = append(diffMarksOf.codes, c)
				card = append(card, row)
				for _, t := range after[k] {
					inline, at := threadInlineStops(t, inner, now, seen)
					stops = append(stops, grouped(shifted(at, len(card)), &group)...)
					card = append(card, inline...)
				}
			}
		}
		all = append(all, boxed(stops, len(out))...)
		stops = nil
		box := ui.CardBox(card, width)
		if e.faded {
			for k, l := range box {
				if box[k] = theme.Fade(l); view.marked { // marked: its mark kept, not faded
					if id := ui.FoldOf(l); id != "" && ui.FoldOf(box[k]) == "" {
						box[k] = ui.MarkFold(id, box[k])
					}
				}
			}
		}
		marks.files = append(marks.files, e.span(f.path, len(out), len(out)+len(box)-1))
		out = append(out, box...)
	}
	if len(entries) == 0 {
		out = ui.EmptyCard(glyphs.ChangesLocal, "Nothing but noise", width)
	}
	if d.left > 0 || diffCapped(d) {
		note := "The rest left out: too long to show here"
		if d.left > 0 {
			note = fmt.Sprintf("%d more files left out", d.left)
		}
		out = append(out, "", theme.Dim.Render(note+" (t: nvim there, o: on GitHub)"))
	}
	return out, all, marks
}

// threadAt: the index in lines where t ends; "-1": not there, or outdated.
// On the new code, an added or kept line; on the old (LEFT), a removed one.
func threadAt(t thread, lines []ui.DiffLine) int {
	if t.Outdated || t.Line <= 0 {
		return -1
	}
	for i, l := range lines {
		if l.Num == t.Line && onSide(t, l) {
			return i
		}
	}
	return -1
}

func onFile(t thread) bool { return t.Line <= 0 && !t.Outdated }

func onSide(t thread, l ui.DiffLine) bool {
	if t.Side == "LEFT" {
		return l.Sign == '-'
	}
	return l.Sign != '-'
}

// markThread: indexes of the lines t is on, from its start to at (its last).
// The other side's code, between them, is passed over.
func markThread(t thread, lines []ui.DiffLine, at int) []int {
	start := t.Start
	if start <= 0 || start > t.Line {
		start = t.Line
	}
	var on []int
	for k := at; k >= 0; k-- {
		if !onSide(t, lines[k]) {
			continue
		}
		if lines[k].Num < start {
			break
		}
		lines[k].Mark = true
		on = append(on, k)
	}
	return on
}

// threadBar: who it's with, as a note and GitHub's comments may be on one
// diff: magenta, the agent; cyan, GitHub. Dimmed once sent, or resolved
func threadBar(t thread) lipgloss.Style {
	switch {
	case t.Resolved && !t.Draft || t.noteSent:
		return theme.Dim
	case t.note > 0 || t.toAgent:
		return theme.Magenta
	}
	return theme.Cyan
}

func threadRank(t thread) int {
	switch {
	case t.Draft, t.note > 0 && !t.noteSent:
		return 2
	case t.noteSent, t.Resolved:
		return 1
	}
	return 3
}

func threadWithCodeStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	where := threadWhere(t)
	if t.Outdated {
		where += " · outdated"
	}
	out := []string{theme.Dim.Render(ui.CutLeft(where, width))}
	code := hunkLines(t)
	marks := make([]lipgloss.Style, len(code))
	for i := range marks {
		marks[i] = threadBar(t)
	}
	out = append(out, ui.DiffLines(code, t.Path, width, theme.Plain(), true, marks)...)
	inline, stops := threadInlineStops(t, width, now, seen)
	return append(out, inline...), shifted(stops, len(out))
}

func threadWhere(t thread) string {
	switch {
	case t.Start > 0 && t.Start < t.Line:
		return fmt.Sprintf("%s:%d-%d", t.Path, t.Start, t.Line)
	case t.Line > 0:
		return fmt.Sprintf("%s:%d", t.Path, t.Line)
	}
	return t.Path
}

func allDimmed(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ui.Dimmed(l)
	}
	return out
}

// sending: my draft written here, not yet taken by GitHub (no id yet), or
// edited here. Shown at once.
func sending(t thread) bool {
	return t.Draft && t.Mine && t.Comment == "" && t.ID == "" || t.Sending
}

func threadInlineStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	bar, state := threadBar(t), theme.Accent.Render(glyphs.GitHub+" open")
	switch {
	case t.Draft:
		state = theme.Accent.Render(glyphs.GitHub + " draft")
	case t.Resolved: // resolved ones fold, unless unfolded
		state = theme.Dim.Render(glyphs.GitHub + " resolved")
	}
	card := max(width-2, 6)
	inner := card - 4
	lead := bar.Render("▎") + " "
	across, side := "─", "│"
	if sending(t) {
		across, side = "┄", "┆"
	}
	row := func(l string) string {
		return lead + theme.Dim.Render(side) + " " + ui.Pad(ui.Cut(l, inner), inner) + " " + theme.Dim.Render(side)
	}
	top, bottom := lead+theme.Dim.Render("╭"+strings.Repeat(across, card-2)+"╮"), lead+theme.Dim.Render("╰"+strings.Repeat(across, card-2)+"╯")
	if t.Resolved && !t.unfolded {
		said := ""
		if n := t.Replies + 1; n > 1 {
			said = fmt.Sprintf(" · %d comments", n)
		}
		return []string{top, row(theme.Dim.Render(glyphs.GitHub + " resolved · " + t.Author + said + begins(t.Body))), bottom}, []stop{threadStop(t, 0, 1, 2, 3, 1)}
	}
	rule := lead + theme.Dim.Render("├"+strings.Repeat(across, card-2)+"┤")
	out := []string{top}
	talk, more := threadTalk(t, hunkLines(t), inner, now, seen)
	var stops []stop
	for i, s := range talk {
		from := len(out)
		lines := s.lines
		if i == 0 && t.note > 0 {
			head := theme.Accent.Render(gAgents + " not sent")
			if t.noteSent {
				lines, head = allDimmed(lines), theme.Dim.Render(gAgents+" sent")
			}
			out = append(out, row(head), rule)
		} else if i == 0 && sending(t) { // mine, just now: its state alone, all dimmed while GitHub answers
			out = append(out, row(theme.Dim.Render(glyphs.Sending+" sending…")), rule)
			lines = allDimmed(lines)
		} else if i == 0 {
			out = append(out, row(ackedHead(headReactions(state+theme.Dim.Render(" · ")+authorName(t.Author, false)+theme.Dim.Render(since(t.At, now)), t.Reactions)+newSince(t.At, seen, t.Mine), t.Acked && !t.Draft, inner)), rule)
		} else {
			out = append(out, rule, row(s.head), rule)
			from++
		}
		for _, l := range lines {
			out = append(out, row(l))
		}
		stops = append(stops, threadStop(t, i, from, len(out), 3, 1))
	}
	if more != "" {
		out = append(out, rule, row(more))
	}
	out = append(out, bottom)
	return out, stops
}

func diffCapped(d *rowDiff) bool {
	n := 0
	for _, f := range d.files {
		for _, h := range f.hunks {
			n += len(h.lines)
		}
	}
	return n >= diffMaxLines
}
