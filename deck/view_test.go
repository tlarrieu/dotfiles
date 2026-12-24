package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/board"
)

// No rule parting the details from the list (their cards do), full
// screen nor beside it: their text a cell in, and a
// click on a tab that tab, either way
func TestDetailNoRule(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabMain)
	listW, _ := m.panes()
	for _, full := range []bool{false, true} {
		m.detailFull = full
		left := 0
		if !full {
			left = listW
		}
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		for i, line := range lines[:len(lines)-1] {
			if cell := []rune(line + strings.Repeat(" ", m.width)); strings.ContainsRune("│┃", cell[left]) {
				t.Fatalf("full %v: a rule on line %d: %q", full, i, line)
			}
			if w(line) > m.width {
				t.Fatalf("full %v: line %d wider than the window: %q", full, i, line)
			}
		}
		tabs := string([]rune(lines[0])[left:])
		lead := "  " + gDollar + " Agent" // (a cell of padding, the pill's: its cap's room; a theme's: its dim pill's cap; its key's glyph)
		if pill.GetBackground() != (lipgloss.NoColor{}) {
			lead = " " + gCapLeft + gDollar + " Agent"
		}
		if !strings.HasPrefix(tabs, lead) {
			t.Fatalf("full %v: the tabs not a cell in: %q", full, tabs)
		}
		m.setTab(tabMain)
		at := strings.Index(tabs, "Discussion")
		m.Update(tea.MouseMsg{X: left + w(tabs[:at]), Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if m.shownTab() != tabDiscussion {
			t.Fatalf("full %v: a click on Discussion, tab %d", full, m.shownTab())
		}
	}
}

// A picker as wide as its widest item, as high as it opened: it filters
// in place, centered (its frame's margins even)
func TestPickerStaysPut(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	pickKey(t, m, "space:INV-33")
	press(m, "a")
	if m.picker == nil {
		t.Fatalf("no picker: %q", m.note)
	}
	box := m.viewPicker(m.width)
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	if bw >= 76 {
		t.Errorf("as wide as before: %d", bw)
	}
	for _, typed := range []string{"b", "bob", "nope"} {
		for range typed {
			press(m, "backspace")
		}
		for _, k := range typed {
			press(m, string(k))
		}
		if got := m.viewPicker(m.width); lipgloss.Width(got) != bw || lipgloss.Height(got) != bh {
			t.Errorf("%q: %dx%d, opened %dx%d", typed, lipgloss.Width(got), lipgloss.Height(got), bw, bh)
		}
	}
	if !strings.Contains(ansi.Strip(m.viewPicker(m.width)), "Nothing matches “nope”") {
		t.Errorf("nothing matching: not told what:\n%s", ansi.Strip(m.viewPicker(m.width)))
	}
	// Centered, right over the bottom line, over deck (the list beside
	// it, the rows under it: still there)
	frame := ansi.Strip(m.View())
	lines := strings.Split(frame, "\n")
	found := false
	for n, l := range lines {
		if i := strings.Index(l, gTelescope); i >= 0 { // (its bar's: a space in)
			found = true
			if left := w(l[:i]) - 1; left != m.width-left-bw && left != m.width-left-bw-1 {
				t.Errorf("not centered: %d left of %d, in %d", left, bw, m.width)
			}
			if n != len(lines)-1-lipgloss.Height(m.viewPicker(m.width))+1 { // (the bar's middle line)
				t.Errorf("on line %d, not right over the bottom line", n)
			}
		}
	}
	if !found || !strings.Contains(frame, "E-invoicing") || !strings.Contains(frame, "Rename the invoices index") {
		t.Errorf("not over deck:\n%s", frame)
	}
}

// The prompt as high as it opened, its skills told yet or not, listed or
// not (once / is typed), 6 at most (the one picked among them); opened
// again where they were told, known at once; no keys told
func TestPromptStaysPut(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	var skills skillsMsg
	for _, n := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight"} {
		skills = append(skills, skill{n, "the " + n, ""})
	}
	opened := lipgloss.Height(m.viewAsk(m.width, m.listHeight())) // (its skills not told yet)
	m.Update(askMsg{m.ask, skills})
	if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != opened {
		t.Errorf("its skills told: %d lines, opened %d", got, opened)
	}
	// Opened there again: its skills listed at once
	press(m, "esc", "i")
	if len(m.ask.skills) != len(skills) {
		t.Errorf("opened again: %d skills at once", len(m.ask.skills))
	}
	if view := ansi.Strip(m.viewAsk(m.width, m.listHeight())); strings.Contains(view, "/one") || strings.Contains(view, "enter: send") {
		t.Errorf("listed before /, or its keys told:\n%s", view)
	}
	typed(m, "/")
	view := ansi.Strip(m.viewAsk(m.width, m.listHeight()))
	if !strings.Contains(view, "/six") || strings.Contains(view, "/seven") {
		t.Errorf("not 6 skills listed:\n%s", view)
	}
	press(m, "down", "down", "down", "down", "down", "down", "down", "down") // (from none picked)
	if view := ansi.Strip(m.viewAsk(m.width, m.listHeight())); !strings.Contains(view, "/eight") || strings.Contains(view, "/one") {
		t.Errorf("the one picked not in sight:\n%s", view)
	}
	press(m, "up", "up", "up", "up", "up", "up", "up", "up")
	h := lipgloss.Height(m.viewAsk(m.width, m.listHeight()))
	for _, k := range "tw" {
		press(m, string(k))
		if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != h {
			t.Errorf("typed %q: %d lines, opened %d", m.ask.input.Value(), got, h)
		}
	}
	typed(m, "x hello")
	if got := lipgloss.Height(m.viewAsk(m.width, m.listHeight())); got != h {
		t.Errorf("no skill listed: %d lines, opened %d", got, h)
	}
}

