package main

import (
	"deck/turns"
	"deck/ui"
	"strconv"
	"strings"
	"time"
)

// What the search finds in folded text: tool runs, a command's output, a
// resolved thread or a hidden comment. Gone to, a fold alone unfolds, until
// another is gone to or the row or tab is left. An Agent tab is searched
// whole.

type foldTarget struct {
	fold  string
	k, at int
	file  string // the match's, k-th of its file's ("": of its fold)
}

func (m *model) searchTab() string {
	r := m.selected()
	if r == nil {
		return ""
	}
	return r.Key + "\n" + strconv.Itoa(m.shownTab())
}

func (m *model) searchOpen() string {
	if s := &m.search; s.open != "" && s.openOn == m.searchTab() {
		return s.open
	}
	return ""
}

func (m *model) searchesAgent(session string) bool {
	r := m.selected()
	return (m.search.Typing || m.search.Query != "") && r != nil && r.Session == session && session != "" && m.detailShown() && m.shownTab() == tabAgent
}

// searchPartial: the transcript's end only so far; all of it being read.
func (m *model) searchPartial() bool {
	r := m.selected()
	if r == nil || !m.searchesAgent(r.Session) {
		return false
	}
	log := m.logs[r.Session]
	return log != nil && !log.whole && !log.static && !log.waiting && log.err == ""
}

// runText: a run's text, whole, as searched folded; entries: how many, more
// coming: read again.
type runText struct {
	entries   int
	text, low string
}

// runMatches: q's matches in the run; its text cached.
func (log *agentLog) runMatches(i, end int, q string) int {
	id := log.first + i
	t, ok := log.texts[id]
	if !ok || t.entries != end-i {
		text := turns.RunText(log.entries[i:end])
		t = runText{end - i, text, ui.LowerRunes(text)}
		if log.texts == nil {
			log.texts = map[int]runText{}
		}
		log.texts[id] = t
	}
	if ui.SmartCase(q) {
		return strings.Count(t.text, q)
	}
	return strings.Count(t.low, ui.LowerRunes(q))
}

func (m *model) foldsIn(lines []ui.SearchLine, q string) []ui.Fold {
	r := m.selected()
	switch {
	case m.searchesAgent(r.Session):
		return m.agentFolds(m.logs[r.Session], lines, q)
	case m.shownTab() == tabActivity && prRow(r):
		return m.talkFolds(r.Key, m.details[detailKey(r)], q)
	}
	return nil
}

func (m *model) agentFolds(log *agentLog, lines []ui.SearchLine, q string) []ui.Fold {
	if log == nil {
		return nil
	}
	var folds []ui.Fold
	for i := range lines {
		id := lines[i].Fold
		if id == "" {
			continue
		}
		if n := len(folds); n > 0 && folds[n-1].Id == id {
			folds[n-1].To = i + 1
			continue
		}
		folds = append(folds, ui.Fold{Id: id, From: i, To: i + 1, Open: id == m.searchOpen()})
	}
	if len(folds) == 0 {
		return nil
	}
	counted := map[string]int{}
	for i, end := range log.runs() {
		counted[turns.RunID(log.first+i)] = log.runMatches(i, end, q)
	}
	for i := range folds {
		folds[i].N = counted[folds[i].Id]
	}
	return folds
}

// runs: log's runs, kept till its entries change
func (log *agentLog) runs() map[int]int {
	if log.runsOf == nil || log.runsIn != len(log.entries) {
		log.runsOf, log.runsIn = turns.Runs(log.entries), len(log.entries)
	}
	return log.runsOf
}

func (m *model) talkFolds(row string, d *detail, q string) []ui.Fold {
	if d == nil {
		return nil
	}
	s := &m.search
	if s.foldsFor != (foldsKey{row, q, m.gen}) {
		s.foldsFor, s.foldCounts = foldsKey{row, q, m.gen}, map[string]foldSize{}
	}
	// size: a fold's matches (n), its lines at the tab's width, and those
	// before its first stop.
	size := func(id string, inner int) foldSize {
		if z, ok := s.foldCounts[id]; ok {
			return z
		}
		z := foldSize{}
		for _, t := range d.Threads {
			if t.ID == id && t.Resolved {
				t := thread{Thread: t, unfolded: true}
				lines, _ := threadLinesStops(t, ui.Wide, m.now, time.Time{})
				z.n = ui.MatchesIn(lines, q)
				lines, stops := threadLinesStops(t, inner, m.now, m.lookSince)
				z.lines = len(lines)
				if len(stops) > 0 {
					z.before = stops[0].from
				}
			}
		}
		for _, h := range d.Hidden {
			if h.ID == id {
				z.n = ui.MatchesIn(hiddenLines(h, true, m.now, ui.Wide), q)
				z.lines = len(hiddenLines(h, true, m.now, inner))
			}
		}
		s.foldCounts[id] = z
		return z
	}
	var folds []ui.Fold
	open := m.talkOpen()
	for _, st := range m.paneStops {
		if st.fold == "" || len(folds) > 0 && folds[len(folds)-1].Id == st.fold {
			continue
		}
		z := size(st.fold, max(s.Width-4, 1))
		at := st.from - m.paneDrop
		f := ui.Fold{Id: st.fold, From: at, To: st.to - m.paneDrop, N: z.n}
		if st.fold == open {
			f.Open, f.From = true, at-z.before
			f.To = f.From + z.lines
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
