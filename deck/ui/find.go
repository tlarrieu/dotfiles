package ui

import (
	"deck/glyphs"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A search in lines as drawn: a word wrapped is found whole, a card's borders
// never; a capital in the query: case-sensitive. What's folded, its matches
// counted, is at its first line

// Finder: what's searched, its matches, the one I'm on
type Finder struct {
	Input  textinput.Model
	Typing bool
	Back   bool
	Query  string // what's lit (typing: the input's instead); "": none
	Last   string // the last one kept, esc'd since or not
	Was    string // query as the search was begun (esc: back to it)

	Width int
	Built string
	Lines []SearchLine
	Hits  []Hit
	Glow  []Hit // what a fold shows of its matches, lit
	Folds []Fold
	At    int  // the one I'm on (-1: none)
	Round bool // gone to past the end
}

func NewFinder() Finder {
	in := textinput.New()
	in.Prompt = ""
	in.Cursor.SetMode(cursor.CursorHide) // the terminal's instead
	return Finder{Input: in, At: -1}
}

// Searching: what's searched for now ("": nothing)
func (s *Finder) Searching() string {
	if s.Typing {
		return s.Input.Value()
	}
	return s.Query
}

func (s *Finder) Read(content []string, width int, resized bool) {
	lines := make([]SearchLine, len(content))
	for i, l := range content {
		if !resized && i < len(s.Lines) && s.Lines[i].Raw == l {
			lines[i] = s.Lines[i]
		} else {
			lines[i] = NewSearchLine(l, width)
		}
	}
	s.Lines = lines
}

// Pick: on the first match from line top on (dir 1), or the last one before
// bottom (-1); none there: round
func (s *Finder) Pick(top, bottom, dir int) {
	s.Round = false
	if dir > 0 {
		s.At = slices.IndexFunc(s.Hits, func(h Hit) bool { return h.Spans[0].Line >= top })
	} else {
		s.At = -1
		for i, h := range s.Hits {
			if h.Spans[0].Line < bottom {
				s.At = i
			}
		}
	}
	if s.At < 0 && len(s.Hits) > 0 {
		s.Round = true
		if s.At = 0; dir < 0 {
			s.At = len(s.Hits) - 1
		}
	}
}

func (s *Finder) Step(by int) {
	n, to := len(s.Hits), s.At+by
	s.Round = to < 0 || to >= n
	s.At = (to%n + n) % n
}

// LightHits: lines, those of the ones searched from start on, its matches lit
func (s *Finder) LightHits(lines []string, start int) []string {
	if len(s.Hits)+len(s.Glow) == 0 {
		return lines
	}
	marks := map[int][]Lighting{}
	for i, h := range slices.Concat(s.Hits, s.Glow) {
		for _, at := range h.Spans {
			if at.From == at.To || at.Line < start || at.Line >= start+len(lines) || at.Line >= len(s.Lines) {
				continue
			}
			on := marks[at.Line]
			if on == nil {
				on = make([]Lighting, len(s.Lines[at.Line].Text))
				marks[at.Line] = on
			}
			for k := at.From; k < at.To; k++ {
				on[k] = LitFound
				if i == s.At {
					on[k] = LitHere
				}
			}
		}
	}
	out := slices.Clone(lines) // the tab's as built, kept
	for line, on := range marks {
		out[line-start] = Light(out[line-start], on, "")
	}
	return out
}

func (s *Finder) Glyph() string {
	if s.Back {
		return glyphs.Search + " ↑"
	}
	return glyphs.Search
}

// Count: which match I'm on of how many, round past an end told ("": nothing
// searched); none, in fail; aside:
// told after it
func (s *Finder) Count(fail lipgloss.Style, partial bool, aside string) string {
	n := len(s.Hits)
	out := ""
	switch {
	case s.Searching() == "":
		return ""
	case n == 0 && partial: // its beginning being read
		return "reading…"
	case n == 0:
		return fail.Render("no match") + aside
	case s.At >= 0:
		out = strconv.Itoa(s.At+1) + "/" + strconv.Itoa(n)
	case n == 1:
		out = "1 match"
	default:
		out = strconv.Itoa(n) + " matches"
	}
	if s.Round {
		out += " · wrapped"
	}
	if partial {
		out += "…"
	}
	return out + aside
}

type Fold struct {
	Id       string
	From, To int
	N        int
	Open     bool
}

// FoldMark: a line's run marker: zero cells wide, an escape nothing reads,
// taken out before it's shown.
const FoldMark, foldMarkEnd = "\x1b_deck-fold:", "\x1b\\"

func MarkFold(id, line string) string { return FoldMark + id + foldMarkEnd + line }

func FoldOf(line string) string {
	_, rest, ok := strings.Cut(line, FoldMark)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, foldMarkEnd)
	return id
}

