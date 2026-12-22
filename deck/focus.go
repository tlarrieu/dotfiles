package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// A file at a time: full screen, a diff's tab (Code, Pending) shows one
// file of it, built as the whole (see codeView.focus: specs in full after
// their code, viewed files in full too), cut to its card (its hunks, its
// comments' stops with it: þ ß, comment mode in it alone), the next one
// told under it. Its files in the layout's order, viewed ones skipped:
// ctrl+n ctrl+p the next, previous one, at its top; þ ß within it only
// (past its last hunk, before its first: nothing). ctrl+k: from code to its first spec, from
// a spec to its code; ctrl+t: any of them picked (its noise hidden too,
// shown again so). w: the file viewed, the next one shown (none left: a
// card saying so). The file shown kept by pull request (see focusMarks;
// first: the first not viewed). Beside the list: all of them, as ever,
// the window on the file shown as full screen's left (the hunk it was on
// in sight); full screen from there, scrolled: the file atop it shown

// focusMarks: the file shown by pull request (see focusKey), since when;
// kept across runs as prMarks are (file "": not kept, tests), a line
// each (its key, when, its path)
type focusMarks struct {
	file string
	at   map[string]focusMark
}

type focusMark struct {
	path string
	at   time.Time
}

// loadFocusMarks: the files shown kept in file (none: none)
func loadFocusMarks(file string) focusMarks {
	f := focusMarks{file: file, at: map[string]focusMark{}}
	readMarks(file, func(key, a, path string) {
		if at, err := strconv.ParseInt(a, 10, 64); err == nil {
			f.at[key] = focusMark{path, time.Unix(at, 0)}
		}
	})
	return f
}

func (f focusMarks) get(key string) string { return f.at[key].path }

// set: the file shown for key ("": none, the first not viewed), the file
// written over at once (a tab or a line break in a path: not kept)
func (f *focusMarks) set(key, path string, now time.Time) {
	if f.at == nil {
		f.at = map[string]focusMark{}
	}
	if path == "" {
		delete(f.at, key)
	} else {
		f.at[key] = focusMark{path, now}
	}
	if f.file == "" {
		return
	}
	var lines []string
	for k, at := range f.at {
		if now.Sub(at.at) < prMarkKeep && !strings.ContainsAny(k+at.path, "\t\n") {
			lines = append(lines, fmt.Sprintf("%s\t%d\t%s", k, at.at.Unix(), at.path))
		}
	}
	writeMarks(f.file, lines)
}

// focusKey: what r's file shown on tab is kept by: its pull request's,
// on its Code tab; else its row's and tab's
func focusKey(r *board.Row, tab int) string {
	if tab == tabDiff && !workDiff(r) {
		return detailKey(r)
	}
	return r.Key + "\x00" + itoa(tab)
}

// focused: whether a file at a time shows, as drawn last (full screen,
// a diff's tab, its files known)
func (m *model) focused() bool {
	t := m.shownTab()
	return m.full() && (t == tabDiff || t == tabPending) && m.focusTab != "" && m.focusTab == m.hunkTab()
}

// focusIndex: the file shown among spans: path's, else the first not
// viewed (-1: all of them viewed)
func focusIndex(spans []fileSpan, path string) int {
	for i, s := range spans {
		if s.path == path {
			return i
		}
	}
	for i, s := range spans {
		if !s.viewed {
			return i
		}
	}
	return -1
}

