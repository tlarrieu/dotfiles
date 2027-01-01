package main

import (
	"deck/diff"
	"deck/pullrequest"
	"deck/settings"
	"deck/ui"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// searchDiff: a.rb with a needle on a kept line, on a changed one's both sides,
// two far past any window's edge, one after its hunk's; b.rb (viewed), its
// spec, one with none, noise with two
func searchDiff() string {
	far := strings.Repeat("far ", 90)
	var b strings.Builder
	file := func(path string, hunks ...string) {
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n%s", path, path, path, path, strings.Join(hunks, ""))
	}
	file("a.rb", "@@ -1,4 +1,4 @@\n kept needle\n-old needle 12\n+new needle 12\n plain\n+"+far+"needle and "+far+"Needle\n",
		"@@ -80,2 +81,3 @@ def needle_in\n eighty\n+more\n twelve needle\n")
	file("b.rb", "@@ -1,2 +1,3 @@\n one\n+a needle in b\n two\n")
	file("b_spec.rb", "@@ -1,2 +1,3 @@\n one\n+it finds a needle\n two\n")
	file("c.rb", "@@ -1,2 +1,3 @@\n one\n+nothing\n two\n")
	file("z.lock", "@@ -1,2 +1,3 @@\n one\n+needle needle\n two\n")
	return b.String()
}

// How many needles are in a.rb, its resolved thread's two with them; in all
const inA, inDiff = 9, 11

func searchDiffModel(t *testing.T, width int, full bool) *model {
	t.Helper()
	m, s := demoModel(t)
	m.width, m.height = width, 40
	m.specs = settings.DefaultSpecs
	m.focusFiles.file = filepath.Join(t.TempDir(), "code-focus")
	m.noiseHidden.file = filepath.Join(t.TempDir(), "noise-hidden")
	s.replies["github_pr_diff"] = searchDiff()
	s.replies["github_pr_head_oid"] = "abc123"
	s.replies["github_noise"] = `["*.lock"]`
	s.replies["github_viewed"] = `{"id": "PR_9", "files": {"b.rb": "VIEWED"}}`
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	d := m.details[detailKey(m.selected())]
	d.Threads = []pullrequest.Thread{
		{ID: "T1", Path: "a.rb", Line: 3, Side: "RIGHT", Author: "bob", Body: "Which needle?", At: m.now, Comment: "C1", Resolved: true,
			Replies: 1, Comments: []pullrequest.Comment{{Author: "me", Body: "That needle", At: m.now}}},
	}
	m.gen++
	if full {
		press(m, "tab")
		m.View()
	}
	press(m, "h")
	m.View()
	return m
}

// lit: the match I'm on's text, as drawn ("": out of the window)
func (s *search) lit(m *model) string {
	m.View()
	if s.At < 0 {
		return ""
	}
	at := s.Hits[s.At].Spans[0]
	if at.Line < m.paneFrom || at.Line >= m.paneTo {
		return ""
	}
	return string(s.Lines[at.Line].Text[at.From:at.To])
}

// A diff's every match gone to, in sight, once each, there and back: beside the
// list and full screen, split or not; the noise hidden's told
func TestSearchDiff(t *testing.T) {
	for _, width := range []int{110, 150, 240} {
		for _, full := range []bool{false, true} {
			if width == 110 && !full { // no room beside the list
				continue
			}
			t.Run(fmt.Sprintf("%d %v", width, full), func(t *testing.T) {
				m := searchDiffModel(t, width, full)
				s := &m.search
				press(m, "é")
				typed(m, "needle")
				press(m, "enter")
				if m.View(); len(s.Hits) != inDiff || s.At != 0 || s.noisy != 2 {
					t.Fatalf("%d of %d, %d in noise:\n%s", s.At+1, len(s.Hits), s.noisy, screen(m))
				}
				if !strings.Contains(bottomLine(m), "1/11 · 2 in noise") {
					t.Errorf("not told: %q", bottomLine(m))
				}
				for i := 1; i <= 2*inDiff; i++ {
					key, at := "n", i%inDiff
					if i > inDiff {
						key, at = "N", (2*inDiff-i)%inDiff
					}
					press(m, key)
					if got := s.lit(m); !strings.EqualFold(got, "needle") || s.At != at || len(s.Hits) != inDiff {
						t.Fatalf("%s, %d: on %q, %d of %d, not %d:\n%s", key, i, got, s.At+1, len(s.Hits), at+1, screen(m))
					}
					want := "a.rb"
					if at == inA {
						want = "b.rb"
					} else if at > inA {
						want = "b_spec.rb"
					}
					if s.Hits[at].File != want || full && shownFile(t, m) != want {
						t.Errorf("%s, %d: in %s, not %s", key, i, s.Hits[at].File, want)
					}
					if strings.Contains(m.View(), ui.FoldMark) {
						t.Fatal("a mark shown")
					}
				}
			})
		}
	}
}

// Its lines' numbers, its signs, its counts: not searched
func TestSearchDiffCodeAlone(t *testing.T) {
	m := searchDiffModel(t, 150, true)
	for q, want := range map[string]int{"12": 2, "81": 0, "+": 0, "│": 0, "def needle_in": 1, "_spec.rb": 1, "Needle": 1, "zzz": 0} {
		press(m, "é")
		typed(m, q)
		if m.View(); len(m.search.Hits) != want {
			t.Errorf("%q: %d, not %d", q, len(m.search.Hits), want)
		}
		press(m, "esc")
	}
	press(m, "h") // the noise shown: searched as the rest
	press(m, "é")
	typed(m, "needle")
	if m.View(); len(m.search.Hits) != inDiff+2 || m.search.noisy != 0 {
		t.Errorf("the noise shown: %d, %d in it", len(m.search.Hits), m.search.noisy)
	}
}

// As it's typed: the file shown its match's, back where it was as it's changed,
// esc'd
func TestSearchDiffTyped(t *testing.T) {
	for _, full := range []bool{false, true} {
		m := searchDiffModel(t, 150, full)
		s := &m.search
		before := m.View()
		press(m, "é")
		typed(m, "needle in b")
		if got := s.lit(m); got != "needle in b" {
			t.Fatalf("full %v: on %q:\n%s", full, got, screen(m))
		}
		typed(m, "x")
		if m.View(); full && shownFile(t, m) != "a.rb" || s.openFile != "" {
			t.Errorf("full %v: none, not back", full)
		}
		press(m, "backspace")
		if got := s.lit(m); got != "needle in b" {
			t.Errorf("full %v: again: on %q", full, got)
		}
		press(m, "esc")
		if got := m.View(); got != before {
			t.Errorf("full %v: esc: not as it was:\n%s\n%s", full, ansi.Strip(before), ansi.Strip(got))
		}
	}
}

// Full screen or no more: on the same match
func TestSearchDiffSwitch(t *testing.T) {
	m := searchDiffModel(t, 150, true)
	s := &m.search
	press(m, "é")
	typed(m, "needle")
	press(m, "enter")
	for i := range inDiff {
		m.View()
		if s.At != i {
			t.Fatalf("n: %d, not %d", s.At, i)
		}
		for range 2 {
			press(m, "tab")
			if got := s.lit(m); !strings.EqualFold(got, "needle") || s.At != i {
				t.Errorf("%d: full %v: on %q, %d", i, m.full(), got, s.At)
			}
		}
		press(m, "n")
	}
	drawn(m, "g", "g", "ctrl+n", "ctrl+n")
	if m.View(); s.At >= 0 && s.Hits[s.At].Shut {
		t.Error("on a match in a file not shown")
	}
	if got := shownFile(t, m); got != "c.rb" {
		t.Fatalf("on %s", got)
	}
	press(m, "N")
	if s.lit(m); shownFile(t, m) != "b_spec.rb" {
		t.Errorf("N: on %s", shownFile(t, m))
	}
}

// Line mode: its cursor on the match, a range to it, in its file alone
func TestSearchLineMode(t *testing.T) {
	for _, width := range []int{150, 240} {
		m := searchDiffModel(t, width, true)
		s := &m.search
		drawn(m, "C")
		press(m, "é")
		typed(m, "twelve")
		on := func() diff.Ref {
			m.View()
			_, _, l, _ := m.lineRange()
			return l
		}
		if got := on(); got != (diff.Ref{Side: "RIGHT", Num: 83}) {
			t.Fatalf("%d: on %+v", width, got)
		}
		press(m, "esc")
		if got := on(); got != (diff.Ref{Side: "RIGHT", Num: 1}) || !m.lineOn() {
			t.Errorf("%d: esc: on %+v", width, got)
		}
		press(m, "é")
		typed(m, "old needle")
		press(m, "enter")
		if got := on(); got != (diff.Ref{Side: "LEFT", Num: 2}) {
			t.Errorf("%d: a line gone: on %+v", width, got)
		}
		press(m, "é")
		typed(m, "in b")
		press(m, "enter")
		if got := on(); got != (diff.Ref{Side: "RIGHT", Num: 2}) || m.lines.path != "b.rb" || !m.lineOn() {
			t.Errorf("%d: another file: on %+v of %s", width, got, m.lines.path)
		}
		drawn(m, "esc", "ctrl+p")
		drawn(m, "g", "g", "C", "v")
		press(m, "é")
		typed(m, "plain")
		press(m, "enter")
		m.View()
		if f, _, _, l := m.lineRange(); m.lines.anchor < 0 || l != (diff.Ref{Side: "RIGHT", Num: 3}) || f == m.lines.at {
			t.Errorf("%d: a range: %+v from row %d, %+v", width, l, f, m.lines)
		}
		if len(s.Hits) != 1 {
			t.Errorf("%d: %d", width, len(s.Hits))
		}
	}
}

// Comment mode: its cursor on the comment matched
func TestSearchTalkMode(t *testing.T) {
	m := searchDiffModel(t, 150, true)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, pullrequest.Thread{ID: "T2", Path: "a.rb", Line: 1, Side: "RIGHT", Author: "bob", Body: "Here first", At: m.now, Comment: "C2"},
		pullrequest.Thread{ID: "T3", Path: "a.rb", Line: 81, Side: "RIGHT", Author: "bob", Body: "Then there", At: m.now, Comment: "C3"})
	m.gen++
	showTab(m, tabActivity)
	m.View()
	drawn(m, "c")
	if !m.talkOn() {
		t.Fatal("comment mode not on")
	}
	was := m.talk.key
	press(m, "é")
	typed(m, "then there")
	if m.View(); m.talk == nil || m.talk.key != "C3" {
		t.Fatalf("on %+v", m.talk)
	}
	press(m, "esc")
	if m.View(); m.talk == nil || m.talk.key != was {
		t.Errorf("esc: on %+v, not %s", m.talk, was)
	}
	press(m, "é")
	typed(m, "that needle")
	press(m, "enter")
	if got := m.search.lit(m); got != "That needle" {
		t.Errorf("a resolved one: on %q", got)
	}
}

