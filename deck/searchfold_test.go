package main

import (
	"deck/pullrequest"
	"deck/transcript"
	"deck/turns"
	"deck/ui"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// foldRun: tools run one after another, a needle deep in what one returned, one
// in an edit
func foldRun() []transcript.Entry {
	var out []string
	for i := range 60 {
		out = append(out, fmt.Sprintf("row %d", i))
	}
	out[40] += " needle"
	out[50] += " " + strings.Repeat("far ", 40) + "needle"
	return []transcript.Entry{
		{Kind: transcript.Tool, Name: "Bash", Text: "make", Input: `{"command":"make\tall","description":"Build it"}`},
		{Kind: transcript.Result, Text: strings.Join(out, "\n"), Lines: 60},
		{Kind: transcript.Tool, Name: "Edit", Text: "a.go", Input: `{"file_path":"a.go","old_string":"x := 1\n","new_string":"needle := 2\nneedles(needle)\n"}`},
		{Kind: transcript.Result, Text: "ok", Lines: 1},
	}
}

// foldedModel: an Agent tab, a needle said, a run of tools holding five,
// another said, one more in a command's output, past what it shows
func foldedModel(t *testing.T) *model {
	t.Helper()
	m := searchModel(t)
	said := func(s string) transcript.Entry { return transcript.Entry{Kind: transcript.Text, Text: s} }
	entries := []transcript.Entry{{Kind: transcript.Prompt, Text: "Go"}, said("first needle")}
	entries = append(append(entries, foldRun()...), said("second needle"))
	entries = append(entries, transcript.Entry{Kind: transcript.Output, Text: strings.Repeat("line\n", 40) + "needle"}, said("the end"))
	m.logs[m.selected().Session] = &agentLog{static: true, entries: entries}
	m.View()
	return m
}

// here: the line of the match I'm on, as it's shown
func (s *search) here(m *model) string {
	m.View()
	if s.At < 0 {
		return ""
	}
	l := s.Lines[s.Hits[s.At].Spans[0].Line]
	return strings.TrimSpace(string(l.Text[l.From:l.To]))
}

// Folded tools: their matches counted; gone to, that run alone unfolded, whole;
// folded again past it
func TestSearchFolds(t *testing.T) {
	m := foldedModel(t)
	s := &m.search
	press(m, "g", "g", "é")
	typed(m, "needle")
	press(m, "enter")
	if got := s.here(m); got != "\uf5ee first needle" || len(s.Hits) != 8 {
		t.Fatalf("on %q, of %d", got, len(s.Hits))
	}
	if s.open != "" {
		t.Fatalf("unfolded with nothing in it gone to: %q", s.open)
	}
	folded := len(s.Lines)
	for i, want := range []string{"row 40 needle", "row 50 far", "+ needle := 2", "+ needles(needle)", "+ needles(needle)", "\uf5ee second needle", "needle", "\uf5ee first needle"} {
		press(m, "n")
		got := s.here(m)
		if !strings.HasPrefix(got, want) && !(i == 1 && strings.Contains(got, "needle")) {
			t.Fatalf("n, %d: on %q, not %q", i+1, got, want)
		}
		if s.At != (i+1)%8 || len(s.Hits) != 8 {
			t.Errorf("n, %d: %d of %d", i+1, s.At+1, len(s.Hits))
		}
		line := s.Hits[s.At].Spans[0].Line
		if line < m.paneFrom || line >= m.paneTo {
			t.Errorf("n, %d: out of sight", i+1)
		}
		if tools := i < 5; tools != (s.open == turns.RunID(2)) || !tools && i != 6 && len(s.Lines) != folded {
			t.Errorf("n, %d: unfolded %q, %d lines (folded: %d)", i+1, s.open, len(s.Lines), folded)
		}
		if strings.Contains(m.View(), ui.FoldMark) {
			t.Fatal("a fold's mark shown")
		}
	}
	press(m, "N", "N")
	if got := s.here(m); got != "\uf5ee second needle" {
		t.Errorf("NN: on %q", got)
	}
	press(m, "N")
	if got := s.here(m); got != "+ needles(needle)" || s.At != 5 {
		t.Errorf("N into the run: on %q, %d", got, s.At)
	}
	// esc: left as it is, to read; another row: folded again
	from := m.paneFrom
	press(m, "esc")
	if m.View(); s.open == "" || m.paneFrom != from {
		t.Errorf("esc: %q unfolded, from %d, not %d", s.open, m.paneFrom, from)
	}
	key := m.selected().Key
	m.move(0)
	m.View()
	pickKey(t, m, key)
	m.tab, m.tabRow = tabAgent, key
	if m.View(); m.searchOpen() != "" {
		t.Errorf("back on it: %q unfolded", s.open)
	}
}

// As it's typed: unfolded for its match, folded again once it's none, or esc
func TestSearchFoldsTyped(t *testing.T) {
	m := foldedModel(t)
	s := &m.search
	before := m.View()
	press(m, "?")
	typed(m, "row 40")
	if got := s.here(m); got != "row 40 needle" || s.open == "" {
		t.Fatalf("on %q, unfolded %q", got, s.open)
	}
	typed(m, "x")
	if m.View(); s.open != "" || !strings.Contains(typedOver(m), "no match") {
		t.Errorf("nothing found: %q unfolded, told %q", s.open, typedOver(m))
	}
	press(m, "backspace")
	m.View()
	press(m, "esc")
	if m.View() != before {
		t.Error("esc: not as it was")
	}
	m.toolsOpen = true // h: what a tool returned still cut short
	press(m, "?")
	typed(m, "row 40")
	press(m, "enter")
	if got := s.here(m); got != "row 40 needle" {
		t.Errorf("tools unfolded: on %q", got)
	}
	press(m, "h")
	if m.View(); s.open != "" {
		t.Errorf("h: %q unfolded still", s.open)
	}
}

// Folded, as many matches counted as unfolded has, however wide
func TestFoldCounts(t *testing.T) {
	run := foldRun()
	log := &agentLog{entries: run}
	for _, q := range []string{"needle", "Needle", "row 4", "far far", "make    all", "Build it", "a.go", "- x", "Bash", "zzz", "ok"} {
		n := log.runMatches(0, len(run), q)
		for _, width := range []int{24, 61, 80, 200} {
			var lines []ui.SearchLine
			for _, l := range turns.WholeRun(run, width) {
				lines = append(lines, ui.NewSearchLine(l, width))
			}
			if got := len(ui.FindAll(lines, q)); got != n {
				t.Errorf("%q, %d wide: %d, folded %d", q, width, got, n)
			}
		}
	}
}

// Its transcript longer than what deck keeps of it: all of it, searched
func TestSearchWholeTranscript(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	r := m.selected()
	r.Agent = "idle"
	path := filepath.Join(t.TempDir(), "s.jsonl")
	var b strings.Builder
	fmt.Fprintln(&b, `{"type":"user","message":{"content":"the oldest needle"}}`)
	for i := range keepEntries + 50 {
		fmt.Fprintf(&b, `{"type":"assistant","message":{"content":[{"type":"text","text":"answer %d"}]}}`+"\n", i)
	}
	putFile(t, path, b.String())
	m.where = func(string) (string, string) { return path, "claude" }
	delete(m.logs, r.Session)
	m.tab, m.tabRow, m.detailFull = tabAgent, r.Key, true
	poll := func() {
		m.pollArmed = false
		if cmd := m.pollTranscript(); cmd != nil {
			m.Update(cmd())
		}
	}
	poll()
	m.View()
	log := m.logs[r.Session]
	if len(log.entries) != keepEntries || log.whole {
		t.Fatalf("%d entries, whole %v", len(log.entries), log.whole)
	}
	press(m, "?")
	typed(m, "needle")
	if b := typedOver(m); !strings.Contains(b, "reading…") {
		t.Errorf("not all read, told %q", b)
	}
	poll()
	if got := m.search.here(m); !strings.Contains(got, "the oldest needle") || !log.whole {
		t.Fatalf("all read: on %q (whole %v, %d entries)", got, log.whole, len(log.entries))
	}
	if b := typedOver(m); !strings.Contains(b, "1/1") || strings.Contains(b, "…") {
		t.Errorf("told %q", b)
	}
	press(m, "enter")
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprintln(f, `{"type":"assistant","message":{"content":[{"type":"text","text":"more"}]}}`)
	poll()
	if len(log.entries) != keepEntries+52 || !log.whole {
		t.Errorf("more: %d entries, whole %v", len(log.entries), log.whole)
	}
	press(m, "esc", "G")
	m.View()
	fmt.Fprintln(f, `{"type":"assistant","message":{"content":[{"type":"text","text":"more still"}]}}`)
	f.Close()
	poll()
	if len(log.entries) != keepEntries || log.whole || log.first != 53 {
		t.Errorf("searched no more: %d entries, whole %v, %d let go of", len(log.entries), log.whole, log.first)
	}
}

// What was cut from its start: told so, read once scrolled up to, let go of
// again at the bottom
func TestReadOlder(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	r := m.selected()
	r.Agent = "idle"
	path := filepath.Join(t.TempDir(), "s.jsonl")
	var b strings.Builder
	fmt.Fprintln(&b, `{"type":"user","message":{"content":"the oldest prompt"}}`)
	for i := range keepEntries + 50 {
		fmt.Fprintf(&b, `{"type":"assistant","message":{"content":[{"type":"text","text":"answer %d."}]}}`+"\n", i)
	}
	putFile(t, path, b.String())
	m.where = func(string) (string, string) { return path, "claude" }
	delete(m.logs, r.Session)
	m.tab, m.tabRow, m.detailFull = tabAgent, r.Key, true
	poll := func() {
		m.pollArmed = false
		if cmd := m.pollTranscript(); cmd != nil {
			m.Update(cmd())
		}
	}
	poll()
	m.View()
	poll()
	log := m.logs[r.Session]
	if m.older != "" || log.whole {
		t.Fatal("at the bottom: all of it read")
	}
	press(m, "g", "g")
	if v := screen(m); !strings.Contains(v, "What came before isn't shown") && !strings.Contains(v, "Reading what came before") {
		t.Fatalf("cut, not told:\n%s", v)
	}
	if !shown(m, "answer 50.") {
		t.Fatalf("not at the top of what's kept:\n%s", screen(m))
	}
	poll()
	if !log.whole || len(log.entries) != keepEntries+51 || m.older != "" {
		t.Fatalf("scrolled up to: %d entries, whole %v", len(log.entries), log.whole)
	}
	// answer 50: under the prompt, pinned now that it's known
	if !shown(m, "answer 52.") {
		t.Errorf("what I was reading went:\n%s", screen(m))
	}
	press(m, "g", "g")
	if v := screen(m); !strings.Contains(v, "the oldest prompt") || strings.Contains(v, "what came before") || strings.Contains(v, "What came before") {
		t.Errorf("its start:\n%s", v)
	}
	press(m, "G")
	m.View()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprintln(f, `{"type":"assistant","message":{"content":[{"type":"text","text":"more"}]}}`)
	f.Close()
	poll()
	m.View()
	poll()
	if len(log.entries) != keepEntries || log.whole {
		t.Errorf("back at the bottom: %d entries, whole %v", len(log.entries), log.whole)
	}
}

// A resolved thread, a hidden comment: found in, unfolded alone
func TestSearchResolved(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	d := m.details[detailKey(m.selected())]
	d.Threads = []pullrequest.Thread{
		{ID: "t1", Path: "a.go", Line: 3, Author: "zed", Body: "open haystack", Comment: "c1"},
		{ID: "t2", Path: "b.go", Line: 4, Author: "zed", Body: "a needle there", Resolved: true, Comment: "c2", Replies: 1,
			Hunk: []string{"@@ -1,2 +4,1 @@", "+call(needle)"}, HunkNew: 4, HunkOld: 1, Side: "RIGHT", Comments: []pullrequest.Comment{{Author: "me", Body: "no needle left", ID: "c3"}}},
	}
	d.Hidden = []pullrequest.Review{{ID: "h1", Author: "zed", Body: "one hidden needle", Hidden: "outdated", At: m.now}}
	d.Comments, d.Reviews = nil, nil
	m.gen++
	m.detailFull = true
	showTab(m, tabActivity)
	m.View()
	folded := screen(m)
	press(m, "é")
	typed(m, "needle")
	press(m, "enter")
	s := &m.search
	var got []string
	for range 5 {
		got = append(got, s.open+": "+s.here(m))
		press(m, "n")
	}
	if len(s.Hits) != 4 {
		t.Fatalf("%d matches: %q", len(s.Hits), got)
	}
	for i, want := range []string{"needle", "needle", "needle", "needle"} {
		if !strings.Contains(got[i], want) {
			t.Errorf("%d: on %q", i, got[i])
		}
	}
	if got[4] != got[0] || !slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, "h1: ") }) || !slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, "t2: ") }) {
		t.Errorf("gone to %q", got)
	}
	press(m, "esc")
	s.open = ""
	m.detailEdge(true)
	if v := screen(m); v != folded {
		t.Errorf("folded again: not as it was\n%s\nwas\n%s", v, folded)
	}
}
