package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Searched as the diff has it: no numbers, no signs, a split line found
// once. A line too long is found past where it's cut. Noise hidden: counted,
// not gone to.

// rowText: a text of a row, as searched: its column in its card, how many
// runes are left out before what's shown.
type rowText struct {
	text       string
	col, room  int
	skip       int
	hunk, line int
	slides     bool
	again      bool
	right      bool
}

// slid: a line shown from further on; path "": none.
type slid struct {
	path           string
	hunk, line, at int
}

func (s slid) id() string { return fmt.Sprintf("cut:%d:%d:%d", s.hunk, s.line, s.at) }

func slidOf(path, id string) slid {
	s := slid{path: path}
	if n, _ := fmt.Sscanf(id, "cut:%d:%d:%d", &s.hunk, &s.line, &s.at); n != 3 || path == "" {
		return slid{}
	}
	return s
}

// slideTo: the runes to leave out so that rune at shows a third of the way
// in.
func slideTo(at, room int) int { return max(at-room/3, 0) }

// slidTo: the runes of text, l's as drawn, left out in room cells. Written to
// since it slid, it may be shorter: from its start again
func (l diffLine) slidTo(text string, room int) int {
	if at := l.show - 1; at >= 0 && at < utf8.RuneCountInString(text) {
		return slideTo(at, room)
	}
	return 0
}

const textMark = "text"

func (m *diffMarks) markTexts(row string, texts ...rowText) string {
	m.texts = append(m.texts, texts)
	return markFold(textMark+strconv.Itoa(len(m.texts)-1), row)
}

func tailSkip(s string, room int) int {
	r := []rune(s)
	if w(s) <= room {
		return 0
	}
	skip, wide := len(r), 0
	for skip > 0 && wide+w(string(r[skip-1])) <= room-1 {
		skip--
		wide += w(string(r[skip]))
	}
	return skip
}

// headText: a file's head as searched; a rename's from-path too.
func (f diffFile) headText() string {
	if f.from != "" {
		return f.from + " → " + f.path
	}
	return f.path
}

// occurrences: by runes; matches don't overlap.
func occurrences(text, q string) []int {
	if !smartCase(q) {
		text, q = lowerRunes(text), lowerRunes(q)
	}
	var at []int
	runes := 0 // before from
	for from := 0; q != ""; {
		i := strings.Index(text[from:], q)
		if i < 0 {
			break
		}
		runes += utf8.RuneCountInString(text[from : from+i])
		at = append(at, runes)
		runes += utf8.RuneCountInString(q)
		from += i + len(q)
	}
	return at
}

// textHits: q's matches in a line's texts: those in sight, and those cut
// (folded).
func textHits(l searchLine, line int, texts []rowText, q string, shown string) (hits, glow []hit) {
	size := len([]rune(q))
	rune_ := func(col int) int {
		at := 0
		for i, r := range l.text {
			if at >= col {
				return i
			}
			at += ansi.StringWidth(string(r))
		}
		return len(l.text)
	}
	for _, t := range texts {
		r := []rune(t.text)
		lead := b2i(t.skip > 0)
		seen := t.room
		if lead+w(string(r[t.skip:])) > t.room {
			seen--
		}
		upTo, cells := t.skip, lead // measured so far; past what's seen: no further
		for _, o := range occurrences(t.text, q) {
			h := hit{spans: []hitSpan{{line: line}}, right: t.right}
			id := ""
			if t.slides {
				id = slid{hunk: t.hunk, line: t.line, at: o}.id()
			}
			in := false
			if o >= t.skip && cells <= seen {
				cells += w(string(r[upTo:o]))
				upTo = o
				from := cells
				to := from + w(string(r[o:o+size]))
				if in = to <= seen; in {
					h.spans[0].from, h.spans[0].to = rune_(t.col+from), rune_(t.col+to)
				}
			}
			switch {
			case t.again:
				if in {
					glow = append(glow, h)
				}
				continue
			case id != "" && (!in || id == shown):
				h.fold, h.closed = id, !in
			}
			hits = append(hits, h)
		}
	}
	return hits, glow
}

func (m *model) diffShown() (*board.Row, *rowDiff) {
	r := m.selected()
	if r == nil {
		return nil, nil
	}
	return r, m.tabDiffOf(r, m.shownTab())
}

func (m *model) searchesDiff() bool {
	t := m.shownTab()
	return m.search.searching() != "" && codeTab(t)
}

// searchFile: the file the search opened beside the list; "" none.
func (m *model) searchFile() string {
	if s := &m.search; s.openOn == m.searchTab() {
		return s.openFile
	}
	return ""
}

func (m *model) searchView(view codeView) codeView {
	view.marked = m.searchesDiff()
	view.open = m.searchFile()
	view.slid = slidOf(m.search.slidIn, m.searchOpen())
	return view
}

