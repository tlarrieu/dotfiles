package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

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

// A picker as wide as its widest item, as high as it opened: it filters
// in place, centered (its frame's margins even)
func TestPickerStaysPut(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\n"
	alicesTicket(t, m)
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
	frame := screen(m)
	lines := strings.Split(frame, "\n")
	found := false
	for n, l := range lines {
		if i := strings.Index(l, glyphs.Telescope); i >= 0 { // its bar's: two spaces in
			found = true
			if left := ui.Width(l[:i]) - 2; left != m.width-left-bw && left != m.width-left-bw-1 {
				t.Errorf("not centered: %d left of %d, in %d", left, bw, m.width)
			}
			if n != len(lines)-1-lipgloss.Height(m.viewPicker(m.width))+1 { // the bar's middle line
				t.Errorf("on line %d, not right over the bottom line", n)
			}
		}
	}
	if !found || !strings.Contains(frame, "E-invoicing") || !strings.Contains(frame, "Rename the invoices index") {
		t.Errorf("not over deck:\n%s", frame)
	}
}

// As high as it opened, its skills told yet or not, listed or not
func TestPromptStaysPut(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	var skills skillsMsg
	for _, n := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight"} {
		skills = append(skills, skill{name: n, description: "the " + n})
	}
	opened := lipgloss.Height(m.viewAsk(m.width, m.listHeight())) // its skills not told yet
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
	press(m, "down", "down", "down", "down", "down", "down", "down", "down") // from none picked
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
	press(m, "tab")
	typed(m, "o")
	all := append(mine, "user\tzoe\tZoé Far\t-\t-", "team\tops\tOps\t-")
	m.Update(listMsg{kind: reviewersList, team: "acme", lines: all})
	p := m.picker
	if p == nil {
		t.Fatal("closed")
	}
	frame := screen(m)
	if p.Filter.Value() != "o" || !strings.Contains(frame, glyphs.HexagonChecked+" Invoicing") || !strings.Contains(frame, "Zoé Far") ||
		!strings.Contains(frame, "Ops") || !strings.Contains(frame, glyphs.HexagonChecked+" Bob") {
		t.Errorf("not refilled as it was (typed %q):\n%s", p.Filter.Value(), frame)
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
	m.openText("A comment on #4127", "", nil) // a prompt, whatever its row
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

func TestBarMode(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 200, 40)
	pickKey(t, m, "pr:acme/api#4127")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeNormal+"  "+glyphs.SepRight) {
		t.Errorf("normal: %q", got)
	}
	press(m, "g")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeCommand+" g  "+glyphs.SepRight) || m.barModeOf() != theme.ModeCommand {
		t.Errorf("g: %q", got)
	}
	press(m, "z")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeNormal+"  ") {
		t.Errorf("gz, nothing: %q", got)
	}
	press(m, "ctrl+f")
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeInsert+"  ") {
		t.Errorf("filtering: %q", got)
	}
	press(m, "esc", "esc")
	m.filtering = false
	showTab(m, tabActivity)
	m.View()
	talkIn(m)
	if got := bottomLine(m); !strings.HasPrefix(got, "  "+glyphs.ModeLines+"  ") || !m.talkOn() { // a cursor's, as line mode's
		t.Errorf("comment mode: %q", got)
	}
}

// On the row selected already: full screen, as tab. A right click: out of it
func TestClickAgainFull(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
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
	quiet(m, r.Key)
	r.Drafts, r.Comments = 2, 1
	line := ansi.Strip(rowShown(m, r.Key))
	if i, j := strings.Index(line, glyphs.DraftComment+" 2"), strings.Index(line, glyphs.Comment+" 1"); i < 0 || j < 0 || i > j {
		t.Errorf("drafts not before the comments: %q", line)
	}
}

// The focus view, by level: someone else's work (to review) faded, mine
// lit, told apart; by stage, a review lit as mine (its section tells)
func TestFocusReviewsFaded(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	m, _ := demoModel(t)
	m.now = m.now.Truncate(2 * time.Second) // an even second: running checks' glyphs lit, not faint
	resize(m, 160, 40)
	faded := func(r *board.Row) bool { return strings.Contains(rowShown(m, r.Key), "\x1b[2;") }
	press(m, "g", "u")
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
	press(m, "g", "u")
	for _, r := range m.visible {
		if r.Group == board.Review && !r.Faded && faded(r) {
			t.Errorf("by stage, %s: faded", r.Key)
		}
	}
}

