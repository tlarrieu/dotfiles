package main

import (
	"deck/board"
	"deck/diff"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// One file at a time, full screen on a diff's tab. þ ß stay within the file;
// the file shown is kept by pull request.

// focusMarks: the file shown, by pull request, since when; kept across runs
// (file "": not kept, tests). A line each: key, when (epoch), path.
type focusMarks struct {
	file string
	at   map[string]focusMark
}

type focusMark struct {
	path string
	at   time.Time
}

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

// set: path "" forgets the mark. A tab or a line break in a path: not kept.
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

func focusKey(r *board.Row, tab int) string {
	if tab == tabDiff && !workDiff(r) {
		return detailKey(r)
	}
	return r.Key + "\x00" + itoa(tab)
}

func (m *model) focused() bool {
	t := m.shownTab()
	return m.full() && codeTab(t) && m.focusTab != "" && m.focusTab == m.hunkTab()
}

func focusIndex(spans []diff.Span, path string) int {
	for i, s := range spans {
		if s.Path == path {
			return i
		}
	}
	for i, s := range spans {
		if !s.Viewed {
			return i
		}
	}
	return -1
}

// focusSwitch: full screen entered or left keeps the window on the same file
// and hunk.
func (m *model) focusSwitch(r *board.Row, tab int) {
	on, full := m.hunkTab(), m.full()
	was := on == m.drawnTab && full != m.drawnFull
	m.drawnTab, m.drawnFull = on, full
	if !was {
		return
	}
	at, k := spanAt(m.drawnSpans, m.drawnHunks, m.drawnScroll)
	marked := false
	if full && m.hunkOn == on && m.hunkScroll == m.drawnScroll { // a hunk marked decides the file, atop or not.
		if a, h := hunkSpan(m.drawnSpans, m.drawnHunks, m.hunkWas); a >= 0 {
			at, k, marked = a, h, true
		}
	}
	if at < 0 || full && m.drawnScroll <= 0 && !marked {
		m.scroll = 0
		return
	}
	path := m.drawnSpans[at].Path
	if full {
		m.focusFiles.set(focusKey(r, tab), path, m.now)
	}
	m.scroll, m.hunkOn, m.fileOn = 0, "", ""
	m.fileJump, m.fileHunk = path, k+1
}

func hunkSpan(spans []diff.Span, hunks []int, h int) (file, hunk int) {
	for i, f := range spans {
		if h <= f.Top || h >= f.Bottom {
			continue
		}
		hunk = -1
		for _, x := range hunks {
			if x > f.Top && x < f.Bottom && x <= h+1 {
				hunk++
			}
		}
		return i, hunk
	}
	return -1, -1
}

func spanAt(spans []diff.Span, hunks []int, scroll int) (file, hunk int) {
	file, hunk = -1, -1
	for i, f := range spans {
		if f.Bottom > scroll {
			file = i
			break
		}
	}
	if file < 0 {
		return -1, -1
	}
	f := spans[file]
	for _, h := range hunks {
		if h > f.Top && h < f.Bottom && h <= scroll+hunkTop {
			hunk++
		}
	}
	return file, hunk
}

// focusOn: lines cut to the file shown; its place among the files goes in
// the foot.
func (m *model) focusOn(r *board.Row, tab int, lines []string, stops []stop, marks diff.Marks, width int) []string {
	m.focusTab, m.focusSpans, m.focusNoise, m.focusHunks, m.focusAt = m.hunkTab(), marks.Files, marks.Hidden, marks.Hunks, -1
	m.focusCodes = marks.Codes
	m.drawnSpans, m.drawnHunks = nil, nil
	if len(marks.Files) == 0 {
		return lines
	}
	at := focusIndex(marks.Files, m.focusFiles.get(focusKey(r, tab)))
	m.focusSet(at)
	if at < 0 {
		m.paneStops = nil
		return append(ui.EmptyCard(glyphs.Viewed, fmt.Sprintf("All %d files viewed", len(marks.Files)), width),
			"", theme.Dim.Render(" ctrl+p the last one · ctrl+t any of them"))
	}
	f := marks.Files[at]
	out := slices.Clone(lines[f.Top : f.Bottom+1])
	m.paneFoot = m.focusFoot(at, width)
	if at == len(marks.Files)-1 {
		out = append(out, lines[f.Bottom+1:]...)
	}
	m.drawnSpans, m.drawnHunks = m.paneFiles, m.paneHunks
	if codeTab(tab) {
		var in []stop
		for _, s := range stops {
			if s.from >= f.Top && s.from <= f.Bottom {
				in = append(in, s)
			}
		}
		m.paneStops = shifted(slices.Clone(in), -f.Top)
	}
	return out
}

// focusFoot: the card at the pane's bottom: the next file not viewed, or
// that this is the last.
func (m *model) focusFoot(at, width int) []string {
	viewed := 0
	for _, s := range m.focusSpans {
		viewed += ui.B2i(s.Viewed)
	}
	place := fmt.Sprintf("%d/%d", at+1, len(m.focusSpans))
	if viewed > 0 {
		place += theme.Dim.Render(fmt.Sprintf(" · %d viewed", viewed))
	}
	if m.focusSpans[at].Viewed {
		place = theme.Green.Render(glyphs.Viewed+" ") + place
	}
	mark := theme.Dim.Render(gNextFile+" ") + " "
	line := mark + theme.Dim.Render("The last file") + ui.CardCell + place
	for _, s := range m.focusSpans[at+1:] {
		if !s.Viewed {
			room := max(width-4-ui.Width(mark)-(ui.Width(place)+3), 1) // its cell's, a space each side and an edge
			line = mark + ui.CutLeft(s.Path, room) + ui.CardCell + place
			break
		}
	}
	return ui.CardBox([]string{line}, width)
}

// focusSet: the at-th file shown at once; keys before the next draw act on
// it.
func (m *model) focusSet(at int) {
	m.focusAt, m.paneHunks, m.paneFiles, m.paneCodes = at, nil, nil, nil
	if at < 0 || at >= len(m.focusSpans) {
		return
	}
	f := m.focusSpans[at]
	for _, h := range m.focusHunks {
		if h > f.Top && h < f.Bottom {
			m.paneHunks = append(m.paneHunks, h-f.Top)
		}
	}
	for _, c := range m.focusCodes {
		if c.At > f.Top && c.At < f.Bottom {
			c.At -= f.Top
			m.paneCodes = append(m.paneCodes, c)
		}
	}
	f.Top, f.Bottom = 0, f.Bottom-f.Top
	m.paneFiles = []diff.Span{f}
}

// focusTo: the file at path shown ("": the first not viewed), at its top.
func (m *model) focusTo(path string) {
	if m.selected() != nil {
		m.focusOnFile(path)
		m.hunkJump = -2
	}
}

// stepFile: ctrl+n, ctrl+p: the next or previous file not viewed; from all
// viewed, back to the last.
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
			if !spans[j].Viewed {
				to = j
				break
			}
		}
	}
	if to < 0 {
		return false
	}
	m.focusTo(spans[to].Path)
	return true
}

