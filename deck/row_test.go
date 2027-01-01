package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// An idle agent's title stays plain.
func TestTitleInAgentColor(t *testing.T) {
	colorsOn(t, termenv.ANSI)
	m, _ := demoModel(t)
	c := m.measure()
	seen := 0
	for _, r := range m.visible {
		if r.Faded || r.Italic || r.Main || r.Child || len(r.Title) < 8 {
			continue
		}
		line, start := m.row(r, c, 160, false), r.Title[:8]
		switch f, ok := agentFace(r); {
		case ok && r.Agent != "idle":
			if want := f.style.Render(start); !strings.Contains(line, strings.TrimSuffix(want, "\x1b[0m")) {
				t.Errorf("%s: title not in its agent's %s color: %q", r.Label(), r.Agent, line)
			}
			seen++
		case !strings.Contains(line, " "+start) && !strings.Contains(line, "\x1b[0m"+start):
			t.Errorf("%s: title styled: %q", r.Label(), line)
		}
	}
	if seen == 0 {
		t.Fatal("no row with an agent in the demo")
	}
}

// Stuck, its agent's face and title turn red: running still, but lit for that
func TestStuckFace(t *testing.T) {
	colorsOn(t, termenv.ANSI)
	noTones(t)
	m, _ := demoModel(t)
	m.now = m.now.Truncate(2 * time.Second) // an even second: at work, lit
	r := &board.Row{Key: "k", Title: "Round the totals", Agent: "running", Session: "s"}
	for level, s := range map[board.Level]lipgloss.Style{board.None: theme.Blue, board.Stuck: theme.Red} {
		r.SetLevel(level)
		line := m.row(r, m.measure(), 160, false)
		for _, want := range []string{s.Render(gAgentRunning + " "), s.Render(r.Title)} {
			if !strings.Contains(line, want) {
				t.Errorf("%s: no %q in %q", level, want, line)
			}
		}
	}
}

// A row's dot: the active pill's color once selected; else lit when it needs
// me, cyan when just changed
func TestRowDot(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-12")
	r := m.selected()
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	dot := func(selected bool) string {
		line := m.row(r, m.measure(), 120, selected)
		return line[:strings.Index(line, glyphs.BulletTie)+len(glyphs.BulletTie)]
	}
	r.NeedsMe = false
	if got := dot(false); !strings.HasSuffix(got, ui.SGR(theme.CardLine)+glyphs.BulletTie) {
		t.Errorf("nothing to do: %q", got)
	}
	r.NeedsMe = true
	if got := dot(false); got != " "+glyphs.BulletTie {
		t.Errorf("needing me: %q", got)
	}
	m.flash[r.Key] = m.now.Add(time.Second)
	if got := dot(false); !strings.HasSuffix(got, ui.SGR(theme.Cyan)+glyphs.BulletTie) {
		t.Errorf("just changed: %q", got)
	}
	if got := dot(true); !strings.Contains(got, ui.SGR(ui.PillInk())) || ui.PillInk().GetForeground() != theme.Band.GetForeground() {
		t.Errorf("selected: %q", got)
	}
}

// One glyph: what matters most about it, in its CI's color; pulsing while its
// checks run
func TestPRFace(t *testing.T) {
	for _, tc := range []struct {
		name   string
		r      board.Row
		glyph  string
		style  lipgloss.Style
		pulses bool
	}{
		{"open, passing", board.Row{Review: "REVIEW_REQUIRED", CI: "SUCCESS"}, glyphs.PullRequest, theme.Green, false},
		{"draft, running", board.Row{Review: "DRAFT", CI: "PENDING", CIRunning: true}, glyphs.Draft, theme.Blue, true},
		{"approved, failing", board.Row{Review: "APPROVED", CI: "FAILURE"}, glyphs.Approved, theme.Red, false},
		{"failing, still running", board.Row{Review: "APPROVED", CI: "FAILURE", CIRunning: true}, glyphs.Approved, theme.Red, true},
		{"asked of me, running", board.Row{Stage: board.StReview, Review: "REVIEW_REQUIRED", CI: "PENDING"}, glyphs.PullRequest, theme.Blue, true},
		{"asked of my team, running", board.Row{Stage: board.StTeam, Review: "REVIEW_TEAM", CI: "PENDING"}, faces["REVIEW_TEAM"].glyph, theme.Blue, false},
		{"asked of my team, failing, still running", board.Row{Stage: board.StTeam, Review: "REVIEW_TEAM", CI: "FAILURE", CIRunning: true}, faces["REVIEW_TEAM"].glyph, theme.Red, false},
		{"a conflict, passing", board.Row{Review: "CONFLICT", CI: "SUCCESS"}, glyphs.Conflict, theme.Red, false},
		{"a conflict, running", board.Row{Review: "CONFLICT", CI: "PENDING"}, glyphs.Conflict, theme.Red, false},
		{"closed, passing", board.Row{Review: "APPROVED", CI: "SUCCESS", Closed: true}, glyphs.PullClosed, theme.Red, false},
		{"deployed", board.Row{Review: "DEPLOYED"}, glyphs.Deployed, theme.Green, false},
		{"no CI told", board.Row{Review: "DRAFT"}, glyphs.Draft, theme.Dim, false},
	} {
		f, ok := prFace(&tc.r)
		if !ok || f.glyph != tc.glyph || f.style.GetForeground() != tc.style.GetForeground() || f.style.GetFaint() != tc.style.GetFaint() {
			t.Errorf("%s: %q %v, want %q", tc.name, f.glyph, f.style.GetForeground(), tc.glyph)
		}
		if checksRunning(&tc.r) != tc.pulses {
			t.Errorf("%s: pulsing %v", tc.name, !tc.pulses)
		}
	}
}