// A picker opened on a partial list (mine alone), the full one read
// behind: on it in place, what's checked, unchecked and typed kept
func TestPickerRefilled(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	mine := []string{"team\tinvoicing\tInvoicing\tmine", "user\tbob\tBob\tteammate\t-"}
	m.Update(reviewersMsg{row: r, org: "acme", now: []string{"user:bob"}, lines: mine, partial: true})
	if m.picker == nil {
		t.Fatal("no picker")
	}
	press(m, "tab") // Invoicing checked
	typed(m, "o")
	all := append(mine, "user\tzoe\tZoé Far\t-\t-", "team\tops\tOps\t-")
	m.Update(listMsg{kind: reviewersList, team: "acme", lines: all})
	p := m.picker
	if p == nil {
		t.Fatal("closed")
	}
	frame := ansi.Strip(m.View())
	if p.filter.Value() != "o" || !strings.Contains(frame, gHexagonChecked+" Invoicing") || !strings.Contains(frame, "Zoé Far") ||
		!strings.Contains(frame, "Ops") || !strings.Contains(frame, gHexagonChecked+" Bob") {
		t.Errorf("not refilled as it was (typed %q):\n%s", p.filter.Value(), frame)
	}
}

// A narrow pane: its tabs on a line, those past it dropped (the active
// one kept), each clickable where it shows
func TestTabsFitNarrowPane(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 20})
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "tab") // (full: a window this narrow, the list alone else)
	m.setTab(tabDiff)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if !strings.Contains(lines[0], "Code") || strings.Contains(lines[1], "Discussion") || strings.Contains(lines[1], "Overview") {
		t.Errorf("the tabs not on a line, the active one kept:\n%s", strings.Join(lines[:5], "\n"))
	}
	for _, s := range m.tabSpots {
		if s.end > m.width-1-detailInset {
			t.Errorf("a tab past the pane: %+v", s)
		}
	}
}

