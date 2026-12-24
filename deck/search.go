package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The search: é in the details' tab shown, on from the window's top, ?
// back from its bottom, as / and ? in my vim: as it's typed the window on
// its match (centered, out of sight), esc back where it was, enter keeps
// it, its matches lit; n the next one its way, N the other, round past the
// tab's ends (told so); é then enter: the last one again. As typed, not a
// pattern; any case, but one with a capital (smartcase). Kept from row to
// row, tab to tab, till esc; a peek's its own (see peek.go). The filter's
// the list's: ctrl+f
//
// (What's folded, searched too: see searchfold.go.)
// Searched as drawn (see paneBody, which has it land, then lights it), all
// of the tab, its cards' borders left out; what's wrapped, found across its
// lines (see searchLine)

// search: its state, the matches in the tab drawn last
type search struct {
	input  textinput.Model
	typing bool
	back   bool   // searching back (?): n goes back, N on
	query  string // what's lit (typing: the input's instead); "": none
	last   string // the last one kept, esc'd since or not
	was    string // query as é was pressed (esc: back to it)
	// Where the window was then: its scroll, its first line, past its last
	scroll, top, bottom int
	opened              bool // (é just pressed: told as it's drawn, the keys before it done)
	seek                bool // what's typed changed: its match from there looked for as it's drawn
	leave               bool // esc: the window back there
	lift                int  // how far past its end the tab is scrolled for its match over the box typed in (see landSearch)
	jump                int  // n (1), N (-1), as many times: made as it's drawn

	key    string // the row's and tab's searched last, its width
	width  int
	built  string // the query its hits are for
	lines  []searchLine
	hits   []hit
	glow   []hit // what a fold shows of its matches, lit
	folds  []fold
	at     int  // the one I'm on (-1: none)
	round  bool // gone to past the tab's end
	tall   int  // how many lines the tab had
	missed bool // nothing found as it was typed: looked for again, more of the tab there
	loaded bool // the transcript's beginning just read, over the lines it had
	// What's unfolded for its match, in which row's tab (see searchOpen); what
	// was as é was pressed; the tab to draw again so, the match to go to then
	open, openOn, wasOpen string
	// A diff's: the file opened, that of the line slid; those, full screen's
	// file, line mode's cursor, comment mode's, as é was pressed (see
	// searchFromHere); its matches in the noise hidden, its files left out
	openFile, slidIn, wasFile, wasSlid, wasPath string
	wasFocus                                    bool
	wasLines                                    *lineCursor
	wasTalk                                     *talkCursor
	noisy, left                                 int
	diffFor                                     diffCountKey
	diffCounts                                  map[string]int
	codeFor                                     diffCountKey
	codeCounts                                  []int
	drawnFor                                    diffCountKey // (its hits')
	again                                       bool
	land                                        *foldTarget
	foldsFor                                    foldsKey // (the Discussion tab's folds, measured: see talkFolds)
	foldCounts                                  map[string]foldSize
	inPane                                      bool // a tab searched in the frame being drawn
}

// hit: a match, its part of each line it's on (several: wrapped); fold: the
// one it's in, its k-th ("": none; folded: on its first line, no part of it)
type hit struct {
	spans []hitSpan
	fold  string
	k     int
	// closed: not drawn, what it's in to unfold first; its file, in a diff's
	// tab, shut: not shown (see searchdiff.go); right: split, on its right
	closed, shut bool
	file         string
	right        bool
}

// hitSpan: runes from to to of a line, as shown
type hitSpan struct{ line, from, to int }

// searchLine: a line as searched: its runes shown, lowered too, those from
// to to its text (its borders, its blanks out); the columns it ends at, it
// could have gone to, its first word takes (see wrapsTo)
type searchLine struct {
	raw, fold         string // (fold: the run it's of, see foldMark)
	text, low         []rune
	from, to          int
	end, limit, first int
}

func newSearch() search {
	in := textinput.New()
	in.Prompt = ""
	in.Cursor.SetMode(cursor.CursorHide) // the terminal's instead, see typedBox
	return search{input: in, at: -1}
}

// chrome: a card's border, a quote's bar, or a blank: not a line's text
func chrome(r rune) bool { return r == ' ' || borderRune(r) }

func borderRune(r rune) bool { return r >= 0x2500 && r <= 0x259f }