// focusSwitch: as r's diff on tab is drawn, full screen since it was
// last (or no more), the window on the same file: full screen, the one
// atop beside the list (scrolled: else the one kept), its hunk; beside
// it, the one shown full screen, its hunk in sight
func (m *model) focusSwitch(r *board.Row, tab int) {
	on, full := m.hunkTab(), m.full()
	was := on == m.drawnTab && full != m.drawnFull
	m.drawnTab, m.drawnFull = on, full
	if !was {
		return
	}
	at, k := spanAt(m.drawnSpans, m.drawnHunks, m.drawnScroll)
	marked := false
	if full && m.hunkOn == on && m.hunkScroll == m.drawnScroll { // (a hunk marked: its file, atop or not, a file at the bottom)
		if a, h := hunkSpan(m.drawnSpans, m.drawnHunks, m.hunkWas); a >= 0 {
			at, k, marked = a, h, true
		}
	}
	if at < 0 || full && m.drawnScroll <= 0 && !marked {
		m.scroll = 0
		return
	}
	path := m.drawnSpans[at].path
	if full {
		m.focusFiles.set(focusKey(r, tab), path, m.now)
	}
	m.scroll, m.hunkOn, m.fileOn = 0, "", ""
	m.fileJump, m.fileHunk = path, k+1
}

// hunkSpan: the file of spans the hunk marked at line h is in (as drawn:
// a line up maybe, see shiftedLines), its index among its file's hunks
// (-1: none)
func hunkSpan(spans []fileSpan, hunks []int, h int) (file, hunk int) {
	for i, f := range spans {
		if h <= f.top || h >= f.bottom {
			continue
		}
		hunk = -1
		for _, x := range hunks {
			if x > f.top && x < f.bottom && x <= h+1 {
				hunk++
			}
		}
		return i, hunk
	}
	return -1, -1
}

// spanAt: the file atop a window scrolled so (-1: none), the hunk of it
// it's on (its index among its file's; -1: its top, none)
func spanAt(spans []fileSpan, hunks []int, scroll int) (file, hunk int) {
	file, hunk = -1, -1
	for i, f := range spans {
		if f.bottom > scroll {
			file = i
			break
		}
	}
	if file < 0 {
		return -1, -1
	}
	f := spans[file]
	for _, h := range hunks {
		if h > f.top && h < f.bottom && h <= scroll+hunkTop {
			hunk++
		}
	}
	return file, hunk
}

// focusOn: lines, r's diff on tab built whole (its stops, its marks), cut
// to the file shown (the last: what's left out told after it, if any);
// the next one, its place among them told at the pane's bottom (see
// focusFoot); its hunks, its files, its stops those the pane has. All of
// them viewed: a card saying so
func (m *model) focusOn(r *board.Row, tab int, lines []string, stops []stop, marks diffMarks, width int) []string {
	m.focusTab, m.focusSpans, m.focusNoise, m.focusHunks, m.focusAt = m.hunkTab(), marks.files, marks.hidden, marks.hunks, -1
	m.focusCodes = marks.codes
	m.drawnSpans, m.drawnHunks = nil, nil
	if len(marks.files) == 0 { // (no changes, nothing but noise: as it is)
		return lines
	}
	at := focusIndex(marks.files, m.focusFiles.get(focusKey(r, tab)))
	m.focusSet(at)
	if at < 0 {
		m.paneStops = nil
		return append(emptyCard(gViewed, fmt.Sprintf("All %d files viewed", len(marks.files)), width),
			"", dim.Render(" ctrl+p the last one · ctrl+t any of them"))
	}
	f := marks.files[at]
	out := append([]string(nil), lines[f.top:f.bottom+1]...)
	m.paneFoot = m.focusFoot(at, width)
	if at == len(marks.files)-1 {
		out = append(out, lines[f.bottom+1:]...)
	}
	m.drawnSpans, m.drawnHunks = m.paneFiles, m.paneHunks
	if tab == tabDiff || tab == tabPending {
		var in []stop
		for _, s := range stops {
			if s.from >= f.top && s.from <= f.bottom {
				in = append(in, s)
			}
		}
		m.paneStops = shifted(slices.Clone(in), -f.top)
	}
	return out
}