func (m *model) focusPath() string {
	if m.focused() && m.focusAt >= 0 && m.focusAt < len(m.focusSpans) {
		return m.focusSpans[m.focusAt].path
	}
	return ""
}

// diffFolds: the resolved threads, on their stops' lines.
func (m *model) diffFolds(q string) []fold {
	if !codeTab(m.shownTab()) {
		return nil
	}
	byID := map[string]thread{}
	for _, t := range m.diffThreads(m.selected(), m.shownTab()) {
		if t.Resolved && t.ID != "" {
			byID[t.ID] = t
		}
	}
	var folds []fold
	open := m.talkOpen()
	for _, st := range m.paneStops {
		t, ok := byID[st.fold]
		if !ok {
			continue
		}
		if n := len(folds); n > 0 && folds[n-1].id == st.fold {
			folds[n-1].to = st.to - m.paneDrop
			continue
		}
		folds = append(folds, fold{id: st.fold, from: st.from - m.paneDrop, to: st.to - m.paneDrop, n: m.threadMatches(t, q), open: st.fold == open})
	}
	return folds
}

func (m *model) threadMatches(t thread, q string) int {
	t.Unfolded = true
	lines, _ := threadInlineStops(t, wide, m.now, time.Time{})
	return matchesIn(lines, q)
}

const wide = 100 // wrapped or not, found the same

// matchesIn: lines: wide ones
func matchesIn(lines []string, q string) int { return len(findAll(searchLines(lines, wide), q)) }

func searchLines(lines []string, width int) []searchLine {
	out := make([]searchLine, len(lines))
	for i, l := range lines {
		out[i] = newSearchLine(l, width)
	}
	return out
}

func codeMatches(f diffFile, q string) int {
	n := len(occurrences(f.headText(), q))
	for _, h := range f.hunks {
		n += len(occurrences(h.in, q))
		for _, l := range lineTexts(h.lines) {
			n += len(occurrences(l, q))
		}
	}
	return n
}

func (m *model) talkMatches(f diffFile, threads []thread, q string) int {
	n := 0
	placed := map[int]bool{}
	for _, h := range f.hunks {
		for i, t := range threads {
			if !placed[i] && !t.MarkOnly && !onFile(t) && threadAt(t, h.lines) >= 0 {
				placed[i] = true
				n += m.threadMatches(t, q)
			}
		}
	}
	for _, t := range threads {
		switch {
		case t.MarkOnly:
		case t.Note > 0 && t.Outdated:
			lines, _ := threadWithCodeStops(t, wide, m.now, time.Time{})
			n += matchesIn(lines, q)
		case onFile(t):
			n += m.threadMatches(t, q)
		}
	}
	return n
}

// diffCounts: each file's matches by path. Cached with the diff; threads'
// until they change.
func (m *model) diffCounts(r *board.Row, d *rowDiff, q string) map[string]int {
	s := &m.search
	k := diffCountKey{d, foldsKey{r.Key, q, m.gen}}
	if s.diffFor == k {
		return s.diffCounts
	}
	threads := map[string][]thread{}
	for _, t := range m.diffThreads(r, m.shownTab()) {
		threads[t.Path] = append(threads[t.Path], t)
	}
	if code := (diffCountKey{d, foldsKey{r.Key, q, 0}}); s.codeFor != code || len(s.codeCounts) != len(d.files) {
		s.codeFor, s.codeCounts = code, make([]int, len(d.files))
		for i, f := range d.files {
			s.codeCounts[i] = codeMatches(f, q)
		}
	}
	s.diffFor, s.diffCounts = k, map[string]int{}
	for i, f := range d.files {
		s.diffCounts[f.path] = s.codeCounts[i] + m.talkMatches(f, threads[f.path], q)
	}
	return s.diffCounts
}

type diffCountKey struct {
	d *rowDiff
	foldsKey
}

// The lines of matches in files not shown: before the one that is, after it
const (
	lineBefore = -1
	lineAfter  = 1 << 30
)