// Beside the list, a viewed file opened for its match; a file marked: a line
// again
func TestSearchDiffViewed(t *testing.T) {
	m := searchDiffModel(t, 150, false)
	open := func() bool { return shown(m, "a needle in b") }
	if open() {
		t.Fatal("b.rb in full, viewed")
	}
	press(m, "é")
	typed(m, "needle in b")
	press(m, "enter")
	if !open() {
		t.Fatal("not opened")
	}
	press(m, "w") // the file atop: viewed no more or not, each its own
	if m.View(); m.search.openFile != "" || open() {
		t.Errorf("w: %q still the search's", m.search.openFile)
	}
}

// c, from a match: line mode on its line
func TestSearchThenLines(t *testing.T) {
	m := searchDiffModel(t, 150, true)
	press(m, "é")
	typed(m, "twelve")
	press(m, "enter")
	m.View()
	drawn(m, "C")
	if !m.lineOn() {
		t.Fatal("line mode not on")
	}
	if _, _, l, _ := m.lineRange(); l != (diff.Ref{Side: "RIGHT", Num: 83}) {
		t.Errorf("on %+v", l)
	}
}

// Local work: its notes with its code, one whose code's gone too; as many
// whichever file's shown
func TestSearchNotes(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	m.focusFiles.file = filepath.Join(t.TempDir(), "code-focus")
	r := localWork(t, m, s, searchDiff(), "")
	showTab(m, tabDiff)
	m.workNotes = map[string][]*workNote{m.notesKey(r): {
		{id: 1, path: "b.rb", first: diff.Ref{Side: "RIGHT", Num: 2}, last: diff.Ref{Side: "RIGHT", Num: 2}, text: "Rename this needle"},
		{id: 2, path: "b_spec.rb", first: diff.Ref{Side: "RIGHT", Num: 9}, last: diff.Ref{Side: "RIGHT", Num: 9}, text: "No needle here", outdated: true,
			code: []ui.DiffLine{{Sign: '+', Num: 9, Text: "a needle gone"}}},
	}}
	m.gen++
	press(m, "tab")
	m.View()
	press(m, "é")
	typed(m, "needle")
	press(m, "enter")
	m.View()
	total := len(m.search.Hits)
	if want := inDiff - 2 + 2 + 3; total != want { // no thread; its noise as any file; three in notes.
		t.Errorf("%d, not %d", total, want)
	}
	for i := range total {
		if got := m.search.lit(m); !strings.EqualFold(got, "needle") || m.search.At != i || len(m.search.Hits) != total {
			t.Fatalf("%d: on %q, %d of %d, in %s", i, got, m.search.At, len(m.search.Hits), shownFile(t, m))
		}
		press(m, "n")
	}
}

