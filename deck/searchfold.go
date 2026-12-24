package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"deck/transcript"
)

// What the search (see search.go) finds in what's folded: an Agent tab's
// tools, run one after another on a line, what they returned cut short; a
// command of mine's output, cut too; a resolved thread, a hidden comment.
// Its matches counted with the tab's, where it's folded; gone to, it alone
// unfolded, whole, till another's gone to, or the row or tab left (esc: as
// it is, to read). An Agent tab searched: its transcript read whole (see
// pollTranscript), not its end alone

// fold: what's folded in a tab, on its lines from to to; how many matches
// it has, unfolded; open: unfolded now
type fold struct {
	id       string
	from, to int
	n        int
	open     bool
}

// foldTarget: the match to go to, the tab drawn again, its fold unfolded:
// its k-th; in none: the tab's at-th
type foldTarget struct {
	fold  string
	k, at int
	file  string // the match's, k-th of its file's ("": of its fold)
}

// searchTab: the row's and tab's shown (what's unfolded by the search is its)
func (m *model) searchTab() string {
	r := m.selected()
	if r == nil {
		return ""
	}
	return r.Key + "\n" + strconv.Itoa(m.shownTab())
}

// searchOpen: what the search unfolded in the tab shown ("": nothing)
func (m *model) searchOpen() string {
	if s := &m.search; s.open != "" && s.openOn == m.searchTab() {
		return s.open
	}
	return ""
}

// searchesAgent: whether session's Agent tab, shown, is searched
func (m *model) searchesAgent(session string) bool {
	r := m.selected()
	return (m.search.typing || m.search.query != "") && r != nil && r.Session == session && session != "" && m.detailShown() && m.shownTab() == tabAgent
}

// searchPartial: whether the tab searched isn't all there yet: a
// transcript's end alone, all of it being read
func (m *model) searchPartial() bool {
	r := m.selected()
	if r == nil || !m.searchesAgent(r.Session) {
		return false
	}
	log := m.logs[r.Session]
	return log != nil && !log.whole && !log.static && !log.waiting && log.err == ""
}

// The Agent tab's

// turnsView: how transcriptTurns draws: its tools unfolded (see tools.go);
// one run of them whole (its id, see runID; "": none); the lines of each
// told apart, for the search (marked: see foldMark); first: how many
// entries came before those given
type turnsView struct {
	open   bool
	whole  string
	marked bool
	first  int
}

// runID: a run's of tools, by its first entry's place in the transcript
func runID(at int) string { return "run" + strconv.Itoa(at) }

// foldRuns: entries' runs, each one's first entry to past its last: tools
// one after another, with what they returned; a command's output of mine
func foldRuns(entries []transcript.Entry) map[int]int {
	tool := func(e transcript.Entry) bool { return e.Kind == transcript.Tool || e.Kind == transcript.Result }
	runs := map[int]int{}
	for i := 0; i < len(entries); {
		end := i + 1
		switch {
		case tool(entries[i]):
			for end < len(entries) && tool(entries[end]) {
				end++
			}
			runs[i] = end
		case entries[i].Kind == transcript.Output:
			runs[i] = end
		}
		i = end
	}
	return runs
}

// foldMark: what tells a line's its run's: zero cells wide, an escape
// sequence nothing reads, taken out before it's shown (see unmarked)
const foldMark, foldMarkEnd = "\x1b_deck-fold:", "\x1b\\"

func markFold(id, line string) string { return foldMark + id + foldMarkEnd + line }

// foldOf: the run a line's marked as ("": none)
func foldOf(line string) string {
	_, rest, ok := strings.Cut(line, foldMark)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, foldMarkEnd)
	return id
}

// unmarked: lines without their marks (themselves, none on them)
func unmarked(lines []string) []string {
	out := lines
	for i, l := range lines {
		id := foldOf(l)
		if id == "" {
			continue
		}
		if &out[0] == &lines[0] {
			out = slices.Clone(lines)
		}
		out[i] = strings.ReplaceAll(l, foldMark+id+foldMarkEnd, "")
	}
	return out
}

// runLine: a line of a run, whole: what's before it (its first line's, its
// others'), its text, its style; bold: how much of its text is a tool's name
type runLine struct {
	lead, rest string
	text       string
	style      lipgloss.Style
	name       int
}