func newSearchLine(raw string, width int) searchLine {
	text, _ := shownRunes(raw)
	l := searchLine{raw: raw, fold: foldOf(raw), text: text, low: make([]rune, len(text)), to: len(text), limit: width}
	for i, r := range text {
		l.low[i] = unicode.ToLower(r)
	}
	if strings.HasPrefix(l.fold, textMark) { // (a diff's: its texts searched, see textHits)
		l.to = 0
		return l
	}
	for l.from < l.to && chrome(text[l.from]) {
		l.from++
	}
	for l.to > l.from && chrome(text[l.to-1]) {
		l.to--
	}
	if l.from == l.to {
		return l
	}
	l.end = ansi.StringWidth(string(text[:l.to]))
	for i := l.to; i < len(text); i++ {
		if borderRune(text[i]) { // (its card's: a blank before it)
			l.limit = ansi.StringWidth(string(text[:i])) - 1
			break
		}
	}
	word := l.from
	for word < l.to && text[word] != ' ' {
		word++
	}
	l.first = ansi.StringWidth(string(text[l.from:word]))
	return l
}

// wrapsTo: whether next may carry on l's text, wrapped: its first word had
// no room left on l; tight: maybe with no space between them (a word too
// long for a line, cut; one cut after its hyphen)
func (l searchLine) wrapsTo(next searchLine) (wraps, tight bool) {
	if l.from == l.to || next.from == next.to || l.end+1+next.first <= l.limit {
		return false, false
	}
	return true, l.end >= l.limit || l.text[l.to-1] == '-'
}

// smartCase: whether q is told apart by its case: a capital in it
func smartCase(q string) bool { return strings.ContainsFunc(q, unicode.IsUpper) }

// findAll: q's matches in lines, in order, none over another
func findAll(lines []searchLine, q string) []hit {
	word := []rune(q)
	if len(word) == 0 {
		return nil
	}
	exact := smartCase(q)
	if !exact {
		for i, r := range word {
			word[i] = unicode.ToLower(r)
		}
	}
	runes := func(l searchLine) []rune {
		if exact {
			return l.text
		}
		return l.low
	}
	match := func(line, at int) []hitSpan {
		var h []hitSpan
		from := at
		for i := 0; i < len(word); {
			l := lines[line]
			if at < l.to {
				if runes(l)[at] != word[i] {
					return nil
				}
				at, i = at+1, i+1
				continue
			}
			if line+1 >= len(lines) {
				return nil
			}
			wraps, tight := l.wrapsTo(lines[line+1])
			if !wraps || word[i] != ' ' && !tight {
				return nil
			}
			if word[i] == ' ' {
				i++
			}
			h = append(h, hitSpan{line, from, at})
			line++
			at = lines[line].from
			from = at
		}
		if at > from {
			h = append(h, hitSpan{line, from, at})
		}
		return h
	}
	var out []hit
	line, at := 0, 0
	for line < len(lines) {
		at = max(at, lines[line].from)
		if at >= lines[line].to {
			line, at = line+1, 0
			continue
		}
		h := match(line, at)
		if h == nil {
			at++
			continue
		}
		out = append(out, hit{spans: h})
		line, at = h[len(h)-1].line, h[len(h)-1].to
	}
	return out
}

// openSearch: é, ? (back): the tab shown searched
func (m *model) openSearch(back bool) tea.Cmd {
	if m.selected() == nil || !m.detailShown() {
		m.say("Nothing to search here: tab shows the details (ctrl+f: filter the list)")
		return nil
	}
	s := &m.search
	s.typing, s.back, s.was, s.leave, s.jump = true, back, s.query, false, 0
	s.opened = true
	m.searchFromHere()
	s.input.SetValue("")
	return s.input.Focus()
}

// searchKey: a key as it's typed
func (m *model) searchKey(msg tea.KeyMsg) tea.Cmd {
	s := &m.search
	switch msg.String() {
	case "enter":
		s.typing = false
		s.input.Blur()
		if q := s.input.Value(); q != "" {
			s.query, s.last = q, q
		} else if s.query = s.last; s.query != "" { // (nothing typed: the last one, its way)
			s.jump = 1
		}
		return nil
	case "esc":
		s.typing, s.seek, s.leave = false, false, true
		s.input.Blur()
		s.query = s.was
		m.searchFrom()
		return nil
	}
	return m.searchInput(msg)
}

// searchInput: the input's own messages (a key, the clipboard ctrl+v read)
func (m *model) searchInput(msg tea.Msg) tea.Cmd {
	s := &m.search
	was := s.input.Value()
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	if s.input.Value() != was { // (from the tab as it was)
		s.seek = true
		m.searchFrom()
	}
	return cmd
}

