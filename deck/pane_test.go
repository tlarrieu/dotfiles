package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The details always beside the list (a narrow window: the list alone); full
// screen by tab alone, left by tab again.
func TestOnlyTabShowsDetails(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	pickKey(t, m, "pr:acme/api#4127")
	if l, d := m.panes(); l == 0 || d == 0 {
		t.Fatalf("not side by side: %d, %d", l, d)
	}
	for _, k := range []string{"l", "right", "enter", "1", "2", "3", "4"} {
		press(m, k)
		if m.full() {
			t.Fatalf("%s: full screen", k)
		}
	}
	press(m, "tab")
	if l, d := m.panes(); !m.full() || l != 0 || d != 160 {
		t.Fatalf("tab: full %v, panes %d, %d", m.full(), l, d)
	}
	press(m, "esc")
	if !m.full() {
		t.Fatal("esc: full screen left")
	}
	press(m, "tab")
	if m.full() {
		t.Fatal("tab again: still full")
	}
	resize(m, splitMin-1, 30)
	if l, d := m.panes(); l != splitMin-1 || d != 0 || m.detailShown() {
		t.Errorf("narrow: panes %d, %d", l, d)
	}
	press(m, "tab")
	if l, d := m.panes(); l != 0 || d != splitMin-1 {
		t.Errorf("narrow, tab: panes %d, %d", l, d)
	}
}

// tab shows the details across the window, the list hidden; tab again, or
// another view, brings the list back. Too narrow for a split: the list
// alone.
func TestTabFull(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	state := func() string {
		listW, detailW := m.panes()
		switch {
		case detailW == 0:
			return "list"
		case listW == 0:
			return "full"
		}
		return "split"
	}
	for i, c := range []struct{ key, want string }{
		{"enter", "split"}, {"esc", "split"}, {"tab", "full"}, {"esc", "full"}, {"enter", "full"}, {"tab", "split"},
		{"tab", "full"}, {"g u", "split"}, {"tab", "full"}, {"g b", "split"},
	} {
		press(m, strings.Fields(c.key)...)
		if got := state(); got != c.want {
			t.Fatalf("%d, %s: %s, want %s", i, c.key, got, c.want)
		}
	}
	press(m, "g", "b")
	pickKey(t, m, "linear:INV-31")
	m.setTab(tabMain)
	press(m, "tab")
	at := m.cursor
	press(m, "j", "j")
	if m.scroll != 2 || m.cursor != at || state() != "full" {
		t.Fatalf("j, j, full: scroll %d, cursor %d (was %d), %s", m.scroll, m.cursor, at, state())
	}
	press(m, "k")
	if m.scroll != 1 {
		t.Errorf("k: scroll %d", m.scroll)
	}
	press(m, "g", "g")
	if m.scroll != 0 || m.cursor != at {
		t.Errorf("gg: scroll %d, cursor %d", m.scroll, m.cursor)
	}
	press(m, "ctrl+d")
	if m.scroll != m.listHeight()/2 {
		t.Errorf("ctrl+d: scroll %d, want %d", m.scroll, m.listHeight()/2)
	}
	press(m, "ctrl+u", "þ", "ß", "Þ", "ẞ")
	if m.scroll != 0 || m.cursor != at || state() != "full" {
		t.Errorf("ctrl+u, then the jumps: scroll %d, cursor %d (was %d), %s", m.scroll, m.cursor, at, state())
	}
	press(m, "tab", "j")
	if m.cursor != at+1 {
		t.Errorf("j, split: cursor %d, was %d", m.cursor, at)
	}
	resize(m, 100, 30)
	for i, c := range []struct{ key, want string }{{"enter", "list"}, {"tab", "full"}, {"esc", "full"}, {"tab", "list"}} {
		press(m, c.key)
		if got := state(); got != c.want {
			t.Errorf("narrow, %d, %s: %s, want %s", i, c.key, got, c.want)
		}
	}
}

