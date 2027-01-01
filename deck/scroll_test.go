package main

import (
	"cmp"
	"deck/board"
	"deck/glyphs"
	"deck/source"
	"deck/ui"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Back at the top (g, after G): the first section's header in sight, the
// cursor's row under it.
func TestScrollBackToHeaders(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 120, 16)
	press(m, "G")
	m.View() // scrolled down (the offset moves as the list draws)
	press(m, "g", "g")
	lines := strings.Split(ansi.Strip(m.viewList(120)), "\n")
	if !strings.Contains(lines[0], "Inbox") || !strings.Contains(lines[2], "RateLimitError: Too many requests") {
		t.Errorf("top:\n%s", strings.Join(lines[:3], "\n"))
	}
}

// A filter matching a child alone: its parent shown too (else the child,
// under no header, would be selectable but never drawn)
func TestFilterKeepsParent(t *testing.T) {
	m, _ := demoModel(t)
	m.filter.SetValue("detached")
	m.refilter()
	if len(m.visible) != 2 || m.visible[0].Key != "pr:acme/api#4127" || m.visible[1].Key != "place:1" {
		var keys []string
		for _, r := range m.visible {
			keys = append(keys, r.Key)
		}
		t.Errorf("visible: %v", keys)
	}
}

// Skills (or an image) answered for an earlier prompt: not in the one open
func TestAskAnswersStayTheirs(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	open := m.ask
	m.Update(askMsg{&ask{}, skillsMsg{{name: "stale", description: "from an earlier prompt"}}})
	if len(open.skills) > 0 && open.skills[0].name == "stale" {
		t.Errorf("an earlier prompt's skills: %v", open.skills)
	}
	m.Update(askMsg{open, skillsMsg{{name: "fresh", description: "its own"}}})
	if len(open.skills) != 1 || open.skills[0].name != "fresh" {
		t.Errorf("its own skills: %v", open.skills)
	}
}

// Three lines a notch; over the list, the cursor moves; with a dialog up,
// nothing
func TestWheelScrollsDetails(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 120, 30)
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabMain)
	wheel := func(x int, b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: x, Y: 5, Button: b, Action: tea.MouseActionPress})
	}
	wheel(100, tea.MouseButtonWheelDown)
	if m.scroll != 3 {
		t.Errorf("over the details, down: %d", m.scroll)
	}
	wheel(100, tea.MouseButtonWheelUp)
	if m.scroll != 0 {
		t.Errorf("over the details, up: %d", m.scroll)
	}
	from := m.cursor
	wheel(10, tea.MouseButtonWheelDown)
	if m.cursor != from+1 || m.scroll != 0 {
		t.Errorf("over the list: cursor %d (from %d), scroll %d", m.cursor, from, m.scroll)
	}
	wheel(10, tea.MouseButtonWheelUp)
	press(m, "i")
	wheel(100, tea.MouseButtonWheelDown)
	if m.ask == nil || m.scroll != 0 {
		t.Errorf("under a prompt: %d", m.scroll)
	}
}

// With the details hidden (a narrow window), the wheel moves the cursor a
// row, as j and k do.
func TestWheelMovesCursor(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, splitMin-1, 30)
	from := m.cursor
	wheel := func(b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: 10, Y: 5, Button: b, Action: tea.MouseActionPress})
	}
	wheel(tea.MouseButtonWheelDown)
	wheel(tea.MouseButtonWheelDown)
	if m.cursor != from+2 {
		t.Errorf("down twice: %d, from %d", m.cursor, from)
	}
	wheel(tea.MouseButtonWheelUp)
	if m.cursor != from+1 {
		t.Errorf("then up: %d, from %d", m.cursor, from)
	}
}