// searchNext: n (dir 1), N (-1): on to the next match, its way or the
// other; esc'd: the last search again
func (m *model) searchNext(dir int) {
	s := &m.search
	switch {
	case m.selected() == nil || !m.detailShown():
		return
	case s.query == "" && s.last == "":
		m.say("No search yet (é)")
		return
	}
	s.query = cmp.Or(s.query, s.last)
	s.missed = false
	s.jump += dir
}

// searching: what's searched for now ("": nothing)
func (s *search) searching() string {
	if s.typing {
		return s.input.Value()
	}
	return s.query
}

// searchLead: the lines atop the window that may be drawn over (what's
// hidden above told, a file's head, a prompt pinned): a match there, out
// of sight
func searchLead(agent, sticky bool) int {
	switch {
	case agent:
		return pinnedPromptLines + 2
	case sticky:
		return hunkTop
	}
	return 1
}

// landSearch: content (a tab's, whole, shown room high) searched, as it's
// drawn; the scroll moved to what was asked for (typed, n, N, esc), whether
// it was. at: the frame's row its first line is on; lead: see searchLead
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
	boxFrom, boxTo := m.typedRows() // (the box typed in: over these rows of the window's)
	boxFrom, boxTo = boxFrom-at, boxTo-at
	covered := func(row int) bool { return s.typing && row >= boxFrom && row < boxTo }
	restore := func() { // (at its end: there still, more said since or not)
		if m.fromEnd() && s.scroll <= 0 {
			m.scroll = s.scroll
		} else {
			scrollTo(s.top)
		}
	}
	key := m.searchTab()
	moved, resized := key != s.key, width != s.width
	s.key, s.width = key, width
	if moved { // (another tab meanwhile: from where it opens)
		s.leave, s.missed, s.land = false, false, nil
		if s.openOn != m.searchTab() {
			s.open, s.openFile, s.slidIn = "", "", ""
		}
	}
	over := 0 // (the lines come over those there)
	if s.loaded {
		over = max(len(content)-s.tall, 0)
		s.top, s.bottom = s.top+over, s.bottom+over
		s.open, s.wasOpen = "", ""
		s.seek = s.seek || s.typing || s.missed
	}
	s.tall, s.loaded = len(content), false
	if moved || s.opened {
		s.opened, s.scroll, s.top, s.bottom = false, m.scroll, top, top+room
	}
	if s.seek || !s.typing {
		s.lift = 0
	}
	m.pastEnd = max(m.pastEnd, s.lift)
	seek, leave, jump := s.seek, s.leave, s.jump
	s.seek, s.leave, s.jump = false, false, 0
	q := s.searching()
	if q == "" {
		s.lines, s.hits, s.glow, s.folds, s.at, s.built = nil, nil, nil, nil, -1, ""
		if seek || leave {
			restore()
			return true
		}
		return false
	}
	center := m.findHits(content, q, over, moved, resized)
	landing := s.land != nil || center
	from := s.at
	pick := func(top, bottom, dir int) {
		s.round = false
		if dir > 0 {
			s.at = slices.IndexFunc(s.hits, func(h hit) bool { return h.spans[0].line >= top })
		} else {
			s.at = -1
			for i, h := range s.hits {
				if h.spans[0].line < bottom {
					s.at = i
				}
			}
		}
		if s.at < 0 && len(s.hits) > 0 {
			s.round = true
			if s.at = 0; dir < 0 {
				s.at = len(s.hits) - 1
			}
		}
	}
	step := func(by int) {
		n, to := len(s.hits), s.at+by
		s.round = to < 0 || to >= n
		s.at = (to%n + n) % n
	}
	way := 1
	if s.back {
		way = -1
	}
	switch {
	case s.land != nil: // (its fold unfolded: on it)
		t := s.land
		s.land = nil
		s.at = min(t.at, len(s.hits)-1)
		if t.fold != "" {
			for i, h := range s.hits {
				if h.fold == t.fold && h.k <= t.k && (t.file == "" || h.file == t.file) {
					s.at = i
				}
			}
		} else if t.file != "" {
			k := 0
			for i, h := range s.hits {
				if h.file == t.file && k <= t.k {
					s.at = i
					k++
				}
			}
		}
		center = true
	case leave:
		restore()
		s.at = -1
		return true
	case seek:
		pick(s.top, s.bottom, way)
		if jump != 0 && s.at >= 0 { // (n already, not drawn since)
			step(jump * way)
			center = true
			break
		}
		s.missed = s.at < 0
		over := lead
		if s.top == 0 {
			over = 0
		}
		if m.unfold(false) {
			return true
		}
		if s.at < 0 || s.hits[s.at].spans[0].line >= s.top+over && s.hits[s.at].spans[0].line < s.bottom-1 && !covered(s.hits[s.at].spans[0].line-s.top) {
			restore() // (in sight from there, or none)
			if s.at >= 0 {
				s.again = m.cursorTo(s.hits[s.at])
			}
			return true
		}
		center = true
	case jump != 0 && len(s.hits) > 0:
		if dir := jump * way; from >= 0 && s.hits[from].spans[0].line >= top && s.hits[from].spans[0].line < top+room {
			step(dir)
		} else { // (scrolled off it, or none yet: from the window)
			one := 1
			if dir < 0 {
				one = -1
			}
			pick(top, top+room, one)
			if dir != one {
				step(dir - one)
			}
		}
		center = true
	}
	if (jump != 0 || landing) && m.unfold(true) {
		return true
	}
	if center && s.at >= 0 {
		line := s.hits[s.at].spans[0].line
		row, clear := room/2, false
		for _, try := range []int{row, boxFrom - 2, boxTo + 1} { // (centered, else over the box typed in, else under it: the tab's ends let it)
			if try >= lead && try < room-1 && !covered(line-max(min(line-try, most), 0)) {
				row, clear = try, true
				break
			}
		}
		scrollTo(line - row)
		// Its last lines, what's pinned under them taller than what's under
		// the box: up past its end (as for a prompt over it, see pastEnd)
		if at := line - max(min(line-row, most), 0); !clear && covered(at) && m.fromEnd() && boxFrom-2 >= lead {
			s.lift = at - (boxFrom - 2)
			m.scroll, m.pastEnd = -s.lift, max(m.pastEnd, s.lift)
		}
		s.again = m.cursorTo(s.hits[s.at])
		return true
	}
	return false
}