// Running checks, an agent at work, its subagents: their glyphs pulse smoothly in the theme's
// colors, on a faded row too, frames due for them; faint every other second
// without
func TestFacesPulse(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	from, to, tones := theme.GlowFrom, theme.GlowTo, theme.GlowTones
	t.Cleanup(func() { theme.GlowFrom, theme.GlowTo, theme.GlowTones = from, to, tones })
	const sky = "#6496c8"
	for name, tc := range map[string]struct {
		r     board.Row
		glyph string
	}{
		"checks":    {board.Row{Key: "pr:o/api#1", Number: 1, Repo: "o/api", Title: "T", Review: "DRAFT", CI: "PENDING", Faded: true}, glyphs.Draft},
		"agent":     {board.Row{Key: "k", Title: "T", Agent: "running", Session: "s", Faded: true}, gAgentRunning},
		"subagents": {board.Row{Key: "k", Title: "T", Agent: "idle", Session: "s", Subagents: 2, Faded: true}, gSubagents + " 2"},
	} {
		m, _ := demoModel(t)
		resize(m, 160, 40)
		r := &tc.r
		m.visible = []*board.Row{r}
		c := m.measure()
		theme.GlowFrom, theme.GlowTo, theme.GlowTones = "#000000", "", map[string]string{"": "#ffffff", "4": sky}
		seen := map[string]bool{}
		for i := range 12 {
			m.glowAt = time.UnixMilli(0).Add(time.Duration(i) * time.Second / glowFPS)
			want := theme.Fg(theme.Blend(sky, theme.GlowFrom, theme.GlowAt(m.glowAt))).Render(tc.glyph + " ")
			if line := m.row(r, c, 80, false); !strings.Contains(line, want) {
				t.Errorf("%s, frame %d: no %q in %q", name, i, want, line)
			}
			seen[want] = true
		}
		if len(seen) < 10 {
			t.Errorf("%s: %d shades in a second", name, len(seen))
		}
		if !m.rowsGlow() || !m.glowing() {
			t.Errorf("%s: no frame due", name)
		}
		theme.GlowTones = nil
		for sec, s := range []lipgloss.Style{theme.Blue, theme.Blue.Faint(true)} {
			m.now = time.Unix(int64(sec), 0)
			if line := m.row(r, c, 80, false); !strings.Contains(line, s.Render(tc.glyph+" ")) {
				t.Errorf("%s, no theme, second %d: %q", name, sec, line)
			}
		}
		if m.rowsGlow() {
			t.Errorf("%s: frames due without the theme", name)
		}
	}
	for _, r := range []board.Row{{Agent: "running", Level: board.Stuck}, {Agent: "done"}, {Agent: "attention"}, {Agent: "monitoring"}} {
		if agentWorks(&r) {
			t.Errorf("%s, level %v: pulsing", r.Agent, r.Level)
		}
	}
}