// A confirmation, a picker about a row gone on a reload (merged, closed):
// closed, so told, y not acting on it; a prompt stays (what's typed kept)
func TestDialogsGoWithTheirRow(t *testing.T) {
	m, s := demoModel(t)
	s.replies["queue_concerns"] = "Its CI fails"
	pickKey(t, m, "pr:acme/api#4127")
	pressMerge(m)
	if m.confirm == nil {
		t.Fatal("no confirmation")
	}
	without := func(key string) []*board.Row {
		var rows []*board.Row
		for _, r := range m.rows {
			if r.Key != key && (r.Parent == nil || r.Parent.Key != key) {
				rows = append(rows, r)
			}
		}
		return rows
	}
	all := m.rows
	m.Update(boardMsg{rows: without("pr:acme/api#4127")})
	n := len(s.called)
	press(m, "y")
	if m.confirm != nil || !strings.Contains(m.note, "gone meanwhile") || len(s.called) != n {
		t.Errorf("the confirmation kept, or acted on: %v %q %q", m.confirm != nil, m.note, s.called[n:])
	}
	m.Update(boardMsg{rows: all})
	m.openText("A comment on #4127", "", nil) // (a prompt, whatever its row)
	typed(m, "half typed")
	m.Update(boardMsg{rows: without("pr:acme/api#4127")})
	if m.ask == nil || m.ask.input.Value() != "half typed" {
		t.Errorf("the prompt closed with its row")
	}
}

// The list's columns: wider at once, narrower once they've needed less
// room a while (colsSettle); anew at another width
func TestColumnsSettle(t *testing.T) {
	m, _ := demoModel(t)
	at := m.now
	wide, narrow := columns{6, 5, 4}, columns{4, 5, 3}
	if got := m.settled(wide, 100); got != wide {
		t.Fatalf("first: %v", got)
	}
	if got := m.settled(narrow, 100); got != wide {
		t.Errorf("narrower at once: %v", got)
	}
	m.now = at.Add(colsSettle - time.Second)
	if got := m.settled(narrow, 100); got != wide {
		t.Errorf("narrower before it settled: %v", got)
	}
	m.now = at.Add(colsSettle)
	if got := m.settled(narrow, 100); got != narrow {
		t.Errorf("not narrower once settled: %v", got)
	}
	if got := m.settled(wide, 100); got != wide {
		t.Errorf("not wider at once: %v", got)
	}
	if got := m.settled(narrow, 120); got != narrow {
		t.Errorf("another width: %v", got)
	}
}

// The bottom line's first block, what keys do now, as nvim's modes: a
// chord begun (command, the chord told), typing (insert), comment mode
// (visual), else normal
func TestBarMode(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	pickKey(t, m, "pr:acme/api#4127")
	bottom := func() string {
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		return lines[len(lines)-1]
	}
	if got := bottom(); !strings.HasPrefix(got, "  "+gModeNormal+"  "+sepRight) {
		t.Errorf("normal: %q", got)
	}
	press(m, "g")
	if got := bottom(); !strings.HasPrefix(got, "  "+gModeCommand+" g  "+sepRight) || m.barModeOf() != modeCommand {
		t.Errorf("g: %q", got)
	}
	press(m, "z")
	if got := bottom(); !strings.HasPrefix(got, "  "+gModeNormal+"  ") {
		t.Errorf("gz, nothing: %q", got)
	}
	press(m, "ctrl+f")
	if got := bottom(); !strings.HasPrefix(got, "  "+gModeInsert+"  ") {
		t.Errorf("filtering: %q", got)
	}
	press(m, "esc", "esc")
	m.filtering = false
	showTab(m, tabDiscussion)
	m.View() // (its comments known, as drawn)
	talkIn(m)
	if got := bottom(); !strings.HasPrefix(got, "  "+gModeLines+"  ") || !m.talkOn() { // (a cursor's, as line mode's)
		t.Errorf("comment mode: %q", got)
	}
}