// unfold: the fold of the match I'm on unfolded, the one before folded again
// (folding: though it's in none), the tab to draw again so; false: as it is
func (m *model) unfold(folding bool) bool {
	s := &m.search
	if s.at < 0 {
		return false
	}
	h, tab := s.hits[s.at], m.searchTab()
	if s.openOn != tab {
		s.open, s.openFile, s.slidIn, s.openOn = "", "", "", tab
	}
	land := &foldTarget{fold: h.fold, k: h.k, at: s.at}
	if h.file != "" { // (its place in its file: where it is, whatever's open)
		land.file, land.fold, land.k = h.file, "", 0
		for _, o := range s.hits[:s.at] {
			land.k += b2i(o.file == h.file)
		}
	}
	filed := m.openFile(h, folding)
	want, slides := h.fold, ""
	if strings.HasPrefix(h.fold, "cut:") {
		slides = h.file
		if h.fold == s.open && s.slidIn == slides { // (slid already: the best it can)
			h.closed = false
		}
	}
	if h.shut || !folding && !h.closed && !filed { // (its file's first; nothing to unfold)
		want, slides = s.open, s.slidIn
		if h.shut {
			want, slides = "", ""
		}
	}
	if !filed && want == s.open && slides == s.slidIn {
		return false
	}
	s.open, s.slidIn, s.again, s.land = want, slides, true, land
	return true
}

