package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// bépo's ", «, », ( too. The chosen tab holds when its row loses another
func TestTabKeys(t *testing.T) {
	m, _ := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	r.Session, r.Agent = "1", "done"
	for _, c := range []struct {
		key string
		tab int
	}{{"1", tabMain}, {"2", tabActivity}, {"3", tabDiff}, {"$", tabAgent},
		{`"`, tabMain}, {"«", tabActivity}, {"»", tabDiff}} {
		press(m, c.key)
		if m.shownTab() != c.tab {
			t.Fatalf("%s: tab %d, want %d", c.key, m.shownTab(), c.tab)
		}
	}
	press(m, "3")
	if m.shownTab() != tabDiff || m.full() {
		t.Fatalf("3 on Code: tab %d, full %v", m.shownTab(), m.full())
	}
	press(m, "2")
	r.Session, r.Agent = "", ""
	if m.shownTab() != tabActivity {
		t.Fatalf("its Agent tab gone: tab %d", m.shownTab())
	}
}

// Asked for a tab the row lacks: nothing moves, nothing is said.
func TestTabKeyMissing(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "local:1")
	tab := m.shownTab()
	for _, key := range []string{"1", "2", "$"} {
		m.note = ""
		press(m, key)
		if m.shownTab() != tab || m.note != "" {
			t.Errorf("%s: tab %d (was %d), told %q", key, m.shownTab(), tab, m.note)
		}
	}
}

// In a narrow window, showing the list alone, the key opens the details full
// screen on its tab.
func TestTabKeyNarrow(t *testing.T) {
	m, _ := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	m.width, m.height = splitMin-1, 30
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "2")
	if !m.full() || m.shownTab() != tabActivity {
		t.Fatalf("full %v, tab %d", m.full(), m.shownTab())
	}
	m.detailFull = false
	pickKey(t, m, "local:1")
	press(m, "2")
	if m.full() {
		t.Fatal("opened full screen on a tab it hasn't")
	}
}

func TestTabKeyLeavesModes(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c")
	if !m.lineOn() {
		t.Fatal("not in line mode")
	}
	press(m, "3")
	if !m.lineOn() {
		t.Fatal("3 on Code left line mode")
	}
	press(m, "1")
	if m.lineOn() || m.shownTab() != tabMain {
		t.Fatalf("1 in line mode: on %v, tab %d", m.lineOn(), m.shownTab())
	}

	showTab(m, tabActivity)
	_ = m.View()
	drawn(m, "c")
	if !m.talkOn() {
		t.Fatal("not in comment mode")
	}
	press(m, "»")
	if m.talkOn() || m.shownTab() != tabDiff {
		t.Fatalf("» in comment mode: on %v, tab %d", m.talkOn(), m.shownTab())
	}
}

// The pills show their keys, unless too narrow for them.
func TestTabPillKeys(t *testing.T) {
	m, _ := demoModel(t)
	ids := []int{tabMain, tabActivity, tabDiff}
	build := func(keys bool) []string {
		var out []string
		for _, i := range ids {
			out = append(out, tabPill(i, tabNames[i], i == tabMain, keys))
		}
		return out
	}
	wide := ansi.Strip(strings.Join(m.tabBar(build, ids, tabMain, 200), " "))
	if !strings.Contains(wide, tabKeys[tabMain].Glyph+" Overview") || !strings.Contains(wide, tabKeys[tabDiff].Glyph+" Code") {
		t.Fatalf("no keys: %q", wide)
	}
	narrow := ansi.Strip(strings.Join(m.tabBar(build, ids, tabMain, ui.Width(wide)-1), " "))
	if strings.Contains(narrow, tabKeys[tabMain].Glyph) || !strings.Contains(narrow, "Code") {
		t.Fatalf("too wide: keys kept, or a pill dropped: %q", narrow)
	}
}

