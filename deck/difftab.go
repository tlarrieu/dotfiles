package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/board"
	"deck/clean"
)

// The Code tab: the code a row changes. A pull request's, as GitHub has it
// (github_pr_diff: checked out here or not, as r reviews
// it); local work no pull request holds, in its checkout: its branch
// against its base, what's uncommitted with it (work_diff). Fetched as the
// tab's shown, fetched again past diffFresh (its row changed: at once, see
// setRows). Each file a card (see diffTabHunks): its path (renamed: from what),
// what it adds and removes, its hunks as deck shows code (see diffBlock:
// colored as its language, numbered); past diffMaxFiles files or diffMaxLines lines, the
// others left out, said so

// diffFresh: how long a row's diff holds, while shown
const diffFresh = time.Minute

const (
	diffMaxFiles = 100
	diffMaxLines = 4000
)

// rowDiff: a row's diff, its files (left: those left out, past the caps)
type rowDiff struct {
	files    []diffFile
	left     int
	unpushed bool   // pending work's (see pending.go): its branch never pushed
	whole    bool   // pending work's: all of its work, its Code tab's no more (see work.Pending)
	head     string // a pull request's: the commit its diff is of (fetched before it, see PRHeadOid; "": not known)
	fetched
}

type diffFile struct {
	path, from string // from: renamed, its old path
	add, del   int
	note       string // binary, new, deleted (its kind, said by its path)
	hunks      []diffHunk
}

// diffHunk: a hunk's lines, what it's in (the function, as git tells it)
type diffHunk struct {
	in    string
	lines []diffLine
	old   int // its first line's number in the old code (see splitRows)
}

type diffMsg struct {
	key string
	d   *rowDiff
	err string
}

// diffKey: what r's diff is kept by ("": it has none to show): its pull
// request's, else the work in its checkout (a ticket's, an issue's too:
// their agent's)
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

// workDiff: whether r is local work with a diff to show, no pull request
// holding it (see noPR: else its Agent tab alone; a ticket's, an issue's:
// their agent's checkout)
func workDiff(r *board.Row) bool { return strings.HasPrefix(diffKey(r), "work:") }

// codeShown: whether r's work has its Code tab: fetched, something to show
// (files changed, or why it failed); not yet fetched, or nothing changed:
// none (a pull request's Code tab: always there, see tabOrder); its
// Pending tab showing all of it (its branch never pushed, the default
// one): none either
func (m *model) codeShown(r *board.Row) bool {
	d := m.diffs[diffKey(r)]
	if m.pendingAwaited(r) { // (not known yet whether it's all pending: no Code tab standing in for its Pending one, gone once it's fetched)
		return false
	}
	if p := m.pendingOf(r); p != nil && p.whole && (!p.unpushed || m.pendingShown(r)) { // (all of it in its Pending tab; nothing there: nothing changed, but a branch never pushed, on another's commits)
		return false
	}
	return workDiff(r) && d != nil && (d.err != "" || len(d.files)+d.left > 0)
}

// diffCount: the Code tab's pill's count, its files (" 3"; not fetched
// yet: "")
func (m *model) diffCount(r *board.Row) string {
	if d := m.diffs[diffKey(r)]; d != nil && d.err == "" && !d.at.IsZero() {
		return pillCount(len(d.files) + d.left)
	}
	return ""
}

// fetchDiff: the shown row's diff, whatever its tab (but its Agent tab: a
// pull request's, its Code tab then shown at once; its work's, under its
// Agent tab too, its Code tab shown only with something in it, see
// codeShown), when missing or past diffFresh (failed: errRetry)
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
	ok := m.toFetch(key, f, diffFresh)
	if workDiff(r) { // (its work's: under its Agent tab too)
		ok = m.detailShown() && !m.fetching[key] && m.stale(f, diffFresh)
	}
	if !ok {
		return nil
	}
	m.fetching[key] = true
	sh, fn, args := m.sh, "work_diff", []string{r.Dir}
	var seed tea.Cmd
	if pr := detailRow(r); detailKey(r) != "" {
		fn, args = "github_pr_diff", []string{pr.Repo, strconv.Itoa(pr.Number)}
		seed = tea.Batch(m.seedNoise(pr.Repo), m.fetchViewed(r)) // (its noise known, first seen: see noise.go; its files viewed, viewed.go)
	}
	return tea.Batch(seed, func() tea.Msg {
		head := ""
		if fn == "github_pr_diff" { // (its commit, before it: see rowDiff.head)
			head, _ = sh("github_pr_head_oid", args...)
			head = strings.TrimSpace(head)
		}
		out, err := sh(fn, args...)
		if err != nil {
			why := "Could not fetch it from GitHub: "
			if fn == "work_diff" {
				why = "git diff failed: "
			}
			return diffMsg{key: key, err: why + firstLine(cmp.Or(out, err.Error()))}
		}
		d := parseDiff(out)
		d.head = head
		return diffMsg{key: key, d: d}
	})
}

