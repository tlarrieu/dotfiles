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
// setRows). Each file a card (see diffTab): its path (renamed: from what),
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
	unpushed bool // pending work's (see pending.go): its branch never pushed, all of it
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
// branch never pushed, its Pending tab showing it: none either
func (m *model) codeShown(r *board.Row) bool {
	d := m.diffs[diffKey(r)]
	if p := m.pendingOf(r); p != nil && p.unpushed && m.pendingShown(r) { // (its branch never pushed: all of it in its Pending tab)
		return false
	}
	return workDiff(r) && d != nil && (d.err != "" || len(d.files)+d.left > 0)
}

// diffCount: the Code tab's pill's count, its files (" 3"; not fetched
// yet: "")
func (m *model) diffCount(r *board.Row) string {
	if d := m.diffs[diffKey(r)]; d != nil && d.err == "" && !d.at.IsZero() {
		return fmt.Sprintf(" %d", len(d.files)+d.left)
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
		seed = m.seedNoise(pr.Repo) // (its noise known, first seen: see noise.go)
	}
	return tea.Batch(seed, func() tea.Msg {
		out, err := sh(fn, args...)
		if err != nil {
			why := "Could not fetch it from GitHub: "
			if fn == "work_diff" {
				why = "git diff failed: "
			}
			return diffMsg{key: key, err: why + firstLine(cmp.Or(out, err.Error()))}
		}
		return diffMsg{key: key, d: parseDiff(out)}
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
			f.hunks = append(f.hunks, diffHunk{in: strings.TrimSpace(in)})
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

// diffTab: d's files, width wide: a card each (as the Discussion tab's),
// its path and counts over a rule, its hunks a rule apart, each under what
// it's in (git's hunk header, when it tells), on no code background (but
// what's added, removed), a rule between their numbers and their code. The
// review threads on its lines under the last of them (see threadInlineStops),
// those lines marked as its bar; those this diff doesn't show the lines of
// (outdated, say), last in its card, the code they're on with them (see
// threadWithCodeStops) (seen: as the
// Discussion tab's, what's new marked)
func diffTab(d *rowDiff, threads []thread, width int, now, seen time.Time) []string {
	lines, _ := diffTabStops(d, threads, width, now, seen, codeView{})
	return lines
}

// codeView: how the Code tab shows a pull request's files: its noise
// (nil: none, see noise.go) last, faded, or hidden
type codeView struct {
	noise     func(path string) bool
	hideNoise bool
}

// codeView: r's (see noise.go)
func (m *model) codeView(r *board.Row) codeView {
	_, hidden := m.noiseHidden[detailKey(r)]
	return codeView{noise: m.prNoise(r), hideNoise: hidden}
}

// noiseOrder: d's files as view shows them, by index: those I read, then
// the noise (one with a thread on it: read, in its place), unless hidden
// (hidden: their count)
func noiseOrder(d *rowDiff, threads []thread, view codeView) (order []int, noisy map[int]bool, hidden int) {
	talked := map[string]bool{}
	for _, t := range threads {
		talked[t.Path] = true
	}
	noisy = map[int]bool{}
	var noise []int
	for i, f := range d.files {
		if view.noise != nil && !talked[f.path] && (view.noise(f.path) || f.from != "" && view.noise(f.from)) {
			noisy[i] = true
			noise = append(noise, i)
			continue
		}
		order = append(order, i)
	}
	if view.hideNoise {
		return order, noisy, len(noise)
	}
	return append(order, noise...), noisy, 0
}

// diffTabStops: diffTab, a stop on each comment of its threads (see stop),
// its files as view has them
func diffTabStops(d *rowDiff, threads []thread, width int, now, seen time.Time, view codeView) ([]string, []stop) {
	if len(d.files) == 0 {
		return emptyCard(gChangesLocal, "No changes", width), nil
	}
	order, noisy, hidden := noiseOrder(d, threads, view)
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
	for _, i := range order {
		f := d.files[i]
		counts := green.Render(fmt.Sprintf("+%d", f.add)) + " " + red.Render(fmt.Sprintf("−%d", f.del))
		if f.note != "" {
			counts += dim.Render(" · " + f.note)
		}
		// Its path cut from the left (its file name kept), its counts in a
		// cell of their own at the end (see cardCell)
		room := max(inner-w(counts)-3, 1)
		name := bold.Render(cutLeft(f.path, room))
		if f.from != "" {
			name = cutLeft(dim.Render(f.from+" → ")+name, room)
		}
		card := []string{name + cardCell + counts}
		placed := map[int]bool{} // (its threads shown on its lines, by index)
		for _, h := range f.hunks {
			card = append(card, cardRule)
			if h.in != "" {
				card = append(card, dim.Render(cut("⋯ "+h.in, inner)))
			}
			// Each thread after the last line it's on, its lines marked
			lines := slices.Clone(h.lines)
			marks := make([]lipgloss.Style, len(lines))
			marked := make([]int, len(lines)) // (each line's thread's rank, see threadRank: the most pressing's color)
			after := map[int][]thread{}
			for i, t := range byPath[f.path] {
				if placed[i] {
					continue
				}
				if at := threadAt(t, lines); at >= 0 {
					placed[i] = true
					after[at] = append(after[at], t)
					for _, k := range markThread(t, lines, at) {
						if rank := threadRank(t); rank > marked[k] {
							marked[k], marks[k] = rank, threadBar(t)
						}
					}
				}
			}
			for k, row := range diffLines(lines, f.path, inner, plain(), true, marks) {
				card = append(card, row)
				for _, t := range after[k] {
					inline, at := threadInlineStops(t, inner, now, seen)
					stops = append(stops, grouped(shifted(at, len(card)), &group)...)
					card = append(card, inline...)
				}
			}
		}
		var elsewhere []string
		var away []stop
		for i, t := range byPath[f.path] {
			if !placed[i] {
				elsewhere = append(elsewhere, cardRule)
				lines, at := threadWithCodeStops(t, inner, now, seen)
				away = append(away, grouped(shifted(at, len(elsewhere)), &group)...)
				elsewhere = append(elsewhere, lines...)
			}
		}
		if len(elsewhere) > 0 {
			card = append(card, cardRule, dim.Render("Not on these lines"))
			stops = append(stops, shifted(away, len(card)-1)...) // (its first rule dropped)
			card = append(card, elsewhere[1:]...)
		}
		all = append(all, boxed(stops, len(out))...)
		stops = nil
		box := cardBox(card, width)
		if noisy[i] {
			for k, l := range box {
				box[k] = fade(l)
			}
		}
		out = append(out, box...)
	}
	if len(order) == 0 {
		out = emptyCard(gChangesLocal, "Nothing but noise", width)
	}
	if hidden > 0 {
		out = append(out, "", dim.Render(plural(hidden, "file")+" hidden as noise (h shows them)"))
	}
	if d.left > 0 || diffCapped(d) {
		note := "The rest left out: too long to show here"
		if d.left > 0 {
			note = fmt.Sprintf("%d more files left out", d.left)
		}
		out = append(out, "", dim.Render(note+" (db, or o on GitHub)"))
	}
	return out, all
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
	if t.Resolved && !t.Draft {
		return dim
	}
	return accent
}

// threadRank: how pressing t is, its color the one of the lines it shares
// with others: open, then a draft, then resolved
func threadRank(t thread) int {
	switch {
	case t.Draft:
		return 2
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

// threadInlineStops: t, in its file's card under its lines, told apart from the
// code it's on: a bar along it in its color (see threadBar; a terminal
// draws ▎ unbroken, line to line), beside it a card (dim edges, as a file's): the thread's state and author atop,
// ruled off, its comments (see threadTalk), each reply's author ruled off
// as well, those left on GitHub told last; a resolved one's, its head alone,
// dimmed. A stop on each of its comments (its head, its lines; a resolved
// one's: its line), their frame inside its card (see stop)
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
	row := func(l string) string {
		return lead + dim.Render("│") + " " + pad(cut(l, inner), inner) + " " + dim.Render("│")
	}
	top, bottom := lead+dim.Render("╭"+strings.Repeat("─", card-2)+"╮"), lead+dim.Render("╰"+strings.Repeat("─", card-2)+"╯")
	if t.Resolved && !t.Unfolded { // (its head alone, dimmed)
		said := ""
		if n := t.Replies + 1; n > 1 {
			said = fmt.Sprintf(" · %d comments", n)
		}
		return []string{top, row(dim.Render(gThread + " resolved · " + t.Author + said)), bottom}, []stop{threadStop(t, 0, 1, 2, 3, 1)}
	}
	rule := lead + dim.Render("├"+strings.Repeat("─", card-2)+"┤")
	out := []string{top}
	talk, more := threadTalk(t, hunkLines(t), inner, now, seen) // (its code: its suggestions', see markdownIn)
	var stops []stop
	for i, s := range talk {
		from := len(out)
		if i == 0 {
			out = append(out, row(ackedHead(headReactions(state+dim.Render(" · ")+authorName(t.Author, false)+dim.Render(since(t.At, now)), t.Reactions)+newSince(t.At, seen, t.Mine), t.Acked && !t.Draft, inner)), rule)
		} else {
			out = append(out, rule, row(s.head), rule)
			from++
		}
		for _, l := range s.lines {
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

// diffContent: the Code tab's lines, r's (fetching meanwhile: said so;
// failed: why, unless fetched once already: that shown)
func (m *model) diffContent(r *board.Row, width int) []string {
	d := m.diffs[diffKey(r)]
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
	var threads []thread // (its review threads, as its details tell: none fetched yet, none)
	if det := m.details[detailKey(r)]; det != nil && !workDiff(r) {
		threads = unfolded(det.Threads, m.talkOpen())
	}
	return m.tabStops(r.Key, tabDiff, width, func() ([]string, []stop) { return diffTabStops(d, threads, width, m.now, m.lookSince, m.codeView(r)) })
}