func TestDetailNoRule(t *testing.T) {
	m, _ := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	resize(m, 160, 40)
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabMain)
	listW, _ := m.panes()
	for _, full := range []bool{false, true} {
		m.detailFull = full
		left := 0
		if !full {
			left = listW
		}
		lines := strings.Split(screen(m), "\n")
		for i, line := range lines[:len(lines)-1] {
			if cell := []rune(line + strings.Repeat(" ", m.width)); strings.ContainsRune("│┃", cell[left]) {
				t.Fatalf("full %v: a rule on line %d: %q", full, i, line)
			}
			if ui.Width(line) > m.width {
				t.Fatalf("full %v: line %d wider than the window: %q", full, i, line)
			}
		}
		tabs := string([]rune(lines[0])[left:])
		lead := "  " + gDollar + " " + gSubagents + " Agent" // a cell of padding; with a theme, the pill's cap instead
		if theme.Pill.GetBackground() != (lipgloss.NoColor{}) {
			lead = " " + glyphs.CapLeft + gDollar + " " + gSubagents + " Agent"
		}
		if !strings.HasPrefix(tabs, lead) {
			t.Fatalf("full %v: the tabs not a cell in: %q", full, tabs)
		}
		m.setTab(tabMain)
		at := strings.Index(tabs, "Activity")
		m.Update(tea.MouseMsg{X: left + ui.Width(tabs[:at]), Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if m.shownTab() != tabActivity {
			t.Fatalf("full %v: a click on Activity, tab %d", full, m.shownTab())
		}
	}
}

// A narrow pane: its tabs on a line, those past it dropped (the active
// one kept), each clickable where it shows
func TestTabsFitNarrowPane(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 40, 20)
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "tab") // full: a window this narrow, the list alone else
	m.setTab(tabDiff)
	lines := strings.Split(screen(m), "\n")
	if !strings.Contains(lines[0], "Code") || strings.Contains(lines[1], "Activity") || strings.Contains(lines[1], "Overview") {
		t.Errorf("the tabs not on a line, the active one kept:\n%s", strings.Join(lines[:5], "\n"))
	}
	for _, s := range m.tabSpots {
		if s.End > m.width-1-detailInset {
			t.Errorf("a tab past the pane: %+v", s)
		}
	}
}

// A provider's refresh failed: its name, why as its tracker told it, first
// in the strip (the row's agent's at its end, by its block)
func TestStaleSaid(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 200, 30)
	m.refreshing = false
	for _, c := range []struct {
		st   board.Status
		want string
	}{
		{board.Status{Stale: "signed out · run gh auth login"}, "GitHub: signed out · run gh auth login"},
		{board.Status{SentryStale: "timed out · retrying"}, "Sentry: timed out · retrying"},
		{board.Status{LinearStale: "portal busy (too many calls at once) · retrying"}, "Linear: portal busy (too many calls at once) · retrying"},
		{board.Status{Agents: "agent-list failed (exit 1)"}, "Agents: agent-list failed (exit 1)"},
	} {
		m.status, m.failUntil = c.st, m.now.Add(failShown)
		if b := strings.TrimSpace(ansi.Strip(m.viewBottom())); !strings.Contains(b, glyphs.SepRight+" "+c.want+" ") || !strings.HasSuffix(b, " "+glyphs.SepLeft+" "+gLevel+" sentry") {
			t.Errorf("%q: %q", c.want, b)
		}
	}
}

