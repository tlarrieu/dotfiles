package main

import (
	"deck/board"
	"deck/ui"
	"strconv"
	"strings"
	"time"
)

// Searched as the diff has it: no numbers, no signs, a split line found
// once. A line too long is found past where it's cut. Noise hidden: counted,
// not gone to.

func (m *diffMarks) markTexts(row string, texts ...ui.RowText) string {
	m.texts = append(m.texts, texts)
	return ui.MarkFold(ui.TextMark+strconv.Itoa(len(m.texts)-1), row)
}

// headText: a file's head as searched; a rename's from-path too.
func (f diffFile) headText() string {
	if f.from != "" {
		return f.from + " → " + f.path
	}
	return f.path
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
	return m.search.Searching() != "" && codeTab(t)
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
	view.slid = ui.SlidOf(m.search.slidIn, m.searchOpen())
	return view
}

func (m *model) focusPath() string {
	if m.focused() && m.focusAt >= 0 && m.focusAt < len(m.focusSpans) {
		return m.focusSpans[m.focusAt].path
	}
	return ""
}

// diffFolds: the resolved threads, on their stops' lines.
func (m *model) diffFolds(q string) []ui.Fold {
	if !codeTab(m.shownTab()) {
		return nil
	}
	byID := map[string]thread{}
	for _, t := range m.diffThreads(m.selected(), m.shownTab()) {
		if t.Resolved && t.ID != "" {
			byID[t.ID] = t
		}
	}
	var folds []ui.Fold
	open := m.talkOpen()
	for _, st := range m.paneStops {
		t, ok := byID[st.fold]
		if !ok {
			continue
		}
		if n := len(folds); n > 0 && folds[n-1].Id == st.fold {
			folds[n-1].To = st.to - m.paneDrop
			continue
		}
		folds = append(folds, ui.Fold{Id: st.fold, From: st.from - m.paneDrop, To: st.to - m.paneDrop, N: m.threadMatches(t, q), Open: st.fold == open})
	}
	return folds
}

func (m *model) threadMatches(t thread, q string) int {
	t.Unfolded = true
	lines, _ := threadInlineStops(t, ui.Wide, m.now, time.Time{})
	return ui.MatchesIn(lines, q)
}

func codeMatches(f diffFile, q string) int {
	n := len(ui.Occurrences(f.headText(), q))
	for _, h := range f.hunks {
		n += len(ui.Occurrences(h.in, q))
		for _, l := range ui.LineTexts(h.lines) {
			n += len(ui.Occurrences(l, q))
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
			lines, _ := threadWithCodeStops(t, ui.Wide, m.now, time.Time{})
			n += ui.MatchesIn(lines, q)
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

func (m *model) diffHits(r *board.Row, d *rowDiff, lines []ui.SearchLine, q string) (hits, glow []ui.Hit) {
	s := &m.search
	counts := m.diffCounts(r, d, q)
	texts := m.tabCache.marks.texts
	drawn := ui.FindAll(lines, q)
	var all []ui.Hit
	at := 0
	for i, l := range lines {
		k, ok := strings.CutPrefix(l.Fold, ui.TextMark)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(k)
		if err != nil || n >= len(texts) {
			continue
		}
		for at < len(drawn) && drawn[at].Spans[0].Line < i {
			all = append(all, drawn[at])
			at++
		}
		h, g := ui.TextHits(l, i, texts[n], q, m.searchOpen())
		all, glow = append(all, h...), append(glow, g...)
	}
	all = append(all, drawn[at:]...)
	folds := m.diffFolds(q)
	all, more := ui.WithFolds(all, folds)
	glow = append(glow, more...)
	for i := range all { // a cut line's: found again as folds are
		if all[i].Fold == "" {
			all[i].K = 0
		}
	}
	closed := func(path string, line int) {
		for range counts[path] {
			hits = append(hits, ui.Hit{Spans: []ui.HitSpan{{Line: line}}, File: path, Closed: true, Shut: true})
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
					if len(m.paneFiles) > 0 && h.Spans[0].Line > m.paneFiles[0].bottom {
						break
					}
					h.File = here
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
			for k < len(all) && all[k].Spans[0].Line < f.top {
				k++
			}
			if f.line {
				closed(f.path, f.top+1)
			}
			for ; k < len(all) && all[k].Spans[0].Line <= f.bottom; k++ {
				if h := all[k]; f.line {
					glow = append(glow, h)
				} else {
					h.File = f.path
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
func (m *model) openFile(h ui.Hit, folding bool) bool {
	s := &m.search
	if m.focused() {
		if h.File == "" || h.File == m.focusPath() {
			return false
		}
		m.focusOnFile(h.File)
		return true
	}
	was := m.searchFile()
	switch {
	case h.Shut:
		s.openFile = h.File
	case folding && was != "" && h.File != was:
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
func (m *model) cursorTo(h ui.Hit) bool {
	line := h.Spans[0].Line + m.paneDrop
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
						c.right = h.Right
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
