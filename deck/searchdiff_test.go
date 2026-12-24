package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"deck/settings"
)

// searchDiff: a.rb with a needle on a kept line, on a changed one's both
// sides, two far past any window's edge, one after its hunk's; b.rb (viewed),
// its spec, one with none, noise with two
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
	d.Threads = []thread{
		{ID: "T1", Path: "a.rb", Line: 3, Side: "RIGHT", Author: "bob", Body: "Which needle?", At: m.now, Comment: "C1", Resolved: true,
			Replies: 1, Comments: []comment{{Author: "me", Body: "That needle", At: m.now}}},
	}
	m.gen++
	if full {
		press(m, "tab")
		m.View()
	}
	press(m, "h") // (its noise hidden)
	m.View()
	return m
}

// lit: the match I'm on's text, as drawn ("": out of the window)
func (s *search) lit(m *model) string {
	m.View()
	if s.at < 0 {
		return ""
	}
	at := s.hits[s.at].spans[0]
	if at.line < m.paneFrom || at.line >= m.paneTo {
		return ""
	}
	return string(s.lines[at.line].text[at.from:at.to])
}

// A diff's every match gone to, in sight, once each, there and back: beside
// the list and full screen, split or not; the noise hidden's told
func TestSearchDiff(t *testing.T) {
	for _, width := range []int{110, 150, 240} {
		for _, full := range []bool{false, true} {
			if width == 110 && !full { // (no room beside the list)
				continue
			}
			t.Run(fmt.Sprintf("%d %v", width, full), func(t *testing.T) {
				m := searchDiffModel(t, width, full)
				s := &m.search
				press(m, "é")
				typed(m, "needle")
				press(m, "enter")
				if m.View(); len(s.hits) != inDiff || s.at != 0 || s.noisy != 2 {
					t.Fatalf("%d of %d, %d in noise:\n%s", s.at+1, len(s.hits), s.noisy, ansi.Strip(m.View()))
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
					if got := s.lit(m); !strings.EqualFold(got, "needle") || s.at != at || len(s.hits) != inDiff {
						t.Fatalf("%s, %d: on %q, %d of %d, not %d:\n%s", key, i, got, s.at+1, len(s.hits), at+1, ansi.Strip(m.View()))
					}
					want := "a.rb"
					if at == inA {
						want = "b.rb"
					} else if at > inA {
						want = "b_spec.rb"
					}
					if s.hits[at].file != want || full && shownFile(t, m) != want {
						t.Errorf("%s, %d: in %s, not %s", key, i, s.hits[at].file, want)
					}
					if strings.Contains(m.View(), foldMark) {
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
		if m.View(); len(m.search.hits) != want {
			t.Errorf("%q: %d, not %d", q, len(m.search.hits), want)
		}
		press(m, "esc")
	}
	press(m, "h") // (the noise shown: searched as the rest)
	press(m, "é")
	typed(m, "needle")
	if m.View(); len(m.search.hits) != inDiff+2 || m.search.noisy != 0 {
		t.Errorf("the noise shown: %d, %d in it", len(m.search.hits), m.search.noisy)
	}
}

// As it's typed: the file shown its match's, back where it was as it's
// changed, esc'd
func TestSearchDiffTyped(t *testing.T) {
	for _, full := range []bool{false, true} {
		m := searchDiffModel(t, 150, full)
		s := &m.search
		before := m.View()
		press(m, "é")
		typed(m, "needle in b")
		if got := s.lit(m); got != "needle in b" {
			t.Fatalf("full %v: on %q:\n%s", full, got, ansi.Strip(m.View()))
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
		if s.at != i {
			t.Fatalf("n: %d, not %d", s.at, i)
		}
		for range 2 {
			press(m, "tab")
			if got := s.lit(m); !strings.EqualFold(got, "needle") || s.at != i {
				t.Errorf("%d: full %v: on %q, %d", i, m.full(), got, s.at)
			}
		}
		press(m, "n")
	}
	// Another file by hand: on none, on from it
	drawn(m, "g", "g", "ctrl+n", "ctrl+n")
	if m.View(); s.at >= 0 && s.hits[s.at].shut {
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
		drawn(m, "c")
		press(m, "é")
		typed(m, "twelve")
		on := func() lineRef {
			m.View()
			_, _, l, _ := m.lineRange()
			return l
		}
		if got := on(); got != (lineRef{"RIGHT", 83}) {
			t.Fatalf("%d: on %+v", width, got)
		}
		press(m, "esc")
		if got := on(); got != (lineRef{"RIGHT", 1}) || !m.lineOn() {
			t.Errorf("%d: esc: on %+v", width, got)
		}
		press(m, "é")
		typed(m, "old needle")
		press(m, "enter")
		if got := on(); got != (lineRef{"LEFT", 2}) {
			t.Errorf("%d: a line gone: on %+v", width, got)
		}
		press(m, "é")
		typed(m, "in b")
		press(m, "enter")
		if got := on(); got != (lineRef{"RIGHT", 2}) || m.lines.path != "b.rb" || !m.lineOn() {
			t.Errorf("%d: another file: on %+v of %s", width, got, m.lines.path)
		}
		drawn(m, "esc", "ctrl+p")
		drawn(m, "g", "g", "c", "v")
		press(m, "é")
		typed(m, "plain")
		press(m, "enter")
		m.View()
		if f, _, _, l := m.lineRange(); m.lines.anchor < 0 || l != (lineRef{"RIGHT", 3}) || f == m.lines.at {
			t.Errorf("%d: a range: %+v from row %d, %+v", width, l, f, m.lines)
		}
		if len(s.hits) != 1 {
			t.Errorf("%d: %d", width, len(s.hits))
		}
	}
}

// Comment mode: its cursor on the comment matched
func TestSearchTalkMode(t *testing.T) {
	m := searchDiffModel(t, 150, true)
	d := m.details[detailKey(m.selected())]
	d.Threads = append(d.Threads, thread{ID: "T2", Path: "a.rb", Line: 1, Side: "RIGHT", Author: "bob", Body: "Here first", At: m.now, Comment: "C2"},
		thread{ID: "T3", Path: "a.rb", Line: 81, Side: "RIGHT", Author: "bob", Body: "Then there", At: m.now, Comment: "C3"})
	m.gen++
	showTab(m, tabDiscussion)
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
	open := func() bool { return strings.Contains(ansi.Strip(m.View()), "a needle in b") }
	if open() {
		t.Fatal("b.rb in full, viewed")
	}
	press(m, "é")
	typed(m, "needle in b")
	press(m, "enter")
	if !open() {
		t.Fatal("not opened")
	}
	press(m, "w") // (the file atop: viewed no more or not, each its own)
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
	drawn(m, "c")
	if !m.lineOn() {
		t.Fatal("line mode not on")
	}
	if _, _, l, _ := m.lineRange(); l != (lineRef{"RIGHT", 83}) {
		t.Errorf("on %+v", l)
	}
}

// The Pending tab: its notes with its code, one whose code's gone too; as
// many whichever file's shown
func TestSearchPending(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	m.focusFiles.file = filepath.Join(t.TempDir(), "code-focus")
	s.replies["work_diff"] = searchDiff()
	s.replies["work_pending"] = "# base unpushed\n" + searchDiff()
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	drain(m, m.fetchDetails())
	showTab(m, tabPending)
	m.workNotes = map[string][]*workNote{notesKey(r): {
		{id: 1, path: "b.rb", first: lineRef{"RIGHT", 2}, last: lineRef{"RIGHT", 2}, text: "Rename this needle"},
		{id: 2, path: "b_spec.rb", first: lineRef{"RIGHT", 9}, last: lineRef{"RIGHT", 9}, text: "No needle here", outdated: true,
			code: []diffLine{{'+', 9, "a needle gone", false, 0}}},
	}}
	m.gen++
	press(m, "tab")
	m.View()
	press(m, "é")
	typed(m, "needle")
	press(m, "enter")
	m.View()
	total := len(m.search.hits)
	if want := inDiff - 2 + 2 + 3; total != want { // (no thread; its noise as any file, none told; three in notes)
		t.Errorf("%d, not %d", total, want)
	}
	for i := range total {
		if got := m.search.lit(m); !strings.EqualFold(got, "needle") || m.search.at != i || len(m.search.hits) != total {
			t.Fatalf("%d: on %q, %d of %d, in %s", i, got, m.search.at, len(m.search.hits), shownFile(t, m))
		}
		press(m, "n")
	}
}