// runLines: a run's lines, whole: each call, what an edit changes, all it
// returned. Drawn (see runWhole), searched folded (see runText): the same
func runLines(entries []transcript.Entry) []runLine {
	var out []runLine
	split := func(s string) []string { return strings.Split(strings.ReplaceAll(s, "\t", "    "), "\n") }
	for _, e := range entries {
		switch e.Kind {
		case transcript.Tool:
			r := toolInput(e.Name, json.RawMessage(e.Input))
			what := toolAsk(r)
			if what == "" {
				what = e.Text
			}
			for i, l := range split(what) {
				if i == 0 {
					out = append(out, runLine{green.Render("● "), "    ", e.Name + " " + l, dim, len(e.Name)})
				} else {
					out = append(out, runLine{"    ", "    ", l, dim, 0})
				}
			}
			for _, c := range changesAsked(r) {
				style := red
				if strings.HasPrefix(c, "+") {
					style = green
				}
				out = append(out, runLine{"    ", "      ", c, style, 0})
			}
		case transcript.Result:
			style := dim
			if e.Error {
				style = red
			}
			for i, l := range foldLines(e.Text, 0, true) {
				lead := "    "
				if i == 0 {
					lead = dim.Render("  ⎿ ")
				}
				out = append(out, runLine{lead, "    ", l, style, 0})
			}
			out = append(out, runLine{})
		case transcript.Output:
			for _, l := range foldLines(e.Text, 0, true) {
				out = append(out, runLine{"  ", "  ", l, dim, 0})
			}
			out = append(out, runLine{})
		}
	}
	return out
}

// runWhole: a run unfolded, whole, width wide: nothing cut
func runWhole(entries []transcript.Entry, width int) []string {
	var out []string
	for _, l := range runLines(entries) {
		if l.text == "" && l.lead == "" {
			out = append(out, "")
			continue
		}
		style := l.style
		if l.name > 0 {
			style = plain()
		}
		for i, part := range wrap(l.text, max(width-max(w(l.lead), w(l.rest)), 1), style) {
			lead := l.rest
			if i == 0 {
				lead = l.lead
				if l.name > 0 {
					if name, rest, ok := strings.Cut(part, " "); ok && len(name) == l.name {
						part = bold.Render(name) + dim.Render(" "+rest)
					}
				}
			} else if l.name > 0 {
				part = dim.Render(part)
			}
			out = append(out, lead+part)
		}
	}
	return out
}

// changesAsked: what an edit asked for changes, a file written holds, whole:
// its lines gone (-), those come (+) (see changeAsked)
func changesAsked(r *agentRequest) []string {
	var out []string
	for _, e := range editsAsked(r) {
		for _, side := range []struct{ text, sign string }{{e.Old, "- "}, {e.New, "+ "}} {
			if side.text == "" {
				continue
			}
			for _, l := range strings.Split(strings.TrimSuffix(strings.ReplaceAll(side.text, "\t", "    "), "\n"), "\n") {
				out = append(out, side.sign+l)
			}
		}
	}
	return out
}

// runText: a run's text, whole, as searched while it's folded; lowered too;
// of how many entries (more came: read again)
type runText struct {
	entries   int
	text, low string
}

func lowerRunes(s string) string { return strings.Map(unicode.ToLower, s) }

// runMatches: how many matches of q the run of log from its entry i to end
// has, its text kept
func (log *agentLog) runMatches(i, end int, q string) int {
	id := log.first + i
	t, ok := log.texts[id]
	if !ok || t.entries != end-i {
		var lines []string
		for _, l := range runLines(log.entries[i:end]) {
			lines = append(lines, strings.TrimSpace(l.text))
		}
		text := strings.Join(lines, "\n")
		t = runText{end - i, text, lowerRunes(text)}
		if log.texts == nil {
			log.texts = map[int]runText{}
		}
		log.texts[id] = t
	}
	if smartCase(q) {
		return strings.Count(t.text, q)
	}
	return strings.Count(t.low, lowerRunes(q))
}

// foldsIn: the tab shown's folds, in lines (as drawn), their matches of q
// counted
func (m *model) foldsIn(lines []searchLine, q string) []fold {
	r := m.selected()
	switch {
	case m.searchesAgent(r.Session):
		return m.agentFolds(m.logs[r.Session], lines, q)
	case m.shownTab() == tabDiscussion && prRow(r):
		return m.talkFolds(r.Key, m.details[detailKey(r)], q)
	}
	return nil
}

