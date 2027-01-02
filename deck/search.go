package main

import (
	"cmp"
	"deck/theme"
	"deck/turns"
	"deck/ui"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Searched as drawn, its cards' borders left out; a capital in the query:
// case-sensitive.

type search struct {
	ui.Finder
	// Where the window was then: its scroll, its first line, past its last
	scroll, top, bottom int
	opened              bool // é just pressed: told as it's drawn, the keys before it done
	seek                bool // what's typed changed: its match from there looked for as it's drawn
	leave               bool // esc: the window back there
	lift                int  // how far past its end the tab is scrolled for its match over the box typed in
	jump                int  // n (1), N (-1), as many times: made as it's drawn

	key    string // the row's and tab's searched last
	tall   int
	missed bool // nothing found as it was typed: looked for again, more of the tab there
	loaded bool // the transcript's beginning just read, over the lines it had
	// open, openOn, wasOpen: what's unfolded for its match, in which row's
	// tab; what was as é was pressed.
	open, openOn, wasOpen string
	// A diff's: the file opened, that of the line slid; as é was pressed,
	// those, and in full screen the file, the line mode's cursor, comment
	// mode's. Its matches in the noise hidden, its files left out.
	openFile, slidIn, wasFile, wasSlid, wasPath string
	wasFocus                                    bool
	wasLines                                    *lineCursor
	wasTalk                                     *talkCursor
	noisy, left                                 int
	diffFor                                     diffCountKey
	diffCounts                                  map[string]int
	codeFor                                     diffCountKey
	codeCounts                                  []int
	drawnFor                                    diffCountKey
	again                                       bool
	land                                        *foldTarget
	foldsFor                                    foldsKey // the Activity tab's folds, measured
	foldCounts                                  map[string]foldSize
	inPane                                      bool // a tab searched in the frame being drawn
}

func (m *model) openSearch(back bool) tea.Cmd {
	if m.selected() == nil || !m.detailShown() {
		m.say("Nothing to search here: tab shows the details (ctrl+f: filter the list)")
		return nil
	}
	s := &m.search
	s.Typing, s.Back, s.Was, s.leave, s.jump = true, back, s.Query, false, 0
	s.opened = true
	m.searchFromHere()
	s.Input.SetValue("")
	return s.Input.Focus()
}

func (m *model) searchKey(msg tea.KeyMsg) tea.Cmd {
	s := &m.search
	switch msg.String() {
	case "enter":
		s.Typing = false
		s.Input.Blur()
		if q := s.Input.Value(); q != "" {
			s.Query, s.Last = q, q
		} else if s.Query = s.Last; s.Query != "" { // nothing typed: the last one, its way
			s.jump = 1
		}
		return nil
	case "esc":
		s.Typing, s.seek, s.leave = false, false, true
		s.Input.Blur()
		s.Query = s.Was
		m.searchFrom()
		return nil
	}
	return m.searchInput(msg)
}

// searchInput: the input's own messages: a key, the clipboard (ctrl+v).
func (m *model) searchInput(msg tea.Msg) tea.Cmd {
	s := &m.search
	was := s.Input.Value()
	var cmd tea.Cmd
	s.Input, cmd = s.Input.Update(msg)
	if s.Input.Value() != was { // from the tab as it was
		s.seek = true
		m.searchFrom()
	}
	return cmd
}

// searchNext: n (dir 1), N (-1); after esc, the last search again.
func (m *model) searchNext(dir int) {
	s := &m.search
	switch {
	case m.selected() == nil || !m.detailShown():
		return
	case s.Query == "" && s.Last == "":
		m.say("No search yet (é)")
		return
	}
	s.Query = cmp.Or(s.Query, s.Last)
	s.missed = false
	s.jump += dir
}

// searchLead: the lines atop the window a match may be drawn over, out of
// sight (a file's head, a prompt pinned).
func searchLead(agent, sticky bool) int {
	switch {
	case agent:
		return turns.PinnedLines + 2
	case sticky:
		return hunkTop
	}
	return 1
}

// landSearch: the scroll moved to the match, as typed, n, N or esc. at: the
// frame's row its first line is on.
func (m *model) landSearch(content []string, width, room, at, lead int) bool {
	s := &m.search
	r := m.selected()
	if r == nil || room <= 0 {
		return false
	}
	s.inPane = true
	most := max(len(content)-room, 0)
	top := m.scroll
	if m.fromEnd() {
		top = most - m.scroll
	}
	top = max(min(top, most), 0)
	scrollTo := func(top int) {
		if m.scroll = max(min(top, most), 0); m.fromEnd() {
			m.scroll = most - m.scroll
		}
	}
	boxFrom, boxTo := m.typedRows() // the box typed in: over these rows of the window's
	boxFrom, boxTo = boxFrom-at, boxTo-at
	covered := func(row int) bool { return s.Typing && row >= boxFrom && row < boxTo }
	restore := func() {
		if m.fromEnd() && s.scroll <= 0 {
			m.scroll = s.scroll
		} else {
			scrollTo(s.top)
		}
	}
	key := m.searchTab()
	moved, resized := key != s.key, width != s.Width
	s.key, s.Width = key, width
	if moved { // another tab meanwhile: from where it opens
		s.leave, s.missed, s.land = false, false, nil
		if s.openOn != m.searchTab() {
			s.open, s.openFile, s.slidIn = "", "", ""
		}
	}
	over := 0 // the lines come over those there
	if s.loaded {
		over = max(len(content)-s.tall, 0)
		s.top, s.bottom = s.top+over, s.bottom+over
		s.open, s.wasOpen = "", ""
		s.seek = s.seek || s.Typing || s.missed
	}
	s.tall, s.loaded = len(content), false
	if moved || s.opened {
		s.opened, s.scroll, s.top, s.bottom = false, m.scroll, top, top+room
	}
	if s.seek || !s.Typing {
		s.lift = 0
	}
	m.pastEnd = max(m.pastEnd, s.lift)
	seek, leave, jump := s.seek, s.leave, s.jump
	s.seek, s.leave, s.jump = false, false, 0
	q := s.Searching()
	if q == "" {
		s.Lines, s.Hits, s.Glow, s.Folds, s.At, s.Built = nil, nil, nil, nil, -1, ""
		if seek || leave {
			restore()
			return true
		}
		return false
	}
	center := m.findHits(content, q, over, moved, resized)
	landing := s.land != nil || center
	from := s.At
	way := 1
	if s.Back {
		way = -1
	}
	switch {
	case s.land != nil: // its fold unfolded: on it
		t := s.land
		s.land = nil
		s.At = min(t.at, len(s.Hits)-1)
		if t.fold != "" {
			for i, h := range s.Hits {
				if h.Fold == t.fold && h.K <= t.k && (t.file == "" || h.File == t.file) {
					s.At = i
				}
			}
		} else if t.file != "" {
			k := 0
			for i, h := range s.Hits {
				if h.File == t.file && k <= t.k {
					s.At = i
					k++
				}
			}
		}
		center = true
	case leave:
		restore()
		s.At = -1
		return true
	case seek:
		s.Pick(s.top, s.bottom, way)
		if jump != 0 && s.At >= 0 { // n already, not drawn since
			s.Step(jump * way)
			center = true
			break
		}
		s.missed = s.At < 0
		over := lead
		if s.top == 0 {
			over = 0
		}
		if m.unfold(false) {
			return true
		}
		if s.At < 0 || s.Hits[s.At].Spans[0].Line >= s.top+over && s.Hits[s.At].Spans[0].Line < s.bottom-1 && !covered(s.Hits[s.At].Spans[0].Line-s.top) {
			restore() // in sight from there, or none
			if s.At >= 0 {
				s.again = m.cursorTo(s.Hits[s.At])
			}
			return true
		}
		center = true
	case jump != 0 && len(s.Hits) > 0:
		if dir := jump * way; from >= 0 && s.Hits[from].Spans[0].Line >= top && s.Hits[from].Spans[0].Line < top+room {
			s.Step(dir)
		} else { // scrolled off it, or none yet: from the window
			one := 1
			if dir < 0 {
				one = -1
			}
			s.Pick(top, top+room, one)
			if dir != one {
				s.Step(dir - one)
			}
		}
		center = true
	}
	if (jump != 0 || landing) && m.unfold(true) {
		return true
	}
	if center && s.At >= 0 {
		line := s.Hits[s.At].Spans[0].Line
		row, clear := room/2, false
		for _, try := range []int{row, boxFrom - 2, boxTo + 1} { // centered, else over the box typed in, else under it: the tab's ends let it
			if try >= lead && try < room-1 && !covered(line-max(min(line-try, most), 0)) {
				row, clear = try, true
				break
			}
		}
		scrollTo(line - row)
		// its last lines, with what's pinned under them taller than under
		// the box: up past its end.
		if at := line - max(min(line-row, most), 0); !clear && covered(at) && m.fromEnd() && boxFrom-2 >= lead {
			s.lift = at - (boxFrom - 2)
			m.scroll, m.pastEnd = -s.lift, max(m.pastEnd, s.lift)
		}
		s.again = m.cursorTo(s.Hits[s.At])
		return true
	}
	return false
}

// unfold: the match's fold opened, the one before folded again; folding:
// even when it's in none. false: as it is.
func (m *model) unfold(folding bool) bool {
	s := &m.search
	if s.At < 0 {
		return false
	}
	h, tab := s.Hits[s.At], m.searchTab()
	if s.openOn != tab {
		s.open, s.openFile, s.slidIn, s.openOn = "", "", "", tab
	}
	land := &foldTarget{fold: h.Fold, k: h.K, at: s.At}
	if h.File != "" { // its place in its file: where it is, whatever's open
		land.file, land.fold, land.k = h.File, "", 0
		for _, o := range s.Hits[:s.At] {
			land.k += ui.B2i(o.File == h.File)
		}
	}
	filed := m.openFile(h, folding)
	want, slides := h.Fold, ""
	if strings.HasPrefix(h.Fold, "cut:") {
		slides = h.File
		if h.Fold == s.open && s.slidIn == slides { // slid already: the best it can
			h.Closed = false
		}
	}
	if h.Shut || !folding && !h.Closed && !filed { // its file's first; nothing to unfold
		want, slides = s.open, s.slidIn
		if h.Shut {
			want, slides = "", ""
		}
	}
	if !filed && want == s.open && slides == s.slidIn {
		return false
	}
	s.open, s.slidIn, s.again, s.land = want, slides, true, land
	return true
}

// findHits: content's matches of q, with their folds. Those of last time are
// kept while nothing changed. over: how many lines came over it; moved:
// another tab, none.
func (m *model) findHits(content []string, q string, over int, moved, resized bool) (center bool) {
	s := &m.search
	width := s.Width
	same := !resized && len(content) == len(s.Lines)
	for i := 0; same && i < len(content); i++ {
		same = content[i] == s.Lines[i].Raw
	}
	was, on, count := ui.HitSpan{Line: -1}, "", len(s.Hits)
	if s.At >= 0 && s.At < count {
		was = s.Hits[s.At].Spans[0]
		if was.Line >= 0 && was.Line < len(s.Lines) { // in a file not shown: none
			on = string(s.Lines[was.Line].Text)
			was.Line += over
		} else {
			was = ui.HitSpan{Line: -1}
		}
	}
	if !same {
		s.Read(content, width, resized)
	}
	r, d := m.diffShown()
	folds := m.foldsIn(s.Lines, q)
	kept := same && q == s.Built && slices.Equal(folds, s.Folds)
	if d != nil { // its other files, its threads may have
		k := diffCountKey{d, foldsKey{m.searchTab() + m.focusPath(), q, m.gen}}
		kept = kept && s.drawnFor == k
		s.drawnFor = k
	}
	if kept {
		if moved {
			s.At = -1
		}
		return false
	}
	asked := q == s.Built
	seen := was.Line >= m.paneFrom && was.Line < m.paneTo // in the window drawn last
	s.noisy, s.left = 0, 0
	if d != nil && len(d.Files) > 0 {
		s.Hits, s.Glow = m.diffHits(r, d, s.Lines, q)
	} else {
		s.Hits, s.Glow = ui.WithFolds(ui.FindAll(s.Lines, q), folds)
	}
	s.Folds, s.Built = folds, q
	at := s.At
	s.At = -1
	switch {
	case moved || !asked || was.Line < 0:
		s.Round = false
	case d != nil && len(s.Hits) == count && at < count: // its files', its folds' where they were; full screen or no more: its file shown
		if resized && seen {
			s.At = at
			return true
		}
		if !s.Hits[at].Shut {
			s.At = at
		}
	case resized:
		if len(s.Hits) == count {
			s.At = at
			return true
		}
	default: // its line as it was, wherever it is now: the nearest
		best := -1
		for i, h := range s.Hits {
			if l := h.Spans[0].Line; h.Closed || l < 0 || l >= len(s.Lines) || h.Spans[0].From != was.From || string(s.Lines[h.Spans[0].Line].Text) != on {
				continue
			}
			if d := max(h.Spans[0].Line-was.Line, was.Line-h.Spans[0].Line); best < 0 || d < best {
				best, s.At = d, i
			}
		}
	}
	return false
}

func (m *model) searchPill() string {
	s := &m.search
	if s.Query == "" {
		return ""
	}
	pill := ui.KeptPill(s.Glyph(), s.Query)
	switch count := m.searchCount(); {
	case count == "":
		return pill
	case len(s.Hits) == 0 && !m.searchPartial():
		return pill + " " + count
	default:
		return pill + " " + theme.Dim.Render(count)
	}
}

func newSearch() search { return search{Finder: ui.NewFinder()} }

// aside: what a diff's search leaves out: its matches in the noise
// hidden, its files too many to show
func (s *search) aside() (out string) {
	if s.noisy > 0 {
		out += fmt.Sprintf(" · %d in noise", s.noisy)
	}
	if s.left > 0 {
		out += " · " + ui.Plural(s.left, "file") + " left out"
	}
	return out
}

func (m *model) searchCount() string {
	if !m.search.inPane {
		return ""
	}
	return m.search.Count(theme.Red, m.searchPartial(), m.search.aside())
}