// The inbox shows Sentry's issues, Plan's tickets, then reviews, in that
// order, with no subsection header over any.
func TestSentryInInbox(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 120, 200)
	frame := ansi.Strip(m.viewList(120))
	inbox, build := strings.Index(frame, gInbox+" Inbox"), strings.Index(frame, "Bench")
	bench := slices.IndexFunc(strings.Split(frame, "\n"), func(l string) bool { return strings.Contains(l, gBench+" Bench") })
	var lastIssue, firstTicket, lastTicket, firstReview, lastReview int
	for i, r := range m.visible {
		if r.Child || sectionOf(r) != board.Plan {
			continue
		}
		l := m.rowLines[i]
		switch r.Group {
		case board.Errors:
			lastIssue = l
		case board.Plan:
			firstTicket, lastTicket = cmp.Or(firstTicket, l), l
		case board.Review:
			firstReview, lastReview = cmp.Or(firstReview, l), l
		}
	}
	if inbox < 0 || build < inbox || lastIssue == 0 || firstTicket == 0 || firstReview == 0 ||
		lastIssue > firstTicket || lastTicket > firstReview || lastReview > bench {
		t.Errorf("not Sentry's issues, tickets, then reviews, in the inbox:\n%s", frame)
	}
	if strings.Contains(frame, "Loupe") {
		t.Errorf("a Loupe section:\n%s", frame)
	}
	for _, header := range []string{gLevel + " Sentry", gProject + " ", glyphs.CapLeft + gProject, "No project"} {
		if strings.Contains(frame[inbox:build], header) {
			t.Errorf("a subsection's header (%q) in the inbox:\n%s", header, frame[inbox:build])
		}
	}
}

// With the details hidden, the list's first and last rows
func TestHomeEndScrollDetails(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 120, 16)
	i := pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabMain)
	press(m, "end")
	m.View()
	if m.scroll == 0 || m.cursor != i {
		t.Fatalf("end: scrolled %d, cursor %d (was %d)", m.scroll, m.cursor, i)
	}
	bottom := m.scroll
	press(m, "pgdown")
	m.View()
	if m.scroll != bottom {
		t.Errorf("end: not the end, %d then %d", bottom, m.scroll)
	}
	press(m, "home")
	if m.scroll != 0 || m.cursor != i {
		t.Errorf("home: scrolled %d, cursor %d", m.scroll, m.cursor)
	}
	m.setTab(tabAgent)
	press(m, "home")
	if m.scroll == 0 {
		t.Errorf("home on the Agent tab: not up from its end")
	}
	press(m, "end")
	if m.scroll != 0 {
		t.Errorf("end on the Agent tab: %d", m.scroll)
	}
	resize(m, splitMin-1, 30)
	press(m, "end")
	if m.cursor != len(m.visible)-1 {
		t.Errorf("end, the details hidden: cursor %d", m.cursor)
	}
	press(m, "home")
	if m.cursor != 0 {
		t.Errorf("home, the details hidden: cursor %d", m.cursor)
	}
}

// A section scrolled past its header: the header pinned over the list's top,
// while a line of its section shows under it
func TestStickyHeader(t *testing.T) {
	headers := []int{0, 10, 20}
	for _, c := range []struct{ offset, h, want int }{
		{0, 8, -1},
		{1, 8, 0},
		{7, 8, 0},
		{8, 8, -1},
		{9, 8, -1},
		{10, 8, -1},
		{11, 8, 10},
		{25, 8, 20},
		{5, 2, -1}, // no room to spare
	} {
		if got := stickyHeader(headers, c.offset, c.h); got != c.want {
			t.Errorf("offset %d, height %d: %d, want %d", c.offset, c.h, got, c.want)
		}
	}
}

// At the end of the list, scrolled past the Outbox's header: the header on
// top, over the blank line under it
func TestStickyHeaderDrawn(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 120, 4+1)
	press(m, "G")
	m.View()
	lines := strings.Split(ansi.Strip(m.viewList(120)), "\n")
	if m.offset == 0 || !strings.Contains(lines[0], "Outbox") || !strings.Contains(lines[1], "Log the request id") {
		t.Errorf("offset %d, top:\n%s", m.offset, strings.Join(lines[:2], "\n"))
	}
}