// A pill's count: a numeric glyph up to 9 (0 too), 9+ past it
func TestPillCount(t *testing.T) {
	for n, want := range map[int]string{0: " " + glyphs.Zero + " ", 1: " " + ui.PickDigits[0].Glyph + " ", 9: " " + ui.PickDigits[8].Glyph + " ", 10: " " + glyphs.NinePlus + " ", 142: " " + glyphs.NinePlus + " "} {
		if got := ui.PillCount(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

// A tab with another side: a card behind its pill, that side's count on it when
// room, the tab shown or not; none with nothing in it. Clicked again,
// there too: the other side
func TestTabEdges(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, linesDiff, freshDiff)
	press(m, "3")
	end := false
	click := func() {
		_ = m.View()
		listW, _ := m.panes()
		i := slices.IndexFunc(m.tabSpots, func(s ui.TabSpot) bool { return codeTab(s.Tab) })
		x := m.tabSpots[i].X
		if end = !end; end {
			x = m.tabSpots[i].End - 1
		}
		m.Update(tea.MouseMsg{X: listW + detailInset + x, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	for _, want := range []int{tabDiff, tabNew, tabDiff} {
		if click(); m.shownTab() != want {
			t.Fatalf("clicked: on %d, want %d", m.shownTab(), want)
		}
	}
	if _, ok := m.sideCount(r, tabMain); ok {
		t.Error("Overview has another side")
	}

	ids := []int{tabDiff, tabMain}
	bar := func(on, width int) (string, int) {
		pills := m.tabBar(func(keys bool) []string {
			return []string{tabPill(tabDiff, "Code", on == tabDiff, keys), tabPill(tabMain, "Overview", on == tabMain, keys)}
		}, slices.Clone(ids), on, width)
		text := strings.Join(pills, " ")
		if at := m.tabSpots[1].X; !strings.Contains(ansi.Strip(ansi.TruncateLeft(text, at, "")), "Overview") {
			t.Errorf("spots %v: %q", m.tabSpots, ansi.Strip(text))
		}
		return ansi.Strip(text), m.tabSpots[1].X
	}
	side := func(n int) string { return glyphs.CapRight + ui.PillCount(n) + glyphs.CapRight }
	counted, at := bar(tabDiff, 100)
	if !strings.Contains(counted, side(1)) || strings.Contains(counted, "Unseen") {
		t.Errorf("shown, its other side's count alone: %q", counted)
	}
	if other, was := bar(tabMain, 100); !strings.Contains(other, side(1)) || at != was {
		t.Errorf("not shown: %q at %d, was %d", other, was, at)
	}
	if whole, _ := bar(tabDiff, ui.Width(counted)); whole != counted {
		t.Errorf("just enough room: %q", whole)
	}
	if tight, _ := bar(tabDiff, ui.Width(counted)-1); strings.Contains(tight, side(1)) || !strings.Contains(tight, glyphs.CapRight+glyphs.CapRight) || !strings.Contains(tight, tabKeys[tabDiff].Glyph) {
		t.Errorf("no room, its count not the first to go: %q", tight)
	}
	whole := m.wholeOf(r)
	whole.Files = append(whole.Files, whole.Files[0], whole.Files[0])
	if got, ok := m.sideCount(r, tabNew); got != ui.PillCount(1) || !ok || m.codeName(r) != "Code"+ui.PillCount(len(whole.Files)) {
		t.Errorf("on Unseen: %q, %q", m.codeName(r), got)
	}
	m.diffs[workKey(m.codeDir(r))].fresh = nil
	if none, _ := bar(tabMain, 100); strings.Contains(none, glyphs.CapRight+glyphs.CapRight) || strings.Contains(none, side(1)) {
		t.Errorf("no other side: %q", none)
	}
}

// The side picked of a tab: kept under a peek, whose own is apart; and as the
// peek's row is listed
func TestSidePeeked(t *testing.T) {
	m, r := newsModel(t)
	pickKey(t, m, r.Key)
	press(m, "2", "1")
	screen(m)
	if m.newsUp(r) {
		t.Fatal("all of it picked, then the Overview: News back")
	}
	drain(m, m.openPeek("https://linear.app/acme/issue/INV-31/x"))
	screen(m)
	press(m, "2", "1")
	screen(m)
	p := m.peekShown()
	if p.tab != tabMain || p.tabRow == r.Key {
		t.Fatalf("peek on %d of %s", p.tab, p.tabRow)
	}
	press(m, "esc")
	screen(m)
	if m.peekShown() != nil || m.shownTab() != tabMain || m.newsUp(r) {
		t.Errorf("peek closed: on %d, News back %v", m.shownTab(), m.newsUp(r))
	}

	pick := tabPick{tab: tabActivity, tabRow: "peek:a", overNews: "peek:a", overNew: "b"}
	if pick.moved("a"); pick != (tabPick{tab: tabActivity, tabRow: "a", overNews: "a", overNew: "b"}) {
		t.Errorf("listed: %+v", pick)
	}
	pick = tabPick{tab: -1}
	if pick.moved("a"); pick.tabRow != "" {
		t.Errorf("nothing picked yet: %+v", pick)
	}
}

// The filter left by esc, the archive closed: back on the tab I was on
func TestTabBackFrom(t *testing.T) {
	for _, keys := range [][2][]string{{{"ctrl+f", "d", "a", "r", "k"}, {"esc"}}, {{"g", "e"}, {"g", "e"}}} {
		m, _ := demoModel(t)
		resize(m, 160, 50)
		key := "pr:acme/api#4127"
		quiet(m, key)
		pickKey(t, m, key)
		press(m, "3")
		screen(m)
		for _, k := range keys[0] {
			press(m, k)
			screen(m)
		}
		if r := m.selected(); r != nil && r.Key == key {
			t.Fatalf("%v: still on it", keys[0])
		}
		press(m, keys[1]...)
		screen(m)
		if m.selected().Key != key || m.shownTab() != tabDiff {
			t.Errorf("%v: back on %s, tab %d", keys[0], m.selected().Key, m.shownTab())
		}
	}
}

// A tab opened before what's on it was there: on its new side once it is, but
// not once left, nor put under me later
func TestTabOpenedEarly(t *testing.T) {
	m, r := newsModel(t)
	pickKey(t, m, r.Key)
	key := detailKey(r)
	d := m.details[key]
	delete(m.details, key)
	press(m, "2")
	screen(m)
	if m.shownTab() != tabActivity {
		t.Fatalf("not there yet: on %d", m.shownTab())
	}
	m.details[key] = d
	if screen(m); m.shownTab() != tabNews {
		t.Errorf("there: on %d", m.shownTab())
	}
	press(m, "2")
	if screen(m); m.shownTab() != tabActivity {
		t.Errorf("2 again: on %d", m.shownTab())
	}

	delete(m.details, key)
	press(m, "2", "1")
	screen(m)
	m.details[key] = d
	if screen(m); m.shownTab() != tabMain || !m.newsUp(r) {
		t.Errorf("left meanwhile: on %d, News up %v", m.shownTab(), m.newsUp(r))
	}

	quiet := &detail{fetched: fetched{static: true}}
	m.details[key] = quiet
	press(m, "2")
	screen(m)
	m.details[key] = d
	if screen(m); m.shownTab() != tabActivity {
		t.Errorf("news as I read: on %d", m.shownTab())
	}

	pickKey(t, m, "local:1") // lands on its Code tab
	r = m.selected()
	r.Dir = t.TempDir()
	m.tabRow = ""
	if screen(m); m.shownTab() != tabDiff {
		t.Fatalf("its code not there yet: on %d", m.shownTab())
	}
	code := parseDiff(linesDiff)
	code.fresh = parseDiff(freshDiff)
	m.Update(diffMsg{key: workKey(r.Dir), d: code})
	if screen(m); m.shownTab() != tabNew {
		t.Errorf("its code there: on %d", m.shownTab())
	}
}

// What's new in a pull request's code told, all of it not fetched or failed to
// be: 3 goes there, the pill telling so
func TestSideCodeMissing(t *testing.T) {
	m, r := newsModel(t)
	pickKey(t, m, r.Key)
	m.diffs = map[string]*rowDiff{newKey(r): {fresh: parseDiff(freshDiff)}}
	for _, failed := range []bool{false, true} {
		if failed {
			m.Update(diffMsg{key: diffKey(r), err: "no network"})
		}
		if count, ok := m.sideCount(r, tabNew); count != ui.PillCount(1) || !ok {
			t.Errorf("failed %v: %q %v", failed, count, ok)
		}
	}
}

// What each side pill counts, the same from both sides; none when nothing's
// there, 0 when it counts none of what is
func TestSideCount(t *testing.T) {
	m, r := newsModel(t)
	is := func(what string, r *board.Row, tabs [2]int, want string, wantOK bool) {
		t.Helper()
		for _, tab := range tabs {
			if got, ok := m.sideCount(r, tab); got != want || ok != wantOK {
				t.Errorf("%s, from %d: %q %v, want %q %v", what, tab, got, ok, want, wantOK)
			}
		}
	}
	talk, agent := [2]int{tabActivity, tabNews}, [2]int{tabAgent, tabJobs}
	is("a pull request's news", r, talk, ui.PillCount(m.newsOf(r).count()), true)
	d := m.details[detailKey(r)]
	d.Threads[0].Draft, d.Reviews, d.History = true, nil, nil
	is("my drafts alone", r, talk, ui.PillCount(0), true)

	ticket := &board.Row{Key: "linear:X-9", Ticket: &board.Ticket{ID: "X-9"}}
	is("a ticket's, not fetched", ticket, talk, "", false)
	m.seen[ticket.Key] = seenMark{m.now.Add(-time.Hour), "1"}
	m.tickets["X-9"] = &ticketDetail{fetched: fetched{at: m.now}}
	is("nothing new", ticket, talk, "", false)
	m.tickets["X-9"].History = []ticketEvent{{"assignee_change", "Erin", m.now, []string{"Assigned it to ", "Dave", ""}, false}}
	is("its history alone", ticket, talk, ui.PillCount(1), true)

	r.Session = "s-jobs"
	is("no jobs", r, agent, "", false)
	m.crews[r.Session] = transcript.Crew{Subagents: []transcript.Subagent{{State: transcript.SubRunning}}}
	is("one running", r, agent, ui.PillCount(1), true)
	m.crews[r.Session] = transcript.Crew{Subagents: []transcript.Subagent{{State: transcript.SubDone, Last: m.now}}}
	is("over, listed still", r, agent, ui.PillCount(0), true)
	m.cursor = slices.Index(m.visible, r)
	if v := ansi.Strip(m.tabBar(func(keys bool) []string { return []string{tabPill(tabAgent, "Agent", true, keys)} }, []int{tabAgent}, tabAgent, 100)[0]); !strings.HasSuffix(v, glyphs.CapRight+ui.PillCount(0)+glyphs.CapRight) {
		t.Errorf("jobs over: no 0: %q", v)
	}
}

// A side pill's color: the mode's, whole while its side is shown, softer while
// it isn't; grey behind a tab not shown. Nothing moves from one to the other
func TestSideLit(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	none := loadPalette()
	t.Cleanup(func() { lipgloss.SetColorProfile(was); none.Apply(); theme.UseMode(theme.ModeNormal) })
	if err := os.MkdirAll(themeDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	file := `{"accent":"#d9541c","band":"#ebbfa7","bg":"#f4ede4","fg":"#2b2826","green":"#5f7a2a","blue":"#3a5f94","magenta":"#b05462","cyan":"#2f7d6d","red":"#c23a2e","yellow":"#b07a12"}`
	if err := os.WriteFile(filepath.Join(themeDir(), "theme.json"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	loadPalette().Apply()
	for mode, c := range map[theme.Mode]string{theme.ModeNormal: "#d9541c", theme.ModeInsert: "#5f7a2a", theme.ModeVisual: "#3a5f94", theme.ModeCommand: "#b05462", theme.ModeLines: "#2f7d6d"} {
		theme.UseMode(mode)
		draw := func(on, lit bool) string {
			return ui.Edged(tabPill(tabAgent, "Agent", on, true), ui.PillCount(1), on, lit)
		}
		lit, off, other := draw(true, true), draw(true, false), draw(false, false)
		if !strings.Contains(lit, theme.BandLit.Text.Render(ui.PillCount(1))) || theme.BandLit.Text.GetBackground() != lipgloss.Color(c) {
			t.Errorf("mode %d, shown: %q", mode, lit)
		}
		if soft := lipgloss.Color(theme.Blend(c, "#f4ede4", 0.5)); theme.BandSide.GetBackground() != soft || !strings.Contains(off, theme.BandSide.Render(ui.PillCount(1))) {
			t.Errorf("mode %d, not shown: %q", mode, off)
		}
		if !strings.Contains(other, theme.Behind.Render(ui.PillCount(1))) {
			t.Errorf("mode %d, another tab's: %q", mode, other)
		}
		if ansi.Strip(lit) != ansi.Strip(off) || ansi.Strip(off) != ansi.Strip(other) {
			t.Errorf("mode %d: moved: %q, %q, %q", mode, lit, off, other)
		}
	}
}

func TestTabKeyGlyphs(t *testing.T) {
	for tab, want := range map[int]rune{tabMain: 0xF0CA0, tabActivity: 0xF0CA2, tabDiff: 0xF0CA4, tabNew: 0xF0CA4, tabAgent: 0xF01C1} { // the tabs' keys: md numeric 1 circle on
		if r := []rune(tabKeys[tab].Glyph); len(r) != 1 || r[0] != want {
			t.Errorf("tabKeys[%d]: %q, want U+%X", tab, tabKeys[tab].Glyph, want)
		}
	}
}