// A click on the row selected already: full screen, as tab; on another:
// selected, the details beside the list still; a right click: out of full
// screen, as tab again (beside the list: nothing)
func TestClickAgainFull(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	at := pickKey(t, m, "pr:acme/api#4127")
	m.View()
	rowY := func(at int) int {
		for i, r := range m.shownRows {
			if r == at {
				return i
			}
		}
		t.Fatal("its row not on screen")
		return 0
	}
	y := rowY(at)
	click := func(b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: 10, Y: y, Button: b, Action: tea.MouseActionPress})
		m.View()
	}
	state := func() string {
		if m.full() {
			return "full"
		}
		return "split"
	}
	for i, c := range []struct {
		b    tea.MouseButton
		want string
	}{
		{tea.MouseButtonLeft, "full"}, {tea.MouseButtonRight, "split"}, {tea.MouseButtonRight, "split"},
		{tea.MouseButtonLeft, "full"}, {tea.MouseButtonRight, "split"},
	} {
		click(c.b)
		if got := state(); got != c.want {
			t.Fatalf("%d: %s, want %s", i, got, c.want)
		}
	}
	y = rowY(at + 1)
	click(tea.MouseButtonLeft)
	if got := state(); got != "split" || m.cursor != at+1 {
		t.Fatalf("another row: %s, cursor %d", got, m.cursor)
	}
}

// My pending review's comments, on the row: their count, before the
// others'
func TestDraftsOnRow(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	r.Drafts, r.Comments = 2, 1
	line := ansi.Strip(rowShown(m, r.Key))
	if i, j := strings.Index(line, gDraftComment+" 2"), strings.Index(line, gComment+" 1"); i < 0 || j < 0 || i > j {
		t.Errorf("drafts not before the comments: %q", line)
	}
}

// The focus view, by level: someone else's work (to review) faded, mine
// lit, told apart; by stage, a review lit as mine (its section tells)
func TestFocusReviewsFaded(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(was)
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	faded := func(r *board.Row) bool { return strings.Contains(rowShown(m, r.Key), "\x1b[2;") }
	press(m, "u")
	seen := map[bool]bool{}
	for _, r := range m.visible {
		review := r.Group == board.Review
		if faded(r) != review {
			t.Errorf("focus, %s (a review: %v): faded %v", r.Key, review, faded(r))
		}
		seen[review] = true
	}
	if !seen[true] || !seen[false] {
		t.Fatalf("no review and no work of mine to tell apart: %v", seen)
	}
	press(m, "u") // (back to the stages)
	for _, r := range m.visible {
		if r.Group == board.Review && !r.Faded && faded(r) {
			t.Errorf("by stage, %s: faded", r.Key)
		}
	}
}

// Cancelled checks: as such (their glyph, muted), after those failing and
// running, no log read for them; not counted (the failing ones alone),
// failing the CI all the same
func TestChecksCancelled(t *testing.T) {
	checks := []check{{Name: "Ruby tests (1)", State: "CANCELLED"}, {Name: "Lint", State: "SUCCESS"},
		{Name: "Ruby tests (2)", State: "FAILURE"}, {Name: "Ruby tests (3)", State: "CANCELLED"}}
	lines := ansi.Strip(strings.Join(checkLines(checks, 60), "\n"))
	failed, cancelled, passed := strings.Index(lines, "Ruby tests (2)"), strings.Index(lines, gCanceled+"  Ruby tests (1)"), strings.Index(lines, "Lint")
	if failed < 0 || cancelled < failed || passed < cancelled {
		t.Errorf("order, glyphs:\n%s", lines)
	}
	if n := checksCount(checks); n != 1 {
		t.Errorf("counted %d, want the failing one", n)
	}
	if n := checksCount(checks[:2]); n != 0 {
		t.Errorf("none failing: counted %d, want none", n)
	}
	if ci, _ := checksCI(checks[:2]); ci != "FAILURE" {
		t.Errorf("CI %s", ci)
	}
}