// findHits: content's matches of q, its folds' with them (see withFolds);
// those of last time while nothing changed; the one I'm on found again as
// the tab changes (over: how many lines came over it; moved: another tab,
// none). Whether to show it: drawn at another width, wrapped anew
func (m *model) findHits(content []string, q string, over int, moved, resized bool) (center bool) {
	s := &m.search
	width := s.width
	same := !resized && len(content) == len(s.lines)
	for i := 0; same && i < len(content); i++ {
		same = content[i] == s.lines[i].raw
	}
	was, on, count := hitSpan{line: -1}, "", len(s.hits)
	if s.at >= 0 && s.at < count {
		was = s.hits[s.at].spans[0]
		if was.line >= 0 && was.line < len(s.lines) { // (in a file not shown: none)
			on = string(s.lines[was.line].text)
			was.line += over
		} else {
			was = hitSpan{line: -1}
		}
	}
	if !same {
		s.read(content, width, resized)
	}
	r, d := m.diffShown()
	folds := m.foldsIn(s.lines, q)
	kept := same && q == s.built && slices.Equal(folds, s.folds)
	if d != nil { // (its other files, its threads may have)
		k := diffCountKey{d, foldsKey{m.searchTab() + m.focusPath(), q, m.gen}}
		kept = kept && s.drawnFor == k
		s.drawnFor = k
	}
	if kept {
		if moved {
			s.at = -1
		}
		return false
	}
	asked := q == s.built
	seen := was.line >= m.paneFrom && was.line < m.paneTo // (in the window drawn last)
	s.noisy, s.left = 0, 0
	if d != nil && len(d.files) > 0 {
		s.hits, s.glow = m.diffHits(r, d, s.lines, q)
	} else {
		s.hits, s.glow = withFolds(findAll(s.lines, q), folds)
	}
	s.folds, s.built = folds, q
	at := s.at
	s.at = -1
	switch {
	case moved || !asked || was.line < 0:
		s.round = false
	case d != nil && len(s.hits) == count && at < count: // (its files', its folds' where they were; full screen or no more: its file shown)
		if resized && seen {
			s.at = at
			return true
		}
		if !s.hits[at].shut {
			s.at = at
		}
	case resized:
		if len(s.hits) == count {
			s.at = at
			return true
		}
	default: // (its line as it was, wherever it is now: the nearest)
		best := -1
		for i, h := range s.hits {
			if l := h.spans[0].line; h.closed || l < 0 || l >= len(s.lines) || h.spans[0].from != was.from || string(s.lines[h.spans[0].line].text) != on {
				continue
			}
			if d := max(h.spans[0].line-was.line, was.line-h.spans[0].line); best < 0 || d < best {
				best, s.at = d, i
			}
		}
	}
	return false
}

// read: content's lines, as searched (one as it was: as read then)
func (s *search) read(content []string, width int, resized bool) {
	lines := make([]searchLine, len(content))
	for i, l := range content {
		if !resized && i < len(s.lines) && s.lines[i].raw == l {
			lines[i] = s.lines[i]
		} else {
			lines[i] = newSearchLine(l, width)
		}
	}
	s.lines = lines
}

// litHits: lines, the tab's from start on, the matches in them lit, the one
// I'm on told apart
func (m *model) litHits(lines []string, start int) []string {
	s := &m.search
	if len(s.hits)+len(s.glow) == 0 {
		return lines
	}
	marks := map[int][]lighting{}
	for i, h := range slices.Concat(s.hits, s.glow) {
		for _, at := range h.spans {
			if at.from == at.to || at.line < start || at.line >= start+len(lines) || at.line >= len(s.lines) {
				continue
			}
			on := marks[at.line]
			if on == nil {
				on = make([]lighting, len(s.lines[at.line].text))
				marks[at.line] = on
			}
			for k := at.from; k < at.to; k++ {
				on[k] = litFound
				if i == s.at {
					on[k] = litHere
				}
			}
		}
	}
	out := slices.Clone(lines) // (the tab's as built, kept)
	for line, on := range marks {
		out[line-start] = light(out[line-start], on, "")
	}
	return out
}

// glyph: the search's, which way it goes told when back
func (s *search) glyph() string {
	if s.back {
		return gSearch + " ↑"
	}
	return gSearch
}

// count: which match I'm on of how many, round past an end told ("": nothing
// searched); none, in fail
func (s *search) count(fail lipgloss.Style, partial bool) string {
	n := len(s.hits)
	out := ""
	switch {
	case s.searching() == "" || !s.inPane:
		return ""
	case n == 0 && partial: // (its beginning being read)
		return "reading…"
	case n == 0:
		return s.aside(fail.Render("no match"))
	case s.at >= 0:
		out = strconv.Itoa(s.at+1) + "/" + strconv.Itoa(n)
	case n == 1:
		out = "1 match"
	default:
		out = strconv.Itoa(n) + " matches"
	}
	if s.round {
		out += " · wrapped"
	}
	if partial {
		out += "…"
	}
	return s.aside(out)
}

// aside: out, then what a diff's search leaves out: its matches in the noise
// hidden, its files too many to show
func (s *search) aside(out string) string {
	if s.noisy > 0 {
		out += fmt.Sprintf(" · %d in noise", s.noisy)
	}
	if s.left > 0 {
		out += " · " + plural(s.left, "file") + " left out"
	}
	return out
}

// searchPill: what's searched for, kept, then its matches counted ("": none)
func (m *model) searchPill() string {
	s := &m.search
	if s.query == "" {
		return ""
	}
	pill := keptPill(s.glyph(), s.query)
	switch count := s.count(red, m.searchPartial()); {
	case count == "":
		return pill
	case len(s.hits) == 0 && !m.searchPartial():
		return pill + " " + count
	default:
		return pill + " " + dim.Render(count)
	}
}
