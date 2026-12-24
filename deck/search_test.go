package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"deck/transcript"
)

func searched(width int, lines ...string) []searchLine {
	var out []searchLine
	for _, l := range lines {
		out = append(out, newSearchLine(l, width))
	}
	return out
}

// What's found in lines, any case but with a capital, wrapped or not, the
// cards' borders never
func TestFindAll(t *testing.T) {
	card := cardBox(wrap("The quick brown fox jumps over the lazy dog, the end", 20, plain()), 24)
	short := cardBox([]string{"one quick", "brown bread"}, 40)
	word := cardBox(wrap(strings.Repeat("x", 18)+"needle", 20, plain()), 24)
	for _, c := range []struct {
		name  string
		lines []string
		q     string
		want  int
	}{
		{"any case", card, "the", 3},
		{"its case, a capital in it", card, "The", 1},
		{"several words", card, "quick brown", 1},
		{"wrapped", card, "brown fox jumps over", 1},
		{"all of it", card, "The quick brown fox jumps over the lazy dog, the end", 1},
		{"two lines, not one wrapped", short, "quick brown", 0},
		{"a word cut", word, "needle", 1},
		{"a border", card, "│", 0},
		{"none over another", []string{"aaaa"}, "aa", 2},
		{"accents", []string{"L'ÉTÉ dernier"}, "été", 1},
		{"styled", []string{bold.Render("ne") + dim.Render("edle")}, "needle", 1},
		{"nothing", card, "zzz", 0},
		{"no query", card, "", 0},
	} {
		if got := findAll(searched(24, c.lines...), c.q); len(got) != c.want {
			t.Errorf("%s: %d, not %d: %v\n%s", c.name, len(got), c.want, got, ansi.Strip(strings.Join(c.lines, "\n")))
		}
	}
}

// Lit over its styles, those back after it: the ones since the last reset,
// over its row's background
func TestLight(t *testing.T) {
	line := "\x1b[31mx\x1b[0m\x1b[48;2;1;2;3mab\x1b[1mcd\x1b[0mef"
	got := light(line, []lighting{0, 0, litHere, litHere, 0, litFound, 0}, "<under>")
	on := lightings()
	want := "\x1b[31mx\x1b[0m\x1b[48;2;1;2;3ma" + on[litHere] + "b\x1b[1m" + on[litHere] + "c" +
		"\x1b[0m<under>\x1b[48;2;1;2;3m\x1b[1md\x1b[0m" + on[litFound] + "e\x1b[0m<under>f"
	if got != want {
		t.Errorf("lit as\n%q\nwant\n%q", got, want)
	}
}

// searchModel: a row's Agent tab, full screen, an answer of 200 lines, a
// needle on some
func searchModel(t *testing.T, needles ...int) *model {
	t.Helper()
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	r := m.selected()
	r.Agent = "idle"
	at := map[int]bool{}
	for _, n := range needles {
		at[n] = true
	}
	var said []string
	for i := range 200 {
		l := fmt.Sprintf("- line %d", i)
		if at[i] {
			l += " needle"
		}
		said = append(said, l)
	}
	m.logs[r.Session] = &agentLog{static: true, entries: []transcript.Entry{
		{Kind: transcript.Prompt, Text: "Go"}, {Kind: transcript.Text, Text: strings.Join(said, "\n")}}}
	m.tab, m.tabRow, m.detailFull = tabAgent, r.Key, true
	m.View()
	return m
}

// on: the needle's line I'm on, in sight ("": none)
func (s *search) on(m *model) string {
	m.View()
	if s.at < 0 || s.hits[s.at].spans[0].line < m.paneFrom || s.hits[s.at].spans[0].line >= m.paneTo {
		return ""
	}
	l := s.lines[s.hits[s.at].spans[0].line]
	return strings.Fields(string(l.text[l.from:l.to]))[2]
}

func bottomLine(m *model) string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return lines[len(lines)-1]
}

// typedOver: the box typed in's line
func typedOver(m *model) string {
	from, _ := m.typedRows()
	return strings.Split(ansi.Strip(m.View()), "\n")[from+1]
}