func (m *model) gotDiff(msg diffMsg) {
	delete(m.fetching, msg.key)
	if m.diffs == nil {
		m.diffs = map[string]*rowDiff{}
	}
	if msg.err != "" {
		d := m.diffs[msg.key]
		if d == nil {
			d = &rowDiff{}
			m.diffs[msg.key] = d
		}
		d.failed(msg.err, m.now)
		return
	}
	msg.d.at = m.now
	m.diffs[msg.key] = msg.d
	m.followNotes(msg.key, msg.d)
}

// parseDiff: a unified diff's files (git's: diff --git headers), up to the
// caps
func parseDiff(text string) *rowDiff {
	text = clean.String(text) // (its files: others' text, any byte)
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
			if _, b, ok := strings.Cut(l, " b/"); ok {
				f.path = b
			}
		case f == nil:
		case h == nil && strings.HasPrefix(l, "rename from "):
			f.from = strings.TrimPrefix(l, "rename from ")
		case h == nil && strings.HasPrefix(l, "rename to "):
			f.path = strings.TrimPrefix(l, "rename to ")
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
			if lines >= diffMaxLines { // (its counts still told)
				f.add += b2i(l[0] == '+')
				f.del += b2i(l[0] == '-')
				continue
			}
			lines++
			switch l[0] {
			case '+':
				f.add++
				h.lines = append(h.lines, diffLine{sign: '+', num: newN, text: l[1:]})
				newN++
			case '-':
				f.del++
				h.lines = append(h.lines, diffLine{sign: '-', num: oldN, text: l[1:]})
				oldN++
			default:
				h.lines = append(h.lines, diffLine{sign: ' ', num: newN, text: l[1:]})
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

// hunkStarts: a hunk header's first lines, old and new (@@ -a,b +c,d @@)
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

// codeView: how the Code tab shows a pull request's files: its noise
// (nil: none, see noise.go) last, faded, or hidden; its specs (nil: none,
// see specs.go) a line each by their code, or (full screen, a file at a
// time: focus, see focus.go) in full after it, viewed files in full too
type codeView struct {
	noise, specs func(path string) bool
	hideNoise    bool
	focus        bool
	viewed       func(path string) (viewed, dismissed bool) // nil: none (see viewed.go)
	// The search's (see searchdiff.go): its rows told apart; a file on a line
	// opened; a line of code shown from further on
	marked bool
	open   string
	slid   slid
}

// codeView: r's (see noise.go, specs.go)
func (m *model) codeView(r *board.Row) codeView {
	key := detailKey(r)
	view := codeView{noise: m.prNoise(r), specs: m.prSpecs(r), hideNoise: m.noiseHidden.on(key), focus: m.full()}
	if view.noise != nil || view.specs != nil || prRow(detailRow(r)) && !workDiff(r) { // (a pull request's)
		view.viewed = m.viewedState(key)
	}
	return m.searchView(view)
}

// codeEntry: a file as the Code tab shows it (d.files' index): in full,
// faded (noise), or a line (a spec's, a viewed file's). A spec (spec), the
// code it tests (of: its path; "": none in the pull request); code, its
// specs (specs: how many), none: untested when new (focus: one there
// before may have its own, unchanged)
type codeEntry struct {
	file              int
	faded, line       bool
	untested          bool
	viewed, dismissed bool // viewed (a line, but in focus); changed since (see viewed.go)
	spec              bool
	of                string
	specs             int
}

// codeLayout: d's files as view shows them (see noise.go, specs.go): its
// noise last (one with a thread on it: in its place, as code), or hidden
// (those, apart); each spec a line after the code it tests (none: in its
// place), in full there in focus
func codeLayout(d *rowDiff, threads []thread, view codeView) (out, hidden []codeEntry) {
	talked := map[string]bool{} // (those it shows: on its lines, see threadAt)
	for _, t := range threads {
		talked[t.Path] = talked[t.Path] || !t.Outdated // (on its lines, else on the file: under its head)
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
		case paired[i]: // (after its code)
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
	for i, e := range out { // (viewed: a line, whatever it was)
		if view.viewed == nil {
			break
		}
		f := d.files[e.file]
		out[i].viewed, out[i].dismissed = view.viewed(f.path)
		out[i].line = out[i].line || out[i].viewed && !view.focus
	}
	for i, e := range out { // (opened by the search)
		if view.open != "" && d.files[e.file].path == view.open {
			out[i].line = false
		}
	}
	return out, hidden
}

// diffMarks: where a diff's tab has its hunks (their first lines, see
// hunks.go), its files' cards (see viewed.go, focus.go); the noise
// hidden, its files (no lines: see codeLayout)
type diffMarks struct {
	hunks  []int
	files  []fileSpan
	hidden []fileSpan
	codes  []codeRow   // its code's rows (see lines.go)
	texts  [][]rowText // its rows', as searched (see searchdiff.go)
}

// fileSpan: a file's card, its path, its top border's line, its bottom's;
// what it is (see codeEntry), its counts
type fileSpan struct {
	path         string
	top, bottom  int
	viewed, spec bool
	faded        bool
	line         bool // (on a line, see codeEntry)
	untested     bool
	of           string
	add, del     int
}

// shifted: m, its lines n on (n < 0: up)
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

// span: e's file's card, from top to bottom
func (e codeEntry) span(f diffFile, top, bottom int) fileSpan {
	return fileSpan{path: f.path, top: top, bottom: bottom, viewed: e.viewed, spec: e.spec, faded: e.faded, line: e.line,
		untested: e.untested, of: e.of, add: f.add, del: f.del}
}

// diffTabHunks: d's files, width wide: a card each (as the Discussion tab's),
// its path and counts over a rule, its hunks a rule apart, each under what
// it's in (git's hunk header, when it tells), on no code background (but
// what's added, removed), a rule between their numbers and their code. The
// review threads on its lines under the last of them (see threadInlineStops),
// those lines marked as its bar (seen: as the Discussion tab's, what's new
// marked); those this diff doesn't show the lines of (outdated, say): the
// Discussion tab's alone
// A stop on each comment of its threads (see stop), its files as view has
// them (see codeLayout); where its hunks, its files are too
func diffTabHunks(d *rowDiff, threads []thread, width int, now, seen time.Time, view codeView) ([]string, []stop, diffMarks) {
	if len(d.files) == 0 {
		return emptyCard(gChangesLocal, "No changes", width), nil, diffMarks{}
	}
	var marks diffMarks
	diffMarksOf := &marks // (marks itself shadowed in a hunk: its lines' colors)
	view.hideNoise = view.hideNoise && view.noise != nil
	entries, hidden := codeLayout(d, threads, view) // (those hidden: told dimmed on its head, see diffSize)
	for _, e := range hidden {
		marks.hidden = append(marks.hidden, e.span(d.files[e.file], -1, -1))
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
		counts := green.Render(fmt.Sprintf("+%d", f.add)) + " " + red.Render(fmt.Sprintf("−%d", f.del))
		// What it is first (new, binary, deleted; untested; in focus, its
		// specs, the code it tests), then its counts
		switch {
		case e.untested:
			counts = yellow.Render("untested") + dim.Render(" · ") + counts
		case !view.focus || view.specs == nil || e.faded:
		case e.of != "":
			counts = dim.Render("tests "+filepath.Base(e.of)+" · ") + counts
		case e.specs > 0:
			counts = dim.Render(plural(e.specs, "spec")+" · ") + counts
		case !e.spec:
			counts = dim.Render("no spec · ") + counts
		}
		if f.note != "" {
			counts = dim.Render(f.note+" · ") + counts
		}
		if e.dismissed {
			counts = yellow.Render("changed since viewed") + dim.Render(" · ") + counts
		}
		// Its path cut from the left (its file name kept), its counts in a
		// cell of their own at the end (see cardCell)
		room := max(inner-w(counts)-3, 1)
		mark := ""
		if e.viewed { // (its glyph in a cell of its own, as a pane's head's: see paneHead)
			mark, room = green.Render(gViewed+" ")+cardLine.Render("│")+" ", max(room-4, 1)
		}
		headed := rowText{text: f.headText(), col: 2 + 4*b2i(e.viewed), room: room, skip: tailSkip(f.headText(), room)}
		name := bold.Render(cutLeft(f.path, room))
		if f.from != "" {
			name = cutLeft(dim.Render(f.from+" → ")+name, room)
		}
		name = mark + name
		card := []string{name + cardCell + counts}
		if view.marked {
			card[0] = marks.markTexts(card[0], headed)
		}
		if e.line { // (its head alone)
			box := cardBox(card, width)
			if e.viewed {
				box[0], box[len(box)-1] = joint(box[0], headSplit, "┬"), joint(box[len(box)-1], headSplit, "┴")
			}
			marks.files = append(marks.files, e.span(f, len(out), len(out)+len(box)-1))
			out = append(out, box...)
			continue
		}
		// Its head a row of its code's, for line mode (the whole file's,
		// see lines.go); the threads on the whole file under it
		diffMarksOf.codes = append(diffMarksOf.codes, codeRow{at: len(out) + 1, hunk: -1, path: f.path, file: true})
		for _, t := range byPath[f.path] {
			if t.MarkOnly {
				continue
			}
			if t.Note > 0 && t.Outdated { // (a note whose code's gone: as it was, see worknotes.go)
				inline, at := threadWithCodeStops(t, inner, now, seen)
				card = append(card, cardRule)
				stops = append(stops, grouped(shifted(at, len(card)), &group)...)
				card = append(card, inline...)
				continue
			}
			if onFile(t) {
				inline, at := threadInlineStops(t, inner, now, seen)
				card = append(card, cardRule)
				stops = append(stops, grouped(shifted(at, len(card)), &group)...)
				card = append(card, inline...)
			}
		}
		placed := map[int]bool{} // (its threads shown on its lines, by index)
		for nth, h := range f.hunks {
			card = append(card, cardRule)
			marks.hunks = append(marks.hunks, len(out)+1+len(card)) // (past its box's top border, its rule)
			if h.in != "" {
				in := dim.Render(cut("⋯ "+h.in, inner))
				if view.marked {
					in = marks.markTexts(in, rowText{text: h.in, col: 4, room: max(inner-2, 1)})
				}
				card = append(card, in)
			}
			// Each thread after the last line it's on, its lines marked
			lines := slices.Clone(h.lines)
			if at := view.slid; at.path == f.path && at.hunk == nth && at.line < len(lines) {
				lines[at.line].show = at.at + 1
			}
			marks := make([]lipgloss.Style, len(lines))
			marked := make([]int, len(lines)) // (each line's thread's rank, see threadRank: the most pressing's color)
			after := map[int][]thread{}
			for i, t := range byPath[f.path] {
				if placed[i] {
					continue
				}
				if at := threadAt(t, lines); at >= 0 {
					placed[i] = true
					if !t.MarkOnly { // (its lines marked alone: its box spliced under them, see codeSplice)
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
			if inner >= splitMinWidth { // (side by side, see split.go)
				rows, at, codes := splitHunk(lines, marks, after, h.old, f.path, inner, now, seen, &group)
				stops = append(stops, shifted(at, len(card))...)
				for _, c := range codes {
					if view.marked {
						for i := range c.texts {
							c.texts[i].hunk = nth
						}
						rows[c.at] = diffMarksOf.markTexts(rows[c.at], c.texts...)
					}
					c.texts = nil
					c.at += len(out) + 1 + len(card) // (past its box's top border)
					c.hunk, c.path = hunk, f.path
					diffMarksOf.codes = append(diffMarksOf.codes, c)
				}
				card = append(card, rows...)
				continue
			}
			texts, lead := lineTexts(lines), codeCols(lines, true).lead()
			for k, row := range diffLines(lines, f.path, inner, plain(), true, marks) {
				if view.marked {
					t := rowText{text: texts[k], col: 2 + lead, room: max(inner-lead, 1), hunk: nth, line: k, slides: true}
					if show := lines[k].show; show > 0 {
						t.skip = slideTo(show-1, t.room)
					}
					row = diffMarksOf.markTexts(row, t)
				}
				c := codeRow{at: len(out) + 1 + len(card), hunk: hunk, path: f.path}
				if l := lines[k]; l.sign == '-' {
					c.left = lineRef{"LEFT", l.num}
				} else {
					c.right = lineRef{"RIGHT", l.num}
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
		box := cardBox(card, width)
		if e.faded {
			for k, l := range box {
				if box[k] = fade(l); view.marked { // (its mark kept)
					if id := foldOf(l); id != "" && foldOf(box[k]) == "" {
						box[k] = markFold(id, box[k])
					}
				}
			}
		}
		marks.files = append(marks.files, e.span(f, len(out), len(out)+len(box)-1))
		out = append(out, box...)
	}
	if len(entries) == 0 {
		out = emptyCard(gChangesLocal, "Nothing but noise", width)
	}
	if d.left > 0 || diffCapped(d) {
		note := "The rest left out: too long to show here"
		if d.left > 0 {
			note = fmt.Sprintf("%d more files left out", d.left)
		}
		out = append(out, "", dim.Render(note+" (t: nvim there, o: on GitHub)"))
	}
	return out, all, marks
}

// threadAt: where in lines (a hunk's) t ends, its last line ("-1": not
// there, or outdated): on the new code, a line of it (added, kept); on the
// old (LEFT), a removed one
func threadAt(t thread, lines []diffLine) int {
	if t.Outdated || t.Line <= 0 {
		return -1
	}
	for i, l := range lines {
		if l.num == t.Line && onSide(t, l) {
			return i
		}
	}
	return -1
}

// onFile: whether t is on the whole file, not on lines of it
func onFile(t thread) bool { return t.Line <= 0 && !t.Outdated }

// onSide: whether l is of t's side's code (see threadAt)
func onSide(t thread, l diffLine) bool {
	if t.Side == "LEFT" {
		return l.sign == '-'
	}
	return l.sign != '-'
}

// markThread: the lines t is on marked, from its start (a single line's:
// its line) to at, its last; of its side's code (the other's, between,
// passed over). Their indexes
func markThread(t thread, lines []diffLine, at int) []int {
	start := t.Start
	if start <= 0 || start > t.Line {
		start = t.Line
	}
	var on []int
	for k := at; k >= 0; k-- {
		if !onSide(t, lines[k]) {
			continue
		}
		if lines[k].num < start {
			break
		}
		lines[k].mark = true
		on = append(on, k)
	}
	return on
}

// threadBar: the color of t's bar, along it and its lines: the accent, a
// resolved one's dimmed (what waits on me: its row's count tells)
func threadBar(t thread) lipgloss.Style {
	if t.Resolved && !t.Draft || t.NoteSent {
		return dim
	}
	return accent
}

// threadRank: how pressing t is, its color the one of the lines it shares
// with others: open, then a draft, then resolved
func threadRank(t thread) int {
	switch {
	case t.Draft, t.Note > 0 && !t.NoteSent:
		return 2
	case t.NoteSent:
		return 1
	case t.Resolved:
		return 1
	}
	return 3
}

// threadWithCodeStops: t with the code it's on: where it is, its code (as
// the Code tab's cards show code, its lines marked as its bar), then it
// (see threadInlineStops), its comments' stops. The Discussion tab's
// threads, the Code tab's it can't place on its lines
func threadWithCodeStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	where := threadWhere(t)
	if t.Outdated {
		where += " · outdated"
	}
	out := []string{dim.Render(cutLeft(where, width))}
	code := hunkLines(t)
	marks := make([]lipgloss.Style, len(code))
	for i := range marks {
		marks[i] = threadBar(t)
	}
	out = append(out, diffLines(code, t.Path, width, plain(), true, marks)...)
	inline, stops := threadInlineStops(t, width, now, seen)
	return append(out, inline...), shifted(stops, len(out))
}

// threadWhere: where t is: its file, its line (its lines, from Start)
func threadWhere(t thread) string {
	switch {
	case t.Start > 0 && t.Start < t.Line:
		return fmt.Sprintf("%s:%d-%d", t.Path, t.Start, t.Line)
	case t.Line > 0:
		return fmt.Sprintf("%s:%d", t.Path, t.Line)
	}
	return t.Path
}

// allDimmed: lines, each faint throughout (what's sending, see sending)
func allDimmed(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = dimmed(l)
	}
	return out
}

// sending: whether t is my draft written here, not yet taken by GitHub
// (shown at once, see draftLines: no id of its own yet), or edited here
// (see saveEdit)
func sending(t thread) bool { return t.Draft && t.Mine && t.Comment == "" && t.ID == "" || t.Sending }

// threadInlineStops: t, in its file's card under its lines, told apart from the
// code it's on: a bar along it in its color (see threadBar; a terminal
// draws ▎ unbroken, line to line), beside it a card (dim edges, as a file's): the thread's state and author atop,
// ruled off, its comments (see threadTalk), each reply's author ruled off
// as well, those left on GitHub told last; a resolved one's, its head alone,
// dimmed. A stop on each of its comments (its head, its lines; a resolved
// one's: its line), their frame inside its card (see stop). Mine not yet
// taken by GitHub (see sending): its card dashed
func threadInlineStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	bar, state := threadBar(t), threadBar(t).Render(gThread+" open")
	switch {
	case t.Draft:
		state = accent.Render(gDraftComment + " draft")
	case t.Resolved: // (unfolded, see thread.Unfolded)
		state = dim.Render(gThread + " resolved")
	}
	// The card: width-2 wide, beside the bar; each head (the first's, its
	// state before its author: not told again in it) ruled off on its row
	card := max(width-2, 6)
	inner := card - 4
	lead := bar.Render("▎") + " "
	across, side := "─", "│"
	if sending(t) { // (dashed, as its box was: see dashedCard)
		across, side = "┄", "┆"
	}
	row := func(l string) string {
		return lead + dim.Render(side) + " " + pad(cut(l, inner), inner) + " " + dim.Render(side)
	}
	top, bottom := lead+dim.Render("╭"+strings.Repeat(across, card-2)+"╮"), lead+dim.Render("╰"+strings.Repeat(across, card-2)+"╯")
	if t.Resolved && !t.Unfolded { // (its head alone, dimmed)
		said := ""
		if n := t.Replies + 1; n > 1 {
			said = fmt.Sprintf(" · %d comments", n)
		}
		return []string{top, row(dim.Render(gThread + " resolved · " + t.Author + said)), bottom}, []stop{threadStop(t, 0, 1, 2, 3, 1)}
	}
	rule := lead + dim.Render("├"+strings.Repeat(across, card-2)+"┤")
	out := []string{top}
	room := inner
	if t.Note > 0 { // (a note's: its glyph before its text, no head)
		room = max(inner-3, 1)
	}
	talk, more := threadTalk(t, hunkLines(t), room, now, seen) // (its code: its suggestions', see markdownIn)
	var stops []stop
	for i, s := range talk {
		from := len(out)
		lines := s.lines
		if i == 0 && t.Note > 0 { // (mine, here alone: no head, its glyph before its text, sent: all of it dimmed)
			glyph := accent.Render(gAnnotation + "  ")
			if t.NoteSent {
				lines, glyph = allDimmed(lines), dim.Render(gAnnotation+"  ")
			}
			lines = slices.Clone(lines)
			for k, l := range lines {
				lead := "   "
				if k == 0 {
					lead = glyph
				}
				lines[k] = lead + l
			}
		} else if i == 0 && sending(t) { // (its state alone: mine, just now, see dashedCard; all of it dimmed, GitHub's answer awaited)
			out = append(out, row(dim.Render(gSending+" sending…")), rule)
			lines = allDimmed(lines)
		} else if i == 0 {
			out = append(out, row(ackedHead(headReactions(state+dim.Render(" · ")+authorName(t.Author, false)+dim.Render(since(t.At, now)), t.Reactions)+newSince(t.At, seen, t.Mine), t.Acked && !t.Draft, inner)), rule)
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

// diffCapped: whether d's lines were cut at diffMaxLines
func diffCapped(d *rowDiff) bool {
	n := 0
	for _, f := range d.files {
		for _, h := range f.hunks {
			n += len(h.lines)
		}
	}
	return n >= diffMaxLines
}

// diffThreads: r's review threads, as its details tell (none fetched yet,
// local work: none)
func (m *model) diffThreads(r *board.Row) []thread {
	if workDiff(r) { // (its notes, see worknotes.go)
		return m.noteThreads(r, tabDiff)
	}
	if det := m.details[detailKey(r)]; det != nil {
		return unfolded(det.Threads, m.talkOpen())
	}
	return nil
}

// diffContent: the Code tab's lines, r's (fetching meanwhile: said so;
// failed: why, unless fetched once already: that shown)
func (m *model) diffContent(r *board.Row, width int) []string {
	d := m.diffs[diffKey(r)]
	m.paneHunks, m.paneFiles = nil, nil // (its own, once built: see diffBuilt)
	switch {
	case d == nil:
		from := "GitHub"
		if workDiff(r) {
			from = filepath.Base(r.Dir)
		}
		return underCard([]string{m.spin.View() + " " + blue.Render("fetching its diff from "+from)}, width)
	case d.err != "" && len(d.files) == 0: // (failed again, fetched once: what was, meanwhile)
		return underCard(wrap(d.err, width-4, red), width)
	}
	threads := append(m.diffThreads(r), m.lineMarks(r, tabDiff)...)
	return m.diffBuilt(r, tabDiff, width, d, threads, m.codeView(r))
}