func (m *model) alternate(r *board.Row) {
	if r == nil || !m.focused() || len(m.specs) == 0 {
		m.say("ctrl+k goes from code to its spec and back, full screen on its Code tab")
		return
	}
	if m.focusAt < 0 {
		return
	}
	spans, whole := m.focusSpans, "this pull request"
	if m.prSpecs(r) == nil { // local work's: its own pairs.
		spans, whole = m.pairedSpans(spans), "these changes"
	}
	f := spans[m.focusAt]
	name := filepath.Base(f.Path)
	switch {
	case f.Of != "":
		m.focusTo(f.Of)
	case f.Spec:
		m.say("%s tests code not in %s", name, whole)
	default:
		for _, s := range spans {
			if s.Of == f.Path {
				m.focusTo(s.Path)
				return
			}
		}
		if f.Untested {
			m.say("No spec for %s: untested", name)
		} else {
			m.say("No spec for %s in %s", name, whole)
		}
	}
}

// pickFile: ctrl+t: the diff's files, unviewed first, then viewed, then
// noise. Off a diff, the Code tab first.
func (m *model) pickFile(r *board.Row) {
	if r == nil || !m.detailShown() {
		m.say("ctrl+t picks a file of a diff, in the side pane")
		return
	}
	focused := m.focused()
	if t := m.shownTab(); !focused && !codeTab(t) {
		order := m.tabOrder(r)
		i := slices.IndexFunc(order, codeTab)
		if i < 0 {
			m.say("ctrl+t picks a file of a diff: none here")
			return
		}
		m.setTab(order[i])
	}
	if !focused && m.drawnTab != m.hunkTab() { // not drawn yet: once it is
		m.filePick = m.hunkTab()
		return
	}
	spans, hidden, at := m.drawnSpans, m.drawnNoise, ""
	if focused {
		spans, hidden = m.focusSpans, m.focusNoise
		if m.focusAt >= 0 {
			at = m.focusSpans[m.focusAt].Path
		}
	} else if i := m.fileAtop(); i >= 0 {
		at = m.paneFiles[i].Path
	}
	var read, viewed, noisy []ui.PickItem
	for _, s := range append(slices.Clone(spans), hidden...) {
		it := ui.PickItem{Label: filepath.Base(s.Path), Value: s.Path, Glyph: fileIcon(s.Path), Find: s.Path}
		if dir := filepath.Dir(s.Path); dir != "." {
			it.Dir = dir
		}
		switch { // told before its name, after its icon: found by the word too
		case s.Faded || s.Top < 0:
			it.Glyph += theme.Dim.Render("(noise) ")
			it.Find += "\nnoise"
			noisy = append(noisy, it)
		case s.Viewed:
			it.Glyph += theme.Dim.Render("(viewed) ")
			it.Find += "\nviewed"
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
	p := newPicker(r, headed("file on ", rowRef(r)), items, false, func(chosen []ui.PickItem) tea.Cmd {
		if len(chosen) == 0 {
			return nil
		}
		path := chosen[0].Value
		if slices.IndexFunc(hidden, func(s diff.Span) bool { return s.Path == path }) >= 0 && m.noiseHidden.on(key) {
			m.noiseHidden.toggle(key, m.now)
		}
		if focused {
			m.focusTo(path)
		} else {
			m.fileJump, m.fileHunk, m.hunkJump = path, 1, 0 // its first hunk marked; full screen stays on the file.
		}
		return nil
	})
	p.Sel = max(slices.IndexFunc(items, func(it ui.PickItem) bool { return it.Value == at }), 0)
	m.picker = p
}

// focusViewed: w marks the file shown viewed and shows the next unviewed
// one.
func (m *model) focusViewed(key string) tea.Cmd {
	if m.focusAt < 0 {
		return nil
	}
	path := m.focusSpans[m.focusAt].Path
	viewed := m.flipViewed(key, path)
	m.focusSpans = slices.Clone(m.focusSpans) // the tab's marks as built, not changed in place.
	m.focusSpans[m.focusAt].Viewed = viewed
	if viewed {
		next := ""
		for _, s := range m.focusSpans[m.focusAt+1:] {
			if !s.Viewed {
				next = s.Path
				break
			}
		}
		m.focusTo(next)
	}
	return m.syncViewed(key, path)
}