// focusFoot: the card at the pane's bottom, the at-th file shown, as a
// file's head (see diffTabHunks): gNextFile before the next file ctrl+n shows
// (or that it's the last); at its end, its place among them in a cell
// (viewed ones told, its own marked)
func (m *model) focusFoot(at, width int) []string {
	viewed := 0
	for _, s := range m.focusSpans {
		viewed += b2i(s.viewed)
	}
	place := fmt.Sprintf("%d/%d", at+1, len(m.focusSpans))
	if viewed > 0 {
		place += dim.Render(fmt.Sprintf(" · %d viewed", viewed))
	}
	if m.focusSpans[at].viewed {
		place = green.Render(gViewed+" ") + place
	}
	mark := dim.Render(gNextFile+" ") + " "
	line := mark + dim.Render("The last file") + cardCell + place
	for _, s := range m.focusSpans[at+1:] {
		if !s.viewed {
			room := max(width-4-w(mark)-(w(place)+3), 1) // (its cell's, a space each side and an edge)
			line = mark + cutLeft(s.path, room) + cardCell + place
			break
		}
	}
	return cardBox([]string{line}, width)
}

// focusSet: the at-th file of those drawn last shown (-1: none), its
// hunks, its card the pane's at once (keys before the pane's drawn
// again: from it, see stepFile, jumpHunk)
func (m *model) focusSet(at int) {
	m.focusAt, m.paneHunks, m.paneFiles, m.paneCodes = at, nil, nil, nil
	if at < 0 || at >= len(m.focusSpans) {
		return
	}
	f := m.focusSpans[at]
	for _, h := range m.focusHunks {
		if h > f.top && h < f.bottom {
			m.paneHunks = append(m.paneHunks, h-f.top)
		}
	}
	for _, c := range m.focusCodes { // (see lines.go)
		if c.at > f.top && c.at < f.bottom {
			c.at -= f.top
			m.paneCodes = append(m.paneCodes, c)
		}
	}
	f.top, f.bottom = 0, f.bottom-f.top
	m.paneFiles = []fileSpan{f}
}

// focusTo: the file at path shown ("": the first not viewed), at its
// top, its first hunk marked
func (m *model) focusTo(path string) {
	r := m.selected()
	if r == nil {
		return
	}
	m.focusFiles.set(focusKey(r, m.shownTab()), path, m.now)
	m.focusSet(focusIndex(m.focusSpans, path))
	m.scroll, m.hunkJump, m.fileOn, m.hunkOn = 0, -2, "", ""
}

// stepFile: ctrl+n (dir 1), ctrl+p (-1), full screen: the next file not viewed, the previous
// one (none left to read: back to the last, whatever it is). Whether
// there was one
func (m *model) stepFile(dir int) bool {
	if !m.focused() {
		return false
	}
	spans, to := m.focusSpans, -1
	if m.focusAt < 0 {
		if dir < 0 && len(spans) > 0 {
			to = len(spans) - 1
		}
	} else {
		for j := m.focusAt + dir; j >= 0 && j < len(spans); j += dir {
			if !spans[j].viewed {
				to = j
				break
			}
		}
	}
	if to < 0 {
		return false
	}
	m.focusTo(spans[to].path)
	return true
}

// alternate: ctrl+k, from code to its first spec, from a spec to its
// code (none: said so)
func (m *model) alternate(r *board.Row) {
	if r == nil || !m.focused() || len(m.specs) == 0 {
		m.say("ctrl+k goes from code to its spec and back, full screen on a Code or Pending tab")
		return
	}
	if m.focusAt < 0 {
		return
	}
	spans, whole := m.focusSpans, "this pull request"
	if m.shownTab() != tabDiff || m.prSpecs(r) == nil { // (local work's, what's pending)
		spans, whole = m.pairedSpans(spans), "these changes"
	}
	f := spans[m.focusAt]
	name := filepath.Base(f.path)
	switch {
	case f.of != "":
		m.focusTo(f.of)
	case f.spec:
		m.say("%s tests code not in %s", name, whole)
	default:
		for _, s := range spans {
			if s.of == f.path {
				m.focusTo(s.path)
				return
			}
		}
		if f.untested {
			m.say("No spec for %s: untested", name)
		} else {
			m.say("No spec for %s in %s", name, whole)
		}
	}
}