// The boxes typed in: as a file picker's filter, 15% up the window, over
// deck: nothing else moved; kept, in the bottom line
func TestTypedBox(t *testing.T) {
	for _, k := range []string{"ctrl+f", "é", "?"} {
		m, _ := demoModel(t)
		m.width, m.height = 200, 40
		m.View()
		before := strings.Split(ansi.Strip(m.View()), "\n")
		press(m, k)
		after := strings.Split(ansi.Strip(m.View()), "\n")
		if len(after) != len(before) {
			t.Fatalf("%s: %d lines, not %d", k, len(after), len(before))
		}
		from, to := m.typedRows()
		if from != 31 || to != 34 { // (6 rows under it, of 40)
			t.Errorf("%s: rows %d to %d", k, from, to)
		}
		left := (m.width - typedWide - 2) / 2
		for i := range before[:len(before)-1] {
			was, now := before[i], after[i]
			if i >= from && i < to { // (beside it)
				was, now = ansi.Cut(was, 0, left)+ansi.Cut(was, left+typedWide+2, m.width), ansi.Cut(now, 0, left)+ansi.Cut(now, left+typedWide+2, m.width)
			}
			if was != now {
				t.Errorf("%s: line %d moved:\n%s\n%s", k, i, before[i], after[i])
			}
		}
		typed(m, "a")
		if over, b := typedOver(m), bottomLine(m); !strings.Contains(over, "  a ") || strings.Contains(b, gFilter) || strings.Contains(b, gSearch) {
			t.Errorf("%s: over %q, bottom %q", k, over, b)
		}
		press(m, "enter")
		if over, b := typedOver(m), bottomLine(m); strings.Contains(over, gFilter) || strings.Contains(over, gSearch) || !strings.Contains(b, gFilter+" a") && !strings.Contains(b, gSearch) {
			t.Errorf("%s kept: over %q, bottom %q", k, over, b)
		}
	}
}

// As it's typed, the match gone to never under the box, wherever it is
func TestSearchBesideBox(t *testing.T) {
	for _, height := range []int{20, 30, 45, 60} {
		for _, back := range []string{"é", "?"} {
			for n := range 200 {
				if n%7 != 0 && n < 170 {
					continue
				}
				m := searchModel(t, n)
				m.height = height
				m.View()
				press(m, back)
				typed(m, "needle")
				if m.search.on(m) == "" {
					t.Fatalf("%d high, %s: %d out of sight", height, back, n)
				}
				m.View() // (drawn again: there still)
				from, to := m.typedRows()
				for i, l := range strings.Split(m.View(), "\n") {
					if i >= from && i < to && strings.Contains(ansi.Strip(l), fmt.Sprintf("line %d needle", n)) {
						t.Errorf("%d high, %s: %d under the box", height, back, n)
					}
				}
				if !strings.Contains(ansi.Strip(m.View()), fmt.Sprintf("line %d needle", n)) {
					t.Errorf("%d high, %s: %d not shown", height, back, n)
				}
			}
		}
	}
}

// Kept, in the bottom line: a slant between the row's uncommitted lines, the
// filter, the search; none before the first
func TestKeptSlants(t *testing.T) {
	m := searchModel(t, 10)
	m.filter.SetValue("4127")
	m.search.query = "needle"
	filter, search := gFilter+" 4127", gSearch+" needle"
	if got, want := ansi.Strip(m.barStrip(80, true)), " "+sepThin+" "+filter+" "+sepThin+" "+search; !strings.HasPrefix(got, want) {
		t.Errorf("after the lines: %q, not %q", got, want)
	}
	if got, want := ansi.Strip(m.barStrip(80, false)), " "+filter+" "+sepThin+" "+search; !strings.HasPrefix(got, want) {
		t.Errorf("first: %q, not %q", got, want)
	}
	m.filter.SetValue("")
	m.search.query = ""
	if got := m.barStrip(80, true); strings.Contains(got, sepThin) {
		t.Errorf("nothing kept: %q", got)
	}
}

// é on, ? back; n its way, N the other; round past the ends, told so
func TestSearchSteps(t *testing.T) {
	m := searchModel(t, 10, 90, 150)
	s := &m.search
	press(m, "?")
	typed(m, "needle")
	if got := s.on(m); got != "150" {
		t.Fatalf("? from the end: on %q", got)
	}
	press(m, "enter")
	if b := bottomLine(m); !strings.Contains(b, "needle 3/3") || strings.Contains(b, "wrapped") {
		t.Errorf("told %q", b)
	}
	for _, c := range [][2]string{{"n", "90"}, {"n", "10"}, {"N", "90"}, {"n", "10"}, {"n", "150"}} {
		press(m, c[0])
		if got := s.on(m); got != c[1] {
			t.Fatalf("%s: on %q, not %s", c[0], got, c[1])
		}
	}
	if b := bottomLine(m); !strings.Contains(b, "3/3 · wrapped") {
		t.Errorf("round: told %q", b)
	}
	press(m, "g", "g")
	press(m, "é")
	typed(m, "needle")
	press(m, "enter")
	if got := s.on(m); got != "10" {
		t.Errorf("é from the top: on %q", got)
	}
	press(m, "n")
	if got := s.on(m); got != "90" {
		t.Errorf("n after é: on %q", got)
	}
	press(m, "G", "N") // (scrolled off it: from the window)
	if got := s.on(m); got != "150" {
		t.Errorf("N from the end: on %q", got)
	}
}