// Scrolled to a section's last row, the next header two lines down: the list
// snapped up to that header, no headless row on top
func TestSnapToHeader(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 120, 5+1)
	m.viewList(120)
	first := slices.IndexFunc(m.visible, func(r *board.Row) bool { return sectionOf(r) == board.Mine })
	if first < 0 {
		t.Fatal("no row on the Bench")
	}
	m.cursor = first
	header := m.rowLines[first] - 2
	m.offset = header - 2
	lines := strings.Split(ansi.Strip(m.viewList(120)), "\n")
	if m.offset != header || !strings.Contains(lines[0], "Bench") {
		t.Errorf("offset %d, top:\n%s", m.offset, strings.Join(lines, "\n"))
	}
}

// On a section's header (pinned or not) or a blank line: nothing
func TestClick(t *testing.T) {
	m, _ := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	resize(m, 160, 30)
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabMain)
	m.View()
	click := func(x, y int) {
		m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		m.View()
	}
	want := -1
	for i, l := range m.rowLines {
		if l-m.offset > 0 && l-m.offset < m.listHeight() && i != m.cursor {
			want = i
		}
	}
	m.View()
	click(10, m.rowLines[want]-m.offset)
	if m.cursor != want || m.full() {
		t.Errorf("a row: cursor %d, want %d, full %v", m.cursor, want, m.full())
	}
	click(10, 0)
	if m.cursor != want {
		t.Errorf("a header: cursor %d", m.cursor)
	}
	pickKey(t, m, "pr:acme/api#4127")
	m.View()
	listW, _ := m.panes()
	for _, s := range m.tabSpots {
		if s.Tab == tabActivity {
			click(listW+2+s.X, 0)
		}
	}
	if m.shownTab() != tabActivity {
		t.Errorf("the Activity tab: tab %d (spots %v)", m.shownTab(), m.tabSpots)
	}
	if view := screen(m); !strings.Contains(view, "Activity") {
		t.Errorf("not shown:\n%s", view)
	}
	m.details["pr:acme/api#4127"].Comments[0].Acked = false // news: clicked again, the tab goes to it
	_ = m.View()
	for _, s := range m.tabSpots {
		if s.Tab == tabActivity {
			click(listW+2+s.X, 0)
		}
	}
	if m.shownTab() != tabNews {
		t.Errorf("clicked again: tab %d", m.shownTab())
	}
	press(m, "i")
	click(10, m.rowLines[0]-m.offset)
	if m.ask == nil || m.cursor == 0 && m.visible[0].Key != "pr:acme/api#4127" {
		t.Errorf("under a prompt: cursor %d", m.cursor)
	}
}