// A row's section: Sentry's issues and reviews in the inbox; a review
// under way (an agent on it, drafts in my pending review) on the bench,
// its children with it; in each, by kind (see listRank)
func TestSectionOf(t *testing.T) {
	review := &board.Row{Group: board.Review}
	working := &board.Row{Group: board.Review, Agent: "running"}
	drafted := &board.Row{Group: board.Review, Drafts: 2}
	child := &board.Row{Group: board.Review, Child: true, Parent: working}
	issue, ticket, mine := &board.Row{Group: board.Errors}, &board.Row{Group: board.Plan}, &board.Row{Group: board.Mine}
	for _, c := range []struct {
		name string
		r    *board.Row
		want board.Group
	}{
		{"review", review, board.Plan}, {"agent on it", working, board.Mine}, {"drafts", drafted, board.Mine},
		{"its child", child, board.Mine}, {"issue", issue, board.Plan}, {"ticket", ticket, board.Plan}, {"mine", mine, board.Mine},
	} {
		if got := sectionOf(c.r); got != c.want {
			t.Errorf("%s: in %v, not %v", c.name, got, c.want)
		}
	}
	before := func(a, b *board.Row) bool {
		ra, rb := listRank(a), listRank(b)
		return ra[0] < rb[0] || ra[0] == rb[0] && ra[1] < rb[1]
	}
	if !before(issue, ticket) || !before(ticket, review) || !before(mine, working) {
		t.Errorf("out of order: issue %v, ticket %v, review %v; mine %v, working %v",
			listRank(issue), listRank(ticket), listRank(review), listRank(mine), listRank(working))
	}
}

// A ticket done but talked about since (Talk): not closed, shown without
// za to answer; done alone: closed
func TestClosedTicketTalked(t *testing.T) {
	done := &board.Row{Ticket: &board.Ticket{Type: "completed"}}
	talked := &board.Row{Ticket: &board.Ticket{Type: "completed", Talk: "c9"}}
	if !closedTicket(done) || closedTicket(talked) {
		t.Errorf("closed: %v (done), %v (talked about since)", closedTicket(done), closedTicket(talked))
	}
}

// A provider's refresh failed: its name, why as its tracker told it, first
// in the strip (the row's agent's at its end, by its block)
func TestStaleSaid(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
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
		if b := strings.TrimSpace(ansi.Strip(m.viewBottom())); !strings.Contains(b, sepRight+" "+c.want+" ") || !strings.HasSuffix(b, " "+sepLeft+" "+gLevel+" sentry") {
			t.Errorf("%q: %q", c.want, b)
		}
	}
}

// The help page's descriptions: dimmed, "agent" in them magenta, not
// dimmed (whole words: agents too, not "agentic")
func TestHelpDescAgent(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	word := magenta.Render("agent")
	if got, want := helpDesc("prompt agent"), dim.Render("prompt ")+word+dim.Render(""); got != want {
		t.Errorf("prompt agent: %q, want %q", got, want)
	}
	if got := helpDesc("close agent / dismiss failed"); !strings.HasPrefix(got, dim.Render("close ")+word) {
		t.Errorf("close agent: %q", got)
	}
	if got := helpDesc("agents"); got != dim.Render("")+magenta.Render("agents")+dim.Render("") {
		t.Errorf("agents: %q", got)
	}
	if got := helpDesc("agentic refresh"); got != dim.Render("agentic refresh") {
		t.Errorf("agentic: %q", got)
	}
	if ansi.Strip(helpDesc("comment (agent's work: note)")) != "comment (agent's work: note)" {
		t.Error("text changed")
	}
}

// A refresh's failure: told as it comes, for failShown, then how long ago
// the data was loaded again; told again as it changes, not as it stays
func TestFailureFades(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	m.refreshing = false
	load := func(st board.Status) {
		m.setRows(m.rows, st, true)
	}
	shown := func() bool { _, failed := m.barStatus(); return failed }
	load(board.Status{LinearStale: "timed out"})
	if !shown() {
		t.Fatalf("not told: %q", ansi.Strip(m.viewBottom()))
	}
	m.now = m.now.Add(failShown + time.Second)
	if shown() || !strings.Contains(ansi.Strip(m.viewBottom()), gUpdated) {
		t.Fatalf("still told: %q", ansi.Strip(m.viewBottom()))
	}
	load(board.Status{LinearStale: "timed out"})
	if shown() {
		t.Errorf("the same, told again")
	}
	load(board.Status{LinearStale: "portal busy"})
	if !shown() {
		t.Errorf("changed, not told")
	}
}