// Not counted, but failing the CI all the same
func TestChecksCancelled(t *testing.T) {
	checks := []pullrequest.Check{{Name: "Ruby tests (1)", State: "CANCELLED"}, {Name: "Lint", State: "PENDING"},
		{Name: "Ruby tests (2)", State: "FAILURE"}, {Name: "Ruby tests (3)", State: "CANCELLED"}}
	lines := plainText(checkLines(checks, 60))
	failed, cancelled, running := strings.Index(lines, "Ruby tests (2)"), strings.Index(lines, glyphs.Canceled+"  Ruby tests (1)"), strings.Index(lines, "Lint")
	if failed < 0 || running < failed || cancelled < running {
		t.Errorf("order, glyphs:\n%s", lines)
	}
	if n := checksCount(checks); n != 1 {
		t.Errorf("counted %d, want the failing one", n)
	}
	if n := checksCount(checks[:2]); n != 0 {
		t.Errorf("none failing: counted %d, want none", n)
	}
	if ci, _ := pullrequest.CI(checks[:2]); ci != "FAILURE" {
		t.Errorf("CI %s", ci)
	}
}

// A review under way (an agent on it, drafts in my pending review) goes on
// the bench, its children with it; a Sentry issue with an agent too
func TestSectionOf(t *testing.T) {
	review := &board.Row{Group: board.Review}
	working := &board.Row{Group: board.Review, Agent: "running"}
	drafted := &board.Row{Group: board.Review, Drafts: 2}
	child := &board.Row{Group: board.Review, Child: true, Parent: working}
	taken := &board.Row{Group: board.Errors, Bench: true}
	issue, ticket, mine := &board.Row{Group: board.Errors}, &board.Row{Group: board.Plan}, &board.Row{Group: board.Mine}
	for _, c := range []struct {
		name string
		r    *board.Row
		want board.Group
	}{
		{"review", review, board.Plan}, {"agent on it", working, board.Mine}, {"drafts", drafted, board.Mine},
		{"its child", child, board.Mine}, {"issue", issue, board.Plan}, {"agent on an issue", taken, board.Mine}, {"ticket", ticket, board.Plan}, {"mine", mine, board.Mine},
	} {
		if got := sectionOf(c.r); got != c.want {
			t.Errorf("%s: in %v, not %v", c.name, got, c.want)
		}
	}
	before := func(a, b *board.Row) bool {
		ra, rb := listRank(a), listRank(b)
		return ra[0] < rb[0] || ra[0] == rb[0] && ra[1] < rb[1]
	}
	if !before(issue, ticket) || !before(ticket, review) || !before(mine, taken) || !before(taken, working) {
		t.Errorf("out of order: issue %v, ticket %v, review %v; mine %v, issue taken %v, working %v",
			listRank(issue), listRank(ticket), listRank(review), listRank(mine), listRank(taken), listRank(working))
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

// The help page's descriptions: dimmed, "agent" in them magenta, not
// dimmed (whole words: agents too, not "agentic")
func TestHelpDescAgent(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	word := theme.Magenta.Render("agent")
	if got, want := helpDesc("prompt agent"), theme.Dim.Render("prompt ")+word+theme.Dim.Render(""); got != want {
		t.Errorf("prompt agent: %q, want %q", got, want)
	}
	if got := helpDesc("close agent / dismiss failed"); !strings.HasPrefix(got, theme.Dim.Render("close ")+word) {
		t.Errorf("close agent: %q", got)
	}
	if got := helpDesc("agents"); got != theme.Dim.Render("")+theme.Magenta.Render("agents")+theme.Dim.Render("") {
		t.Errorf("agents: %q", got)
	}
	if got := helpDesc("agentic refresh"); got != theme.Dim.Render("agentic refresh") {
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
	resize(m, 200, 30)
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
	if shown() || !strings.Contains(ansi.Strip(m.viewBottom()), glyphs.Updated) {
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