// Unmarked: lines without their marks, the same slice when none.
func Unmarked(lines []string) []string {
	out := lines
	for i, l := range lines {
		id := FoldOf(l)
		if id == "" {
			continue
		}
		if &out[0] == &lines[0] {
			out = slices.Clone(lines)
		}
		out[i] = strings.ReplaceAll(l, FoldMark+id+foldMarkEnd, "")
	}
	return out
}

func LowerRunes(s string) string { return strings.Map(unicode.ToLower, s) }

// WithFolds: a folded one's matches sit at its first line, lit only (glow);
// an unfolded one's are its own.
func WithFolds(hits []Hit, folds []Fold) (all, glow []Hit) {
	at := 0
	for _, f := range folds {
		for at < len(hits) && hits[at].Spans[0].Line < f.From {
			all = append(all, hits[at])
			at++
		}
		k := 0
		for ; at < len(hits) && hits[at].Spans[0].Line < f.To; at++ {
			switch h := hits[at]; {
			case f.Open:
				h.Fold, h.K = f.Id, k
				all = append(all, h)
				k++
			case f.N > 0:
				glow = append(glow, h)
			}
		}
		if !f.Open {
			for k := range f.N {
				all = append(all, Hit{Spans: []HitSpan{{Line: f.From}}, Fold: f.Id, K: k, Closed: true})
			}
		}
	}
	return append(all, hits[at:]...), glow
}

// RowText: a text of a row, as searched: its column in its card, how many
// runes are left out before what's shown.
type RowText struct {
	Text       string
	Col, Room  int
	Skip       int
	Hunk, Line int
	Slides     bool
	Again      bool
	Right      bool
}

// Slid: a line shown from further on; path "": none.
type Slid struct {
	Path           string
	Hunk, Line, At int
}

func SlidOf(path, id string) Slid {
	s := Slid{Path: path}
	if n, _ := fmt.Sscanf(id, "cut:%d:%d:%d", &s.Hunk, &s.Line, &s.At); n != 3 || path == "" {
		return Slid{}
	}
	return s
}

const TextMark = "text"

func TailSkip(s string, room int) int {
	r := []rune(s)
	if Width(s) <= room {
		return 0
	}
	skip, wide := len(r), 0
	for skip > 0 && wide+Width(string(r[skip-1])) <= room-1 {
		skip--
		wide += Width(string(r[skip]))
	}
	return skip
}