// How long since the data was read: by steps under a minute
func TestUpdatedAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "<5s", 4 * time.Second: "<5s", 5 * time.Second: "<1m", 29 * time.Second: "<1m",
		59 * time.Second: "<1m", 90 * time.Second: board.Span(90*time.Second, true, false)} {
		if got := updatedAgo(d); got != want {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
}

// The wheel over the list fetches the row it rests on, wheelRest on, not
// each row it goes by.
func TestWheelFetchesAtRest(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 30)
	delete(m.tickets, "INV-31")
	at := pickKey(t, m, "linear:INV-31")
	m.cursor = at - 1
	n := len(s.called)
	_, rest := m.Update(tea.MouseMsg{X: 10, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	drain(m, rest) // drain waits 100ms: not wheelRest
	if m.cursor != at || len(s.called) != n {
		t.Fatalf("cursor %d (want %d), called %q", m.cursor, at, s.called[n:])
	}
	drain(m, func() tea.Msg { return wheelRestMsg(m.wheelSeq - 1) }) // an earlier notch's
	if len(s.called) != n {
		t.Errorf("an earlier notch: called %q", s.called[n:])
	}
	drain(m, func() tea.Msg { return wheelRestMsg(m.wheelSeq) })
	if s.last(s.called) != "linear_issue INV-31" {
		t.Errorf("at rest: called %q", s.called[n:])
	}
}

// þ, ß: the next row needing me, the previous one, around the ends
func TestNextNeedsMe(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	var need []int
	for i, r := range m.visible {
		if r.NeedsMe {
			need = append(need, i)
		}
	}
	if len(need) < 2 {
		t.Fatalf("the demo: %d rows needing me", len(need))
	}
	m.cursor = need[0]
	press(m, "þ")
	if m.cursor != need[1] {
		t.Errorf("þ: %d, want %d", m.cursor, need[1])
	}
	press(m, "ß", "ß")
	if m.cursor != need[len(need)-1] {
		t.Errorf("ß twice: %d, want %d (around)", m.cursor, need[len(need)-1])
	}
}

// Closed tickets: hidden, each section's header saying how many (a click there, or
// za: shown); za again: hidden
func TestHideDone(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 140, 40)
	press(m, "g", "b")
	closed := 0
	for _, r := range m.rows {
		if r.Group == board.Projects && closedTicket(r) {
			closed++
		}
	}
	shown := func() (n int) {
		for _, r := range m.visible {
			if closedTicket(r) {
				n++
			}
		}
		return n
	}
	view := ansi.Strip(m.viewList(140))
	if closed == 0 || shown() != 0 || !strings.Contains(view, "done · 1 taken") {
		t.Fatalf("hidden: %d of %d shown:\n%s", shown(), closed, view)
	}
	press(m, "z", "a")
	if shown() != closed || strings.Contains(ansi.Strip(m.viewList(140)), "1 taken") {
		t.Errorf("za: %d of %d shown", shown(), closed)
	}
	press(m, "z", "a")
	lines := strings.Split(ansi.Strip(m.viewList(140)), "\n")
	for y, l := range lines {
		if strings.Contains(l, "1 taken") {
			m.Update(tea.MouseMsg{X: 4, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			break
		}
	}
	if r := m.selected(); shown() != 0 || r == nil || r.Head == nil {
		t.Errorf("a click on its header: %d of %d shown, %+v selected", shown(), closed, r)
	}
}

// What a section hides told in its header: in sight scrolled past it too, a
// click there selecting it; cut when narrow, the header a line still
func TestHiddenToldOnTop(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 100, 4+1)
	press(m, "g", "b")
	m.move(0)
	m.viewList(100)
	press(m, "j", "j", "j")
	lines := strings.Split(ansi.Strip(m.viewList(100)), "\n")
	if m.offset == 0 || !strings.Contains(lines[0], "E-invoicing · 2 done · 1 taken") {
		t.Fatalf("offset %d:\n%s", m.offset, strings.Join(lines, "\n"))
	}
	m.Update(tea.MouseMsg{X: 4, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.cursor != 0 || m.selected().Head == nil {
		t.Errorf("a click there: on %d", m.cursor)
	}
	for width := 12; width < 60; width++ {
		for i, l := range strings.Split(m.viewList(width), "\n") {
			if ui.Width(l) != width {
				t.Fatalf("%d wide: line %d is %d", width, i, ui.Width(l))
			}
		}
	}
}

// Shift+wheel (or sideways) over the details: the next tab, the previous
// one; over the list: nothing
func TestShiftWheelTabs(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabMain)
	wheel := func(x int, b tea.MouseButton, shift bool) {
		m.Update(tea.MouseMsg{X: x, Y: 5, Button: b, Shift: shift, Action: tea.MouseActionPress})
	}
	from := m.cursor
	order := m.tabOrder(m.selected())
	at := slices.Index(order, tabMain)
	wheel(100, tea.MouseButtonWheelDown, true)
	if m.shownTab() != order[at+1] {
		t.Errorf("shift+down: tab %d, want %d", m.shownTab(), order[at+1])
	}
	wheel(100, tea.MouseButtonWheelRight, false)
	if m.shownTab() != order[at+2] {
		t.Errorf("right: tab %d, want %d", m.shownTab(), order[at+2])
	}
	wheel(100, tea.MouseButtonWheelUp, true)
	wheel(100, tea.MouseButtonWheelLeft, false)
	if m.shownTab() != tabMain {
		t.Errorf("shift+up, left: tab %d", m.shownTab())
	}
	wheel(10, tea.MouseButtonWheelDown, true)
	if m.shownTab() != tabMain || m.cursor != from {
		t.Errorf("over the list: tab %d, cursor %d", m.shownTab(), m.cursor)
	}
}

// Nothing matching the filter: its glyph, the filter quoted; nothing
// selected beside it, its glyph on the same line.
func TestEmptyStates(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 140, 16)
	press(m, "ctrl+f")
	typed(m, "auniset")
	press(m, "enter")
	view := screen(m)
	wantIn(t, view, "Nothing matches “auniset”", "esc clears the filter", "Nothing selected")
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, glyphs.NoMatch) != strings.Contains(l, gNoRow) {
			t.Errorf("their glyphs not on one line:\n%s", view)
			break
		}
	}
}