func (m *model) diffHits(r *board.Row, d *rowDiff, lines []searchLine, q string) (hits, glow []hit) {
	s := &m.search
	counts := m.diffCounts(r, d, q)
	texts := m.tabCache.marks.texts
	drawn := findAll(lines, q)
	var all []hit
	at := 0
	for i, l := range lines {
		k, ok := strings.CutPrefix(l.fold, textMark)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(k)
		if err != nil || n >= len(texts) {
			continue
		}
		for at < len(drawn) && drawn[at].spans[0].line < i {
			all = append(all, drawn[at])
			at++
		}
		h, g := textHits(l, i, texts[n], q, m.searchOpen())
		all, glow = append(all, h...), append(glow, g...)
	}
	all = append(all, drawn[at:]...)
	folds := m.diffFolds(q)
	all, more := withFolds(all, folds)
	glow = append(glow, more...)
	for i := range all { // a cut line's: found again as folds are
		if all[i].fold == "" {
			all[i].k = 0
		}
	}
	closed := func(path string, line int) {
		for range counts[path] {
			hits = append(hits, hit{spans: []hitSpan{{line: line}}, file: path, closed: true, shut: true})
		}
	}
	hidden := m.drawnNoise
	if m.focused() {
		hidden = m.focusNoise
		here := m.focusPath()
		ranged := m.lineOn() && m.lines.anchor >= 0 // a range: of this file alone
		past := here == ""
		for _, f := range m.focusSpans {
			switch {
			case f.path == here:
				past = true
				for _, h := range all {
					if len(m.paneFiles) > 0 && h.spans[0].line > m.paneFiles[0].bottom {
						break
					}
					h.file = here
					hits = append(hits, h)
				}
			case ranged:
			case past:
				closed(f.path, lineAfter)
			default:
				closed(f.path, lineBefore)
			}
		}
	} else {
		k := 0
		for _, f := range m.paneFiles {
			for k < len(all) && all[k].spans[0].line < f.top {
				k++
			}
			if f.line {
				closed(f.path, f.top+1)
			}
			for ; k < len(all) && all[k].spans[0].line <= f.bottom; k++ {
				if h := all[k]; f.line {
					glow = append(glow, h)
				} else {
					h.file = f.path
					hits = append(hits, h)
				}
			}
		}
	}
	s.noisy, s.left = 0, d.left
	for _, f := range hidden {
		s.noisy += counts[f.path]
	}
	return hits, glow
}

// openFile: opens h's file, full screen or beside the list. Reports whether
// anything changed.
func (m *model) openFile(h hit, folding bool) bool {
	s := &m.search
	if m.focused() {
		if h.file == "" || h.file == m.focusPath() {
			return false
		}
		m.focusOnFile(h.file)
		return true
	}
	was := m.searchFile()
	switch {
	case h.shut:
		s.openFile = h.file
	case folding && was != "" && h.file != was:
		s.openFile = ""
	default:
		return false
	}
	return true
}

// focusOnFile: "" picks the first file not viewed.
func (m *model) focusOnFile(path string) {
	if r := m.selected(); r != nil {
		m.focusFiles.set(focusKey(r, m.shownTab()), path, m.now)
		m.focusSet(focusIndex(m.focusSpans, path))
		m.scroll, m.hunkJump, m.fileOn, m.hunkOn = 0, 0, "", ""
	}
}

// searchFrom: what was open when é was pressed: again so.
func (m *model) searchFrom() {
	s := &m.search
	s.open, s.openFile, s.slidIn = s.wasOpen, s.wasFile, s.wasSlid
	if s.wasFocus && m.focused() && m.focusPath() != s.wasPath {
		m.focusOnFile(s.wasPath)
	}
	if s.wasLines != nil && m.lines != nil {
		*m.lines = *s.wasLines
	}
	if s.wasTalk != nil && m.talk != nil {
		*m.talk = *s.wasTalk
	}
}

func (m *model) searchFromHere() {
	s := &m.search
	s.wasOpen, s.wasFile, s.wasSlid = m.searchOpen(), m.searchFile(), s.slidIn
	s.wasFocus, s.wasPath = m.focused(), m.focusPath()
	s.wasLines, s.wasTalk = nil, nil
	if m.lineOn() {
		c := *m.lines
		s.wasLines = &c
	}
	if m.talkOn() {
		c := *m.talk
		s.wasTalk = &c
	}
}

// cursorTo: reports whether the cursor moved, so the tab is drawn again.
func (m *model) cursorTo(h hit) bool {
	line := h.spans[0].line + m.paneDrop
	onStop := func() (stop, int) {
		for i, st := range m.paneStops {
			if st.key != "" && line >= st.from && line < st.to {
				return st, i
			}
		}
		return stop{}, -1
	}
	switch {
	case m.lineOn():
		c := m.lines
		was := *c
		if st, i := onStop(); i >= 0 && c.anchor < 0 {
			c.stop = st.key
			for k, code := range m.paneCodes {
				if code.at < st.from {
					c.at = k
				}
			}
		} else {
			for k, code := range m.paneCodes {
				if code.at >= line && !(code.file && c.anchor >= 0) {
					c.at, c.stop = k, ""
					if code.split && code.at == line {
						c.right = h.right
					}
					break
				}
			}
		}
		c.follow = false
		return *c != was
	case m.talkOn():
		st, i := onStop()
		if i < 0 || st.key == m.talk.key {
			return false
		}
		m.talk.at, m.talk.key, m.talk.open, m.talk.follow = i, st.key, st.fold, false
		return true
	}
	return false
}