// Occurrences: by runes; matches don't overlap.
func Occurrences(text, q string) []int {
	if !SmartCase(q) {
		text, q = LowerRunes(text), LowerRunes(q)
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

// TextHits: q's matches in a line's texts: those in sight, and those cut
// (folded).
func TextHits(l SearchLine, line int, texts []RowText, q string, shown string) (hits, glow []Hit) {
	size := len([]rune(q))
	rune_ := func(col int) int {
		at := 0
		for i, r := range l.Text {
			if at >= col {
				return i
			}
			at += ansi.StringWidth(string(r))
		}
		return len(l.Text)
	}
	for _, t := range texts {
		r := []rune(t.Text)
		lead := b2i(t.Skip > 0)
		seen := t.Room
		if lead+Width(string(r[t.Skip:])) > t.Room {
			seen--
		}
		upTo, cells := t.Skip, lead // measured so far; past what's seen: no further
		for _, o := range Occurrences(t.Text, q) {
			h := Hit{Spans: []HitSpan{{Line: line}}, Right: t.Right}
			id := ""
			if t.Slides {
				id = Slid{Hunk: t.Hunk, Line: t.Line, At: o}.id()
			}
			in := false
			if o >= t.Skip && cells <= seen {
				cells += Width(string(r[upTo:o]))
				upTo = o
				from := cells
				to := from + Width(string(r[o:o+size]))
				if in = to <= seen; in {
					h.Spans[0].From, h.Spans[0].To = rune_(t.Col+from), rune_(t.Col+to)
				}
			}
			switch {
			case t.Again:
				if in {
					glow = append(glow, h)
				}
				continue
			case id != "" && (!in || id == shown):
				h.Fold, h.Closed = id, !in
			}
			hits = append(hits, h)
		}
	}
	return hits, glow
}

const Wide = 100 // wrapped or not, found the same

// MatchesIn: lines: wide ones
func MatchesIn(lines []string, q string) int { return len(FindAll(searchLines(lines, Wide), q)) }

func searchLines(lines []string, width int) []SearchLine {
	out := make([]SearchLine, len(lines))
	for i, l := range lines {
		out[i] = NewSearchLine(l, width)
	}
	return out
}

// Hit: a match, its part of each line it's on (several: wrapped); fold: the
// one it's in, its k-th ("": none; folded: on its first line, no part of it)
type Hit struct {
	Spans []HitSpan
	Fold  string
	K     int
	// closed: not drawn, what it's in to unfold first; its file, in a diff's
	// tab, shut: not shown; right: split, on its right
	Closed, Shut bool
	File         string
	Right        bool
}

// HitSpan: runes from to to of a line, as shown
type HitSpan struct{ Line, From, To int }

// SearchLine: a line as searched: its text lowered, its borders and blanks
// left out.
type SearchLine struct {
	Raw, Fold         string // fold: the run it's of
	Text, low         []rune
	From, To          int
	end, limit, first int
}

// chrome: a card's border, a quote's bar, or a blank: not a line's text
func chrome(r rune) bool { return r == ' ' || borderRune(r) }

func borderRune(r rune) bool { return r >= 0x2500 && r <= 0x259f }

func NewSearchLine(raw string, width int) SearchLine {
	text := ShownRunes(raw)
	l := SearchLine{Raw: raw, Fold: FoldOf(raw), Text: text, low: make([]rune, len(text)), To: len(text), limit: width}
	for i, r := range text {
		l.low[i] = unicode.ToLower(r)
	}
	if strings.HasPrefix(l.Fold, TextMark) { // a diff's: its texts searched
		l.To = 0
		return l
	}
	for l.From < l.To && chrome(text[l.From]) {
		l.From++
	}
	for l.To > l.From && chrome(text[l.To-1]) {
		l.To--
	}
	if l.From == l.To {
		return l
	}
	l.end = ansi.StringWidth(string(text[:l.To]))
	for i := l.To; i < len(text); i++ {
		if borderRune(text[i]) { // its card's: a blank before it
			l.limit = ansi.StringWidth(string(text[:i])) - 1
			break
		}
	}
	word := l.From
	for word < l.To && text[word] != ' ' {
		word++
	}
	l.first = ansi.StringWidth(string(text[l.From:word]))
	return l
}

func SmartCase(q string) bool { return strings.ContainsFunc(q, unicode.IsUpper) }

// FindAll: q's matches in lines, none over another
func FindAll(lines []SearchLine, q string) []Hit {
	word := []rune(q)
	if len(word) == 0 {
		return nil
	}
	exact := SmartCase(q)
	if !exact {
		for i, r := range word {
			word[i] = unicode.ToLower(r)
		}
	}
	runes := func(l SearchLine) []rune {
		if exact {
			return l.Text
		}
		return l.low
	}
	match := func(line, at int) []HitSpan {
		var h []HitSpan
		from := at
		for i := 0; i < len(word); {
			l := lines[line]
			if at < l.To {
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
			h = append(h, HitSpan{line, from, at})
			line++
			at = lines[line].From
			from = at
		}
		if at > from {
			h = append(h, HitSpan{line, from, at})
		}
		return h
	}
	var out []Hit
	line, at := 0, 0
	for line < len(lines) {
		at = max(at, lines[line].From)
		if at >= lines[line].To {
			line, at = line+1, 0
			continue
		}
		h := match(line, at)
		if h == nil {
			at++
			continue
		}
		out = append(out, Hit{Spans: h})
		line, at = h[len(h)-1].Line, h[len(h)-1].To
	}
	return out
}

func (s Slid) id() string { return fmt.Sprintf("cut:%d:%d:%d", s.Hunk, s.Line, s.At) }

// wrapsTo: whether next carries on l's text, wrapped: its first word had no
// room left on l. tight: maybe no space between them (a word too long, cut,
// or one cut after its hyphen).
func (l SearchLine) wrapsTo(next SearchLine) (wraps, tight bool) {
	if l.From == l.To || next.From == next.To || l.end+1+next.first <= l.limit {
		return false, false
	}
	return true, l.end >= l.limit || l.Text[l.To-1] == '-'
}