// Scrolled to its end, the list leaves a blank line at least over the bottom one, its
// last row still in sight; so too as its row stays put, redrawn
func TestListEndGap(t *testing.T) {
	m, _ := demoModel(t)
	for _, keys := range [][]string{{"G"}, {"g", "b", "G"}} {
		for _, h := range []int{12, 8} {
			resize(m, 100, h)
			press(m, keys...)
			for range 2 {
				lines := strings.Split(ansi.Strip(m.viewList(100)), "\n")
				if strings.TrimSpace(lines[len(lines)-1]) != "" {
					t.Errorf("%v, %d high:\n%s", keys, h, strings.Join(lines, "\n"))
				}
				if !slices.Contains(m.shownRows, m.cursor) {
					t.Errorf("%v, %d high: its last row out of sight", keys, h)
				}
			}
			press(m, "g", "g")
			if len(keys) > 1 {
				press(m, "g", "b")
			}
		}
	}
}

// A section of no row last, its done ones hidden: in sight with the last row,
// a blank line after it too
func TestListEndRowless(t *testing.T) {
	m, _ := demoModel(t)
	outbox := groupNames[board.Shipping]
	m.visible = slices.DeleteFunc(m.visible, func(r *board.Row) bool { return m.sectionKey(r) == outbox })
	m.hiddenDone[outbox] = 9
	resize(m, 100, 12)
	press(m, "G")
	for range 2 {
		view := ansi.Strip(m.viewList(100))
		lines := strings.Split(view, "\n")
		if !strings.Contains(view, "9 done") || strings.TrimSpace(lines[len(lines)-1]) != "" || !slices.Contains(m.shownRows, m.cursor) {
			t.Errorf("got:\n%s", view)
		}
	}
}

// withSpaces: spaces of no ticket added to the demo's, before and after
func withSpaces(m *model, n int) {
	var before, after []board.Space
	for i := range n {
		before = append(before, board.Space{Key: "project:b" + itoa(i), Name: "Before " + itoa(i)})
		after = append(after, board.Space{Key: "project:a" + itoa(i), Name: "After " + itoa(i)})
	}
	status := m.status
	status.Spaces = slices.Concat(before, status.Spaces, after)
	m.setRows(m.rows, status, false)
}