// pickFile: ctrl+t: a picker of the diff's files, those to read first,
// then those viewed, then noise (hidden: shown again once picked), each
// told so; full screen, the one picked shown (see focusTo), the one shown
// to start on; beside the list, the window on it, atop (see landFile),
// the one atop to start on. Off a diff (Ticket, Discussion…): on to its
// Code tab, the picker open once it's drawn (see diffBuilt)
func (m *model) pickFile(r *board.Row) {
	if r == nil || !m.detailShown() {
		m.say("ctrl+t picks a file of a diff, in the side pane")
		return
	}
	focused := m.focused()
	if t := m.shownTab(); !focused && t != tabDiff && t != tabPending {
		if !slices.Contains(m.tabOrder(r), tabDiff) {
			m.say("ctrl+t picks a file of a diff: none here")
			return
		}
		m.setTab(tabDiff)
	}
	if !focused && m.drawnTab != m.hunkTab() { // (not drawn yet: once it is)
		m.filePick = m.hunkTab()
		return
	}
	spans, hidden, at := m.drawnSpans, m.drawnNoise, ""
	if focused {
		spans, hidden = m.focusSpans, m.focusNoise
		if m.focusAt >= 0 {
			at = m.focusSpans[m.focusAt].path
		}
	} else if i := m.fileAtop(); i >= 0 {
		at = m.paneFiles[i].path
	}
	var read, viewed, noisy []pickItem
	for _, s := range append(slices.Clone(spans), hidden...) {
		it := pickItem{label: filepath.Base(s.path), value: s.path, glyph: fileIcon(s.path), find: s.path}
		if dir := filepath.Dir(s.path); dir != "." {
			it.dir = dir
		}
		switch { // (told before its name, after its icon: found by the word too)
		case s.faded || s.top < 0: // (noise, shown or hidden: see diffMarks)
			it.glyph += dim.Render("(noise) ")
			it.find += " noise"
			noisy = append(noisy, it)
		case s.viewed:
			it.glyph += dim.Render("(viewed) ")
			it.find += " viewed"
			viewed = append(viewed, it)
		default:
			read = append(read, it)
		}
	}
	items := append(append(read, viewed...), noisy...)
	if len(items) == 0 {
		m.say("No file to pick")
		return
	}
	key := detailKey(r)
	p := newPicker(r, headed("file on ", rowRef(r)), items, false, func(chosen []pickItem) tea.Cmd {
		if len(chosen) == 0 {
			return nil
		}
		path := chosen[0].value
		if slices.IndexFunc(hidden, func(s fileSpan) bool { return s.path == path }) >= 0 && m.noiseHidden.on(key) {
			m.noiseHidden.toggle(key, m.now)
		}
		if focused {
			m.focusTo(path)
		} else {
			m.fileJump, m.fileHunk, m.hunkJump = path, 1, 0 // (its first hunk marked: full screen, on it still, see focusSwitch)
		}
		return nil
	})
	p.sel = max(slices.IndexFunc(items, func(it pickItem) bool { return it.value == at }), 0)
	m.picker = p
}

// focusViewed: w, full screen: the file shown viewed, the next one not
// viewed shown (after it; else the first; none: a card saying so); a
// viewed one, no more, shown still
func (m *model) focusViewed(key string, r *board.Row) tea.Cmd {
	if m.focusAt < 0 {
		return nil
	}
	path := m.focusSpans[m.focusAt].path
	v := m.viewedOf(key)
	viewed, _ := m.viewedState(key)(path)
	v.want[path] = !viewed
	m.focusSpans = slices.Clone(m.focusSpans) // (the tab's marks, as built: see diffBuilt)
	m.focusSpans[m.focusAt].viewed = !viewed
	if !viewed {
		next := ""
		for _, s := range m.focusSpans[m.focusAt+1:] {
			if !s.viewed {
				next = s.path
				break
			}
		}
		m.focusTo(next)
	}
	return m.syncViewed(key, path)
}