// A line slid to a match far in it, then written shorter: from its start
// again, its match found there
func TestSearchDiffShorter(t *testing.T) {
	for _, width := range []int{170, 260} { // unified, side by side
		for _, full := range []bool{false, true} {
			m := searchDiffModel(t, width, full)
			press(m, "é")
			press(m, strings.Split("needle", "")...)
			press(m, "enter")
			for i := 0; m.search.slidIn == ""; i++ {
				if i > inDiff {
					t.Fatal("no line slid")
				}
				press(m, "n")
				m.View()
			}
			far := strings.Repeat("far ", 90)
			d := parseDiff(strings.Replace(searchDiff(), far+"needle and "+far+"Needle", "short needle", 1))
			m.Update(diffMsg{key: diffKey(m.selected()), d: d})
			wantIn(t, screen(m), "short needle")
		}
	}
}

func TestOccurrences(t *testing.T) {
	for _, c := range []struct {
		text, q string
		want    []int
	}{{"été, Été", "été", []int{0, 5}}, {"aaaa", "aa", []int{0, 2}}, {"日本 a日本", "日本", []int{0, 4}}, {"a", "", nil}, {"Éa", "É", []int{0}}} {
		if got := ui.Occurrences(c.text, c.q); !slices.Equal(got, c.want) {
			t.Errorf("%q in %q: %v, want %v", c.q, c.text, got, c.want)
		}
	}
	// where they're lit, wide characters before them
	hits, _ := ui.TextHits(ui.NewSearchLine("  日本ab日本ab", 80), 0, []ui.RowText{{Text: "日本ab日本ab", Col: 2, Room: 20}}, "ab", "")
	if len(hits) != 2 || hits[0].Spans[0] != (ui.HitSpan{Line: 0, From: 4, To: 6}) || hits[1].Spans[0] != (ui.HitSpan{Line: 0, From: 8, To: 10}) {
		t.Errorf("lit: %+v", hits)
	}
}