// Projects of no ticket, more than fit: each reached, in sight as it is
func TestHeadersReached(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "g", "b")
	withSpaces(m, 6)
	resize(m, 100, 15)
	wheel := func(b tea.MouseButton) func() {
		return func() { m.Update(tea.MouseMsg{X: 5, Y: 5, Button: b, Action: tea.MouseActionPress}) }
	}
	key := func(keys ...string) func() { return func() { press(m, keys...) } }
	for _, way := range []struct {
		name     string
		up, down func()
	}{
		{"k, j", key("k"), key("j")},
		{"the wheel", wheel(tea.MouseButtonWheelUp), wheel(tea.MouseButtonWheelDown)},
		{"ctrl+u, ctrl+d", key("ctrl+u"), key("ctrl+d")},
		{"ẞ, Þ", key("ẞ"), key("Þ")},
		{"gg, G", key("g", "g"), key("G")},
	} {
		last := len(m.visible) - 1
		m.move(last)
		for _, dir := range []struct {
			go_  func()
			to   int
			want string
		}{{way.up, 0, "Before 0"}, {way.down, last, "After 5"}} {
			for range 40 {
				dir.go_()
				if m.viewList(100); !slices.Contains(m.shownRows, m.cursor) {
					t.Fatalf("%s: row %d out of sight", way.name, m.cursor)
				}
				if way.name == "ẞ, Þ" && m.selected().Head == nil {
					t.Errorf("%s: on %s", way.name, m.selected().Key)
				}
			}
			if view := ansi.Strip(m.viewList(100)); m.cursor != dir.to || !strings.Contains(view, dir.want) {
				t.Errorf("%s: on %d, want %d:\n%s", way.name, m.cursor, dir.to, view)
			}
		}
	}
}

// The help, higher than its room: the margins dropped to fit, else scrolled;
// the frame no higher than the window
func TestHelpFits(t *testing.T) {
	m, _ := demoModel(t)
	for _, size := range [][2]int{{180, 28}, {120, 20}} {
		resize(m, size[0], size[1])
		press(m, "g", "?")
		v := m.View()
		if lipgloss.Height(v) > size[1] {
			t.Errorf("%dx%d: %d lines high:\n%s", size[0], size[1], lipgloss.Height(v), ansi.Strip(v))
		}
		if size[1] == 28 && !strings.Contains(ansi.Strip(v), "Move") {
			t.Errorf("%dx%d: Move's header cut:\n%s", size[0], size[1], ansi.Strip(v))
		}
		press(m, "g", "?")
	}
	// the laptop's screen, kitty's tab bar shown
	resize(m, 172, 44)
	if n := lipgloss.Height(m.viewHelp(m.listHeight())); n > m.listHeight() {
		t.Errorf("172x44: %d lines, scrolled", n)
	}
}

func TestHelpScrolls(t *testing.T) {
	m, _ := demoModel(t)
	for _, size := range [][2]int{{155, 30}, {120, 20}, {80, 24}} {
		resize(m, size[0], size[1])
		h := m.listHeight()
		whole := strings.Split(ansi.Strip(m.viewHelp(h)), "\n")
		if len(whole) <= h {
			t.Fatalf("%v: it fits, nothing tested", size)
		}
		press(m, "g", "?")
		top, seen := screen(m), ""
		if strings.Contains(top, "↑ ") || !strings.Contains(top, ui.Plural(len(whole)-h+1, "line")) {
			t.Errorf("%v: at its top:\n%s", size, top)
		}
		for range whole {
			if v := m.View(); lipgloss.Height(v) != size[1] {
				t.Fatalf("%v: %d lines high", size, lipgloss.Height(v))
			}
			seen += screen(m)
			press(m, "j")
		}
		for _, l := range whole {
			if l = strings.TrimSpace(ansi.Truncate(l, size[0], "")); !strings.Contains(seen, l) {
				t.Errorf("%v: never shown: %q", size, l)
			}
		}
		end := screen(m)
		if press(m, "k"); screen(m) == end {
			t.Errorf("%v: scrolled past its end", size)
		}
		for _, k := range [][2]string{{"home", top}, {"G", end}, {"g", top}, {"end", end}} {
			if press(m, k[0]); screen(m) != k[1] {
				t.Errorf("%v: %s:\n%s", size, k[0], screen(m))
			}
		}
		press(m, "g", "?")
		if press(m, "g", "?"); screen(m) != top {
			t.Errorf("%v: opened again, not at its top", size)
		}
		m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
		if m.helpTop == 0 {
			t.Errorf("%v: the wheel does nothing", size)
		}
		press(m, "g", "?")
	}
}