// Pull requests alone: a column as wide as their one glyph, its spinner too
func TestPRFaceWidth(t *testing.T) {
	m, _ := demoModel(t)
	var r *board.Row
	for _, x := range m.rows {
		if x.Key == "pr:acme/api#4120" {
			r = x
		}
	}
	m.visible = []*board.Row{r}
	c := m.measure()
	if c.lead != faceW {
		t.Fatalf("%d cells, want %d", c.lead, faceW)
	}
	idle := m.row(r, c, 100, false)
	if !strings.Contains(idle, theme.Yellow.Render("5h")) {
		t.Errorf("waiting for 5h, its time not yellow: %q", idle)
	}
	m.syncing = map[string]int{syncKey(r): 1}
	if at, was := strings.Index(ansi.Strip(m.row(r, c, 100, false)), r.Title), strings.Index(ansi.Strip(idle), r.Title); ui.Width(ansi.Strip(m.row(r, c, 100, false))[:at]) != ui.Width(ansi.Strip(idle)[:was]) {
		t.Error("its title moved by the spinner")
	}
}

// Labels, assignee and since when are not in the stages' view; the Ticket
// tab shows them.
func TestTicketLabelsInStages(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	for _, l := range strings.Split(screen(m), "\n") {
		if strings.Contains(l, "(INV-31)") || strings.Contains(l, m.selected().Title[:12]) {
			if strings.Contains(l, glyphs.Label) || strings.Contains(l, glyphs.Assignee) || strings.HasSuffix(strings.TrimSpace(l), "25m") {
				t.Fatalf("labels, me or since when told: %q", l)
			}
			return
		}
	}
	t.Fatal("its row not shown")
}

// A ticket's priority leads its title, as a pull request's size; none: nothing
func TestTicketPriorityByItsTitle(t *testing.T) {
	m, _ := demoModel(t)
	r := &board.Row{Key: "linear:X-1", Title: "Sort it", Ticket: &board.Ticket{ID: "X-1"}, CI: "TICKET_STARTED", Review: "HIGH"}
	m.visible = []*board.Row{r}
	c := m.measure()
	if c.lead != faceW {
		t.Errorf("%d cells, want %d", c.lead, faceW)
	}
	for review, want := range map[string]string{
		"HIGH":        gTicketStarted + " " + glyphs.High + " Sort it",
		"NO_PRIORITY": gTicketStarted + "  Sort it",
	} {
		r.Review = review
		if line := ansi.Strip(m.row(r, c, 80, false)); !strings.Contains(line, want) {
			t.Errorf("%s: %q, want %q", review, line, want)
		}
	}
}

// A Sentry issue's one glyph: its substatus, in its level's color
func TestIssueFace(t *testing.T) {
	for _, tc := range []struct {
		level, sub, glyph string
		style             lipgloss.Style
	}{
		{"ERROR", "ONGOING", gOngoing, theme.Red},
		{"WARNING", "REGRESSED", gRegressed, theme.Yellow},
		{"INFO", "ESCALATING", gEscalating, theme.Blue},
		{"WARNING", "", gLevel, theme.Yellow},
		{"", "NEW", gNew, theme.Yellow},
	} {
		f, ok := issueFace(&board.Row{CI: tc.level, Review: tc.sub})
		if !ok || f.glyph != tc.glyph || f.style.GetForeground() != tc.style.GetForeground() || f.style.GetFaint() {
			t.Errorf("%s, %s: %q %v", tc.level, tc.sub, f.glyph, f.style.GetForeground())
		}
	}
	if _, ok := issueFace(&board.Row{}); ok {
		t.Error("nothing told: a face")
	}
}

// A project's short name, as set, whatever its length; else two letters; its
// worktree's slot after it, 0 the main one; the column no wider than it has to be
func TestProjectMark(t *testing.T) {
	m, _ := demoModel(t)
	m.shortNames = map[string]string{"billing": "bil", "ledger": "l"}
	for project, want := range map[string]string{"bil": "bil", "bil-4": "bil⁴", "l-12": "l¹²", "web": "we", "web-3": "we³", "x": "x", "": ""} {
		if got := m.projectMark(&board.Row{Project: project}); got != want {
			t.Errorf("%q: %q, want %q", project, got, want)
		}
	}
	for project, want := range map[string]string{"bil": "bil⁰", "web": "we⁰", "web-3": "we⁰"} {
		if got := m.projectMark(&board.Row{Project: project, Primary: true}); got != want {
			t.Errorf("%q, main worktree: %q, want %q", project, got, want)
		}
	}
	for project, want := range map[string]int{"website": faceW, "l": faceW, "l-4": faceW, "web-3": 3, "bil-4": 4} {
		m.visible = []*board.Row{{Key: "k", Project: project, Title: "T"}, {Key: "pr:o/api#1", Number: 1, Repo: "o/api"}}
		if got := m.measure().lead; got != want {
			t.Errorf("%s: %d cells, want %d", project, got, want)
		}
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