func TestPaneHead(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	head := "│ " + gAudit + " │ #4127 " + r.Title
	press(m, "tab")
	tabsAt := func() ([]string, int) {
		lines := strings.Split(screen(m), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		for i, l := range lines {
			if strings.HasPrefix(l, "╭") {
				return lines, i - 1
			}
		}
		t.Fatalf("no tabs:\n%s", strings.Join(lines, "\n"))
		return nil, 0
	}
	for tab, under := range map[int]string{tabMain: "├", tabActivity: "╰", tabDiff: "╰"} {
		showTab(m, tab)
		m.scroll = 0
		lines, at := tabsAt()
		if !strings.HasPrefix(lines[at+1], "╭───┬─") || !strings.HasPrefix(lines[at+2], head) || !strings.HasPrefix(lines[at+3], under+"───┴─") {
			t.Errorf("tab %d: no %q in a card under the tabs, %s under it:\n%s", tab, head, under, strings.Join(lines, "\n"))
		}
		if under == "├" && (strings.HasPrefix(lines[at+4], "╭") || strings.HasPrefix(lines[at+4], "├")) {
			t.Errorf("tab %d: joined, a border under the head's:\n%s", tab, strings.Join(lines, "\n"))
		}
		if n := strings.Count(strings.Join(lines, "\n"), r.Title); n != 1 {
			t.Errorf("tab %d: its title %d times", tab, n)
		}
	}
	// Scrolled: the head where it was, the card's lines under it
	resize(m, 160, 16) // the card longer than the room
	showTab(m, tabMain)
	before, at := tabsAt()
	press(m, "j")
	after, _ := tabsAt()
	if !strings.Contains(after[at+3], "├┄") || !strings.Contains(after[at+3], "↑ 1 line ") || after[at+4] != before[at+5] {
		t.Errorf("scrolled:\n%s", strings.Join(after, "\n"))
	}
	resize(m, 30, 30)
	lines, at := tabsAt()
	var words []string
	for _, l := range lines[at+2:] {
		if !strings.HasPrefix(l, "│") {
			break
		}
		cells := strings.Split(strings.Trim(l, "│"), "│") // cells: its glyph's, its title's, its size's
		for _, c := range cells[:min(len(cells), 2)] {
			words = append(words, strings.Fields(c)...)
		}
	}
	if got := strings.Join(words, " "); got != gAudit+" #4127 "+r.Title+" (alice)" {
		t.Errorf("narrow: its title %q, not whole:\n%s", got, strings.Join(lines, "\n"))
	}
	for _, l := range lines[at+3:] { // its lines after the first: in from the glyph
		if !strings.HasPrefix(l, "│") {
			break
		}
		if !strings.HasPrefix(l, "│   │ ") {
			t.Errorf("narrow: %q not past the glyph's cell", l)
		}
	}
	// Someone else's: the glyph of what's asked, a review
	pickKey(t, m, "pr:acme/api#4120")
	if lines, at := tabsAt(); !strings.HasPrefix(lines[at+2], "│ "+gLoupe+" │ #4120 ") {
		t.Errorf("a review's head: %q", lines[at+2])
	}
}

// Whatever is fetched, and from wherever, is said alike: a blank line above,
// centered.
func TestLoadingAlike(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	said := func(what string) {
		t.Helper()
		listW, _ := m.panes()
		lines := strings.Split(screen(m), "\n")
		for i, l := range lines {
			if !strings.Contains(l, what) {
				continue
			}
			// The pane's own: right of the list (and its cell of padding)
			pane := ansi.Cut(l, listW+1, m.width-1)
			text := strings.TrimSpace(pane)
			left, right := len(pane)-len(strings.TrimLeft(pane, " ")), len(pane)-len(strings.TrimRight(pane, " "))
			if above := ansi.Cut(lines[i-1], listW+1, m.width-1); strings.TrimSpace(above) != "" {
				t.Errorf("%q: no blank line above:\n%s", what, strings.Join(lines, "\n"))
			}
			if d := left - right; d < -2 || d > 2 {
				t.Errorf("%q: not centered (%d left, %d right): %q", what, left, right, text)
			}
			return
		}
		t.Errorf("no %q:\n%s", what, strings.Join(lines, "\n"))
	}
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	delete(m.details, detailKey(r))
	m.setTab(tabMain)
	said("fetching it from GitHub")
	delete(m.diffs, diffKey(r))
	m.setTab(tabDiff)
	said("fetching its diff from GitHub")
	delete(m.logs, r.Session)
	m.setTab(tabAgent)
	said("reading its transcript")
	pickKey(t, m, "linear:INV-31")
	m.tickets["INV-31"] = nil
	m.setTab(tabMain)
	said("fetching it from Linear")
}

// Who opened it, after its title, dimmed in parens; wrapped onto the next
// line, dimmed there too; not known, none
func TestPaneHeadCreator(t *testing.T) {
	head := strings.Join(paneHead("", "INV-7", "Round totals", "Hugo Ferrand", "", 60), "\n")
	if !strings.Contains(head, theme.Dim.Render("(Hugo Ferrand)")) || !strings.Contains(head, theme.Bold.Render(" Round totals ")) {
		t.Errorf("not its creator dimmed after its title:\n%q", head)
	}
	wrapped := strings.Join(paneHead("", "INV-7", "Round totals", "Hugo Ferrand", "", 30), "\n")
	if !strings.Contains(wrapped, theme.Dim.Render("(Hugo")) || !strings.Contains(wrapped, theme.Dim.Render("Ferrand)")) {
		t.Errorf("wrapped, not its creator dimmed on both lines:\n%s\n%q", ansi.Strip(wrapped), wrapped)
	}
	if none := plainText(paneHead("", "INV-7", "Round totals", "", "", 60)); strings.Contains(none, "(") {
		t.Errorf("no creator, parens:\n%s", none)
	}
}

// The latest prompt pins atop a card too tall for the window, once; the
// pane's head is its title alone.
func TestPromptPinnedInPane(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 140, 40)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	log := m.logs[r.Session]
	view := func(answer string) (string, []string, int) {
		t.Helper()
		log.entries = []transcript.Entry{{Kind: transcript.Prompt, Text: "Round the totals"}, {Kind: transcript.Text, Text: answer}}
		log.width = 0
		m.setTab(tabAgent)
		v := screen(m)
		lines := strings.Split(v, "\n")
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "#4127 Round invoice totals") })
		if at < 0 || strings.Count(v, gPrompt+" Round the totals") != 1 {
			t.Fatalf("no head, or not its prompt once:\n%s", v)
		}
		return v, lines, at
	}
	v, lines, at := view("Done")
	if !strings.Contains(lines[at+1], "╰───┴─") || !strings.Contains(lines[at+2], "╭──") || !strings.Contains(lines[at+3], gPrompt+" Round") ||
		!strings.Contains(lines[at+4], "├──") || !strings.Contains(lines[at+5], "\uf5ee Done") {
		t.Errorf("not on its card:\n%s", v)
	}
	v, lines, at = view(strings.Repeat("A line\n\n", 60) + "The end")
	if !strings.Contains(lines[at+2], "↑ ") || !strings.Contains(lines[at+3], gPrompt+" Round") || !strings.Contains(lines[at+4], "├──") ||
		!strings.Contains(v, "The end") {
		t.Errorf("not pinned:\n%s", v)
	}
}