// Under the pinned title, which stays; the room filled, not left blank
func TestScrollCardLine(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 10)
	pickKey(t, m, "linear:INV-31")
	press(m, "tab")
	showTab(m, tabMain)
	before := strings.Split(screen(m), "\n")
	press(m, "j")
	after := strings.Split(screen(m), "\n")
	tabs := -1
	for i, l := range before {
		if strings.Contains(l, "Ticket") && strings.Contains(l, "Activity") {
			tabs = i
			break
		}
	}
	head := tabs + 3
	if tabs < 0 || !strings.Contains(before[tabs+2], "INV-31 ") || !strings.HasPrefix(strings.TrimSpace(before[head]), "├") ||
		!strings.HasPrefix(strings.TrimSpace(before[head+1]), "│") {
		t.Fatalf("no title, then a card joined, under the tabs:\n%s", strings.Join(before, "\n"))
	}
	for i := 0; i < head; i++ {
		if after[i] != before[i] {
			t.Errorf("line %d moved: %q, was %q", i, after[i], before[i])
		}
	}
	if !strings.Contains(after[head], "├┄") || !strings.Contains(after[head], "↑ 1 line ") {
		t.Errorf("the line above not told on the head's rule: %q", after[head])
	}
	for i := head + 1; i < len(after)-3; i++ {
		if after[i] != before[i+1] {
			t.Errorf("line %d: %q, want %q (a line up)", i, after[i], before[i+1])
		}
	}
	if !strings.Contains(before[len(before)-2], "╰┄") || !strings.Contains(before[len(before)-2], "↓ ") {
		t.Errorf("unscrolled, what's below not told:\n%s", strings.Join(before, "\n"))
	}
	if strings.TrimSpace(before[len(before)-3]) == "" {
		t.Errorf("unscrolled, its last line blank:\n%s", strings.Join(before, "\n"))
	}
}

// Dashed, with how many (the edge's line one of them); out of a card, a
// centered line
func TestTorn(t *testing.T) {
	card := ui.CardBox([]string{"a", "b", "c", "d", "e"}, 20)
	got := func(lines []string, above, below int) []string {
		var out []string
		for _, l := range ui.Torn(lines, above, below, 20) {
			out = append(out, ansi.Strip(l))
		}
		return out
	}
	window := card[2:5]
	if g := got(window, 2, 2); g[0] != "╭┄┄┄ ↑ 3 lines ┄┄┄┄╮" || g[1] != ansi.Strip(window[1]) || g[2] != "╰┄┄┄ ↓ 3 lines ┄┄┄┄╯" {
		t.Errorf("a card cut: %q", g)
	}
	if g := got(card[4:], 4, 0); g[2] != ansi.Strip(card[6]) || g[0] != "╭┄┄┄ ↑ 5 lines ┄┄┄┄╮" {
		t.Errorf("its end shown: %q", g)
	}
	if g := got([]string{"x", "y", "z"}, 0, 1); g[2] != "     ↓ 2 lines" || g[0] != "x" {
		t.Errorf("out of a card: %q", g)
	}
	if g := got(window, 0, 0); g[0] != ansi.Strip(window[0]) {
		t.Errorf("nothing hidden: %q", g)
	}
	if g := got(card[2:4], 2, 3); g[0] != ansi.Strip(card[2]) {
		t.Errorf("too short: %q", g)
	}
}