// esc as it's typed: the window back where it was, the search before kept;
// nothing found: there too
func TestSearchEsc(t *testing.T) {
	m := searchModel(t, 10)
	for range 30 {
		m.detailUp()
	}
	m.View()
	from := m.paneFrom
	press(m, "?")
	typed(m, "needle")
	if m.search.on(m) != "10" || m.paneFrom == from {
		t.Fatal("not gone to")
	}
	typed(m, "zz")
	if m.View(); m.paneFrom != from {
		t.Errorf("nothing found: at %d, not %d", m.paneFrom, from)
	}
	if b := typedOver(m); !strings.Contains(b, "needlezz") || !strings.Contains(b, "no match") {
		t.Errorf("told %q", b)
	}
	press(m, "backspace", "backspace")
	m.View()
	press(m, "esc")
	if m.View(); m.paneFrom != from || m.search.query != "" {
		t.Errorf("esc: at %d, not %d; %q", m.paneFrom, from, m.search.query)
	}
	press(m, "?")
	typed(m, "needle")
	press(m, "ctrl+c") // (as esc)
	if m.View(); m.search.typing || m.paneFrom != from {
		t.Errorf("ctrl+c: typing %v, at %d", m.search.typing, m.paneFrom)
	}
}

// esc: lit no more, the filter then; n the last one again, é enter too
func TestSearchAgain(t *testing.T) {
	m := searchModel(t, 10, 150)
	press(m, "n")
	if !strings.Contains(m.note, "No search yet") {
		t.Errorf("n with none: %q", m.note)
	}
	m.filter.SetValue("4127")
	press(m, "?")
	typed(m, "needle")
	press(m, "enter", "esc")
	if m.search.query != "" || m.filter.Value() == "" {
		t.Fatalf("esc: %q, filter %q", m.search.query, m.filter.Value())
	}
	press(m, "esc")
	if m.filter.Value() != "" {
		t.Error("esc again: still filtered")
	}
	pick(t, m, "#4127")
	m.tabRow = m.selected().Key
	m.View()
	press(m, "n")
	if m.search.on(m) == "" {
		t.Error("n: not the last one again")
	}
	press(m, "esc", "g", "g")
	m.View()
	press(m, "é", "enter")
	if got := m.search.on(m); got != "10" {
		t.Errorf("é enter: on %q", got)
	}
}

// Its agent writing, the window resized: still on the same one
func TestSearchHolds(t *testing.T) {
	m := searchModel(t, 10, 90, 150)
	press(m, "?")
	typed(m, "needle")
	press(m, "enter", "n")
	if m.search.on(m) != "90" {
		t.Fatal("not on 90")
	}
	log := m.logs[m.selected().Session]
	log.entries = append(log.entries, transcript.Entry{Kind: transcript.Text, Text: "A needle more"})
	log.width = 0
	if got := m.search.on(m); got != "90" || len(m.search.hits) != 4 {
		t.Errorf("more said: on %q of %d", got, len(m.search.hits))
	}
	m.width -= 17
	if got := m.search.on(m); got != "90" {
		t.Errorf("resized: on %q", got)
	}
	m.move(0)
	m.View()
	if m.search.query != "needle" || m.search.at >= 0 {
		t.Errorf("another row: %q, on %d", m.search.query, m.search.at)
	}
}

// As it's typed, keys are its text; the list's rows never lit by it
func TestSearchTyped(t *testing.T) {
	m := searchModel(t, 10)
	m.detailFull = false
	at := m.cursor
	press(m, "é")
	typed(m, "jqn?é")
	if m.cursor != at || m.search.input.Value() != "jqn?é" {
		t.Errorf("row %d, typed %q", m.cursor, m.search.input.Value())
	}
	press(m, "esc")
	m.width = 60 // (the list alone)
	if m.detailShown() {
		t.Fatal("details shown")
	}
	press(m, "é")
	if m.search.typing {
		t.Error("nothing shown to search: typing")
	}
}