func (m *model) agentFolds(log *agentLog, lines []searchLine, q string) []fold {
	if log == nil {
		return nil
	}
	var folds []fold
	for i := range lines {
		id := lines[i].fold
		if id == "" {
			continue
		}
		if n := len(folds); n > 0 && folds[n-1].id == id {
			folds[n-1].to = i + 1
			continue
		}
		folds = append(folds, fold{id: id, from: i, to: i + 1, open: id == m.searchOpen()})
	}
	if len(folds) == 0 {
		return nil
	}
	counted := map[string]int{}
	for i, end := range log.runs() {
		counted[runID(log.first+i)] = log.runMatches(i, end, q)
	}
	for i := range folds {
		folds[i].n = counted[folds[i].id]
	}
	return folds
}

// runs: log's runs (see foldRuns), kept till its entries change
func (log *agentLog) runs() map[int]int {
	if log.runsOf == nil || log.runsIn != len(log.entries) {
		log.runsOf, log.runsIn = foldRuns(log.entries), len(log.entries)
	}
	return log.runsOf
}

// The Discussion tab's

// talkFolds: its resolved threads, its hidden comments, on their stops'
// lines (see stop.fold)
func (m *model) talkFolds(row string, d *detail, q string) []fold {
	if d == nil {
		return nil
	}
	s := &m.search
	if s.foldsFor != (foldsKey{row, q, m.gen}) {
		s.foldsFor, s.foldCounts = foldsKey{row, q, m.gen}, map[string]foldSize{}
	}
	const wide = 100 // (as wide as it's counted: wrapped or not, found the same)
	// size: a fold's, unfolded: its matches; its lines at the tab's width,
	// how many of them come before its first stop
	size := func(id string, inner int) foldSize {
		if z, ok := s.foldCounts[id]; ok {
			return z
		}
		z := foldSize{}
		count := func(lines []string) int {
			at := make([]searchLine, len(lines))
			for i, l := range lines {
				at[i] = newSearchLine(l, wide)
			}
			return len(findAll(at, q))
		}
		for _, t := range d.Threads {
			if t.ID == id && t.Resolved {
				t.Unfolded = true
				lines, _ := threadLinesStops(t, wide, m.now, time.Time{})
				z.n = count(lines)
				lines, stops := threadLinesStops(t, inner, m.now, m.lookSince)
				z.lines = len(lines)
				if len(stops) > 0 {
					z.before = stops[0].from
				}
			}
		}
		for _, h := range d.Hidden {
			if h.ID == id {
				z.n = count(hiddenLines(h, true, m.now, wide))
				z.lines = len(hiddenLines(h, true, m.now, inner))
			}
		}
		s.foldCounts[id] = z
		return z
	}
	var folds []fold
	open := m.talkOpen()
	for _, st := range m.paneStops {
		if st.fold == "" || len(folds) > 0 && folds[len(folds)-1].id == st.fold {
			continue
		}
		z := size(st.fold, max(s.width-4, 1))
		at := st.from - m.paneDrop // (as drawn: its card's top border the head's, see paneBody)
		f := fold{id: st.fold, from: at, to: st.to - m.paneDrop, n: z.n}
		if st.fold == open {
			f.open, f.from = true, at-z.before
			f.to = f.from + z.lines
		}
		folds = append(folds, f)
	}
	return folds
}

type foldsKey struct {
	row, q string
	gen    int
}

type foldSize struct{ n, lines, before int }

// withFolds: hits, the tab's as drawn, those of folds where they are: one
// folded, its matches unfolded, at its first line (what it shows of them
// lit, not gone to: glow); one unfolded, its own
func withFolds(hits []hit, folds []fold) (all, glow []hit) {
	at := 0
	for _, f := range folds {
		for at < len(hits) && hits[at].spans[0].line < f.from {
			all = append(all, hits[at])
			at++
		}
		k := 0
		for ; at < len(hits) && hits[at].spans[0].line < f.to; at++ {
			switch h := hits[at]; {
			case f.open:
				h.fold, h.k = f.id, k
				all = append(all, h)
				k++
			case f.n > 0:
				glow = append(glow, h)
			}
		}
		if !f.open {
			for k := range f.n {
				all = append(all, hit{spans: []hitSpan{{line: f.from}}, fold: f.id, k: k, closed: true})
			}
		}
	}
	return append(all, hits[at:]...), glow
}