// Never scrolling against the move: an end clamping the snap onto a header,
// the next redraw undid it, a jolt on each k up from the bottom
func TestScrollHoldsOnRedraw(t *testing.T) {
	now := time.Now()
	var recs []source.Record
	n := 0
	for p := range 4 {
		id := "p" + itoa(p)
		recs = append(recs, source.Record{"kind": "project", "id": id, "title": "Project " + itoa(p), "state": "In Progress",
			"team": "Invoicing", "space": "project:" + id, "url": "u"})
		for i := range 9 {
			n++
			parent := "-"
			if i%4 == 3 {
				parent = "INV-" + itoa(n-1)
			}
			recs = append(recs, source.Record{"kind": "ticket", "id": "INV-" + itoa(n), "title": "Ticket " + itoa(n), "state": "Todo",
				"type": "unstarted", "priority": "2", "space": "project:" + id, "team": "Invoicing", "project": "Project " + itoa(p),
				"parent": parent, "labels": "-", "assignee": "-", "updated": itoa(int(now.Add(-time.Duration(n) * time.Hour).Unix())), "url": "u"})
		}
	}
	spaces, tickets := board.Spaces(recs, nil, nil, nil, demoLabels, "/c/api")
	for h := 10; h <= 30; h++ {
		m := newModel(tickets, board.Status{Spaces: spaces}, "")
		m.refresh = func(...string) tea.Cmd { return nil }
		resize(m, 100, h)
		press(m, "g", "b")
		m.View()
		for _, way := range []struct{ start, key string }{{"G", "k"}, {"gg", "j"}} {
			for _, k := range way.start {
				press(m, string(k))
			}
			m.View()
			for i := range len(m.visible) {
				before := m.offset
				press(m, way.key)
				m.View()
				drawn := m.offset
				if m.View(); m.offset != drawn {
					t.Fatalf("h %d, %s #%d: drawn at %d, redrawn at %d", h, way.key, i, drawn, m.offset)
				}
				if way.key == "k" && drawn > before || way.key == "j" && drawn < before {
					t.Fatalf("h %d, %s #%d: scrolled from %d to %d", h, way.key, i, before, drawn)
				}
			}
		}
	}
}

// The filter left with esc: back on the row I was on, the list and its
// details as they were scrolled; with enter: on the one found
func TestFilterLeft(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 140, 12)
	pickKey(t, m, m.visible[len(m.visible)-3].Key)
	m.View()
	press(m, "pgdown")
	m.View()
	was, screenWas := m.here(), screen(m)
	if was.offset == 0 || was.scroll == 0 {
		t.Fatalf("not scrolled: %+v", was)
	}
	first := m.visible[0]
	find := func(end string) {
		press(m, "ctrl+f")
		for _, r := range first.Label() {
			press(m, string(r))
			m.View()
		}
		if m.selected() == nil || m.selected().Key == was.key {
			t.Fatal("the filter didn't move me")
		}
		press(m, end)
		m.View()
	}
	find("esc")
	if got := m.here(); got != was || screen(m) != screenWas {
		t.Errorf("esc: %+v, was %+v", got, was)
	}
	find("enter")
	if press(m, "esc"); m.selected().Key == was.key {
		t.Error("enter, then esc: moved back")
	}
}

// Scrolled, a tab is as built: a wheel's step, a key's; anything else: built
// anew
func TestScrollBuildsNothing(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabActivity)
	resize(m, 170, 16)
	m.View()
	gen, at := m.gen, m.scroll
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress, X: 160, Y: 5})
	if m.View(); m.gen != gen || m.scroll == at {
		t.Errorf("the wheel: gen %d, was %d; at %d, was %d", m.gen, gen, m.scroll, at)
	}
	press(m, "pgup")
	if m.gen != gen {
		t.Error("pgup: built anew")
	}
	if press(m, "j"); m.gen == gen {
		t.Error("another row: not built anew")
	}
}