// A prompt scrolled out of sight is pinned atop, its answer cut to 3 lines
// at most with …; what's under it stays where it was.
func TestStickyPrompt(t *testing.T) {
	const width, room = 40, 12
	e := func(kind transcript.Kind, text string) transcript.Entry {
		return transcript.Entry{Kind: kind, Text: text}
	}
	answer := strings.Repeat("some\n\n", 12) + "end"
	for _, long := range []bool{false, true} {
		second := "second"
		if long {
			second += strings.Repeat(" word", 40)
		}
		full := renderTranscript([]transcript.Entry{e(transcript.Prompt, "first"), e(transcript.Text, answer),
			e(transcript.Prompt, second), e(transcript.Text, answer)}, width)
		pins := map[string]int{}
		for start := 0; start+room <= len(full); start++ {
			window := ui.Torn(full[start:start+room:start+room], start, len(full)-start-room, width)
			got, _ := stickyPrompt(full, start, window, width)
			if len(got) != room {
				t.Fatalf("at %d: %d lines", start, len(got))
			}
			for _, l := range got {
				if ui.Width(l) != width {
					t.Errorf("at %d: %q, %d wide", start, ansi.Strip(l), ui.Width(l))
				}
			}
			head := ansi.Strip(got[1])
			if strings.Join(got, "\n") == strings.Join(window, "\n") {
				continue
			}
			n := slices.IndexFunc(got, func(l string) bool { return strings.HasPrefix(ansi.Strip(l), "├") })
			if n < 2 || n > 1+pinnedPromptLines || !strings.Contains(ansi.Strip(got[0]), "↑ "+itoa(start)) ||
				strings.Join(got[n+1:], "\n") != strings.Join(window[n+1:], "\n") {
				t.Errorf("at %d:\n%s", start, plainText(got))
			}
			for _, p := range []string{"first", "second"} {
				if strings.Contains(head, gPrompt+" "+p) {
					pins[p]++
				}
			}
			if strings.Contains(head, "second") && strings.Contains(ansi.Strip(got[n-1]), "…") != long {
				t.Errorf("at %d, long %v: %q", start, long, ansi.Strip(got[n-1]))
			}
		}
		if pins["first"] == 0 || pins["second"] == 0 {
			t.Errorf("long %v, pinned: %v", long, pins)
		}
		end := len(full) - room
		if lines, _ := stickyPrompt(full, end, full[end:], width); !strings.Contains(ansi.Strip(lines[1]), gPrompt+" second") {
			t.Errorf("at its end, not pinned: %q", ansi.Strip(lines[1]))
		}
	}
	card := ui.CardBox(append(append(cancelledAfter(ui.Wrap(gPrompt+strings.Repeat(" word", 40), width-4, theme.Bold), width-4, theme.Bold), ui.CardRule),
		strings.Split(strings.Repeat("x\n", 20), "\n")...), width)
	if got, _ := stickyPrompt(card, 12, card[12:24], width); !strings.Contains(ansi.Strip(got[3]), "…"+cancelled) || ui.Width(got[3]) != width {
		t.Errorf("cancelled not told: %q", ansi.Strip(got[3]))
	}
	if got, _ := stickyPrompt(card, 1, card[1:13], width); strings.Join(got, "") != strings.Join(card[1:13], "") {
		t.Error("a long prompt in sight still, pinned")
	}
}
