package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/ui"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// onHead: the projects' view, on the header of the space named
func onHead(t *testing.T, m *model, name string) *board.Row {
	t.Helper()
	if m.mode != projectsMode {
		press(m, "g", "b")
	}
	at := slices.IndexFunc(m.visible, func(r *board.Row) bool { return r.Head != nil && r.Head.Name == name })
	if at < 0 {
		t.Fatalf("no header for %s", name)
	}
	m.move(at)
	return m.visible[at]
}

// A header is a row: before its tickets, counted as none of them, never folded
func TestHeads(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 180, 40)
	r := onHead(t, m, "E-invoicing")
	if next := m.visible[m.cursor+1]; next.Space != r.Space || next.Ticket == nil {
		t.Errorf("after it: %s", next.Key)
	}
	lipgloss.SetColorProfile(termenv.ANSI)
	lit := m.viewList(80)
	press(m, "j")
	if m.viewList(80) == lit {
		t.Error("selected, drawn as not")
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	press(m, "k")
	wantIn(t, screen(m), "in progress", "In Progress", "Triage", "Done")
	press(m, "o")
	if len(s.focused) != 1 || !strings.HasSuffix(s.focused[0], "/project/p1") {
		t.Errorf("o: %q", s.focused)
	}
	onHead(t, m, "Invoicing")
	wantIn(t, screen(m), "Team", "Backlog")
	press(m, "o")
	if len(s.focused) != 2 || s.focused[1] != "https://linear.app/acme/team/INV/active" {
		t.Errorf("o on a team: %q", s.focused)
	}
	onHead(t, m, "Credit notes")
	wantIn(t, screen(m), "No open ticket")
	press(m, "g", "b")
	if slices.ContainsFunc(m.visible, func(r *board.Row) bool { return r.Head != nil }) {
		t.Error("in the stages' view too")
	}
}

// Every key on it: none takes it for a ticket or a pull request
func TestHeadKeys(t *testing.T) {
	for _, name := range []string{"E-invoicing", "Invoicing"} {
		for _, k := range strings.Fields("a b c e f h i l m n o p r s t v w x A C E I L M N O P R T 1 2 3 4 $ space tab é ctrl+k ctrl+t ctrl+d ctrl+u þ ß yy zz enter pgdown pgup home end alt+tab ctrl+s") {
			m, _ := demoModel(t)
			resize(m, 180, 40)
			onHead(t, m, name)
			switch k {
			case "space":
				press(m, " ")
			case "yy", "zz":
				press(m, k[:1], k[1:])
			default:
				press(m, k)
			}
			m.View()
			press(m, "j", "k")
			m.View()
		}
	}
}

// Filtered: a header there for its name, or a ticket of its; typed, the cursor
// on the ticket
func TestHeadsFiltered(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 100, 40)
	onHead(t, m, "E-invoicing")
	typed := func(text string) []string {
		press(m, "ctrl+f")
		m.filter.SetValue("")
		for _, k := range text {
			press(m, string(k))
		}
		press(m, "enter")
		var out []string
		for _, r := range m.visible {
			out = append(out, r.Key)
		}
		return out
	}
	if got := typed("schematron"); !slices.Equal(got, []string{"project:p1", "space:INV-28", "space:INV-29"}) || m.selected().Key != "space:INV-29" {
		t.Errorf("a ticket's: %q, on %s", got, m.selected().Key)
	}
	press(m, "k", "k")
	if m.selected().Key != "project:p1" {
		t.Errorf("k: on %s", m.selected().Key)
	}
	if got := typed("credit notes"); !slices.Contains(got, "project:p2") || slices.Contains(got, "project:p1") {
		t.Errorf("a project's: %q", got)
	}
	if view := ansi.Strip(m.viewList(100)); strings.Contains(view, "E-invoicing") {
		t.Errorf("a project of none:\n%s", view)
	}
}

// The board reloaded, the projects in another order: still on it
func TestHeadKept(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 100, 40)
	r := onHead(t, m, "Credit notes")
	status := m.status
	status.Spaces = slices.Clone(status.Spaces)
	slices.Reverse(status.Spaces)
	m.setRows(slices.Clone(m.rows), status, true)
	if m.selected().Key != r.Key {
		t.Errorf("on %s", m.selected().Key)
	}
	if m.viewList(100); len(m.rowLines) != len(m.visible) || !slices.IsSorted(m.rowLines) {
		t.Errorf("rows' lines: %v for %d rows", m.rowLines, len(m.visible))
	}
}

// What a header tells, then less of it as it narrows: the name last
func TestHeadFacts(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 180, 40)
	r := onHead(t, m, "E-invoicing")
	due := r.Head.Due.Format("Jan 02")
	line := func(width int) string {
		for _, l := range strings.Split(ansi.Strip(m.viewList(width)), "\n") {
			if strings.Contains(l, "E-invoicing") {
				return l
			}
		}
		t.Fatalf("no header at %d", width)
		return ""
	}
	bar := glyphs.Filled(40)
	inOrder(t, line(90), "at risk", due, bar)
	had := []bool{true, true, true}
	for width := 90; width > 20; width-- {
		l := line(width)
		for i, fact := range []string{"at risk", due, bar} {
			if is := strings.Contains(l, fact); is && !had[i] || is && i > 0 && !had[i-1] {
				t.Fatalf("%q at %d: %q", fact, width, l)
			} else {
				had[i] = is
			}
		}
	}
	if had[0] || had[1] || had[2] {
		t.Errorf("never cut: %v", had)
	}
	r.Head.Type, r.Head.State = "completed", "Completed"
	if l := line(90); !strings.Contains(l, gTicketDone+" E-invoicing") || strings.Contains(l, "completed") || strings.Contains(l, bar) || strings.Contains(l, due) {
		t.Errorf("over: %q", l)
	}
	r.Head.Pinned = true
	if l := line(90); !strings.Contains(l, "completed") {
		t.Errorf("over, pinned: %q", l)
	}
}

// Its page, then what's said there
func TestProjectPane(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 200, 70)
	onHead(t, m, "E-invoicing")
	inOrder(t, screen(m), "Project", "Activity", "in progress · "+glyphs.Filled(40), "Alice Martin", "initiative Compliance", "due ", "Invoices sent through",
		"Milestones", "Receive invoices  "+glyphs.Filled(100), "Send invoices     "+glyphs.Filled(40), "Documents and links", "Choosing a platform", "Specs", "Tickets", "Triage", "Every invoice goes through a PDP")
	showTab(m, tabActivity)
	inOrder(t, screen(m), "at risk", "sandbox is down", "fixed this week", "archive the XML")

	// Not fetched, failing, then told
	delete(m.projects, "project:p1")
	s.replies["linear_project"] = "!no answer"
	press(m, "j", "k")
	if s.times("linear_project p1") == 0 {
		t.Fatalf("not fetched: %q", s.called)
	}
	wantIn(t, screen(m), "no answer")
	s.replies["linear_project"] = `{"project": {"name": "E-invoicing", "content": "Anew"}, "comments": []}`
	delete(m.projects, "project:p1")
	press(m, "j", "k")
	showTab(m, tabMain)
	wantIn(t, screen(m), "Anew")
}

// Kept on disk, and back as deck starts
func TestProjectKept(t *testing.T) {
	dir := t.TempDir()
	m, s := demoModel(t)
	m.keptDir = dir
	s.replies["linear_project"] = `{"project": {"name": "E-invoicing", "content": "Kept page"}, "comments": []}`
	delete(m.projects, "project:p1")
	onHead(t, m, "E-invoicing")
	m, _ = demoModel(t)
	clear(m.projects)
	m.loadKept(dir, map[string]bool{"project:p1": true})
	if d := m.projects["project:p1"]; d == nil || d.Project.Content != "Kept page" || d.at.IsZero() {
		t.Errorf("not kept: %+v", d)
	}
}

// News on a project I follow marks it, till looked at or told read
func TestProjectNews(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 180, 40)
	r := onHead(t, m, "E-invoicing")
	press(m, "j")
	says := func(at time.Time, others bool) {
		status := m.status
		status.Spaces = slices.Clone(status.Spaces)
		for i := range status.Spaces {
			if s := &status.Spaces[i]; s.Key == "project:p1" {
				s.Said, s.Others = at, others
			}
		}
		m.setRows(slices.Clone(m.rows), status, true)
		r = m.rows[slices.IndexFunc(m.rows, func(r *board.Row) bool { return r.Key == "project:p1" })]
	}
	says(m.now.Add(-time.Hour), false)
	m.seen[r.Key] = seenMark{m.now, rowActivity(r)}
	if m.unseen(r) {
		t.Fatal("unseen with nothing new")
	}
	says(m.now, false)
	if !m.unseen(r) {
		t.Fatal("news not marked")
	}
	wantIn(t, ansi.Strip(m.viewList(100)), gUnseen)
	says(m.now, true)
	if m.unseen(r) {
		t.Error("marked on one I don't follow")
	}
	says(m.now, false)
	m.move(slices.IndexFunc(m.visible, func(v *board.Row) bool { return v.Key == r.Key }))
	m.looking = ""
	press(m, " ")
	if m.unseen(r) {
		t.Error("space: still marked")
	}
}

func TestProjectEdits(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 180, 40)
	s.replies["linear_project_states"] = "ps1\tPlanned\tplanned\nps2\tIn Progress\tstarted\nps3\tCompleted\tcompleted\n"
	s.replies["linear_members"] = "u2\tBob Durand\t-\nu1\tTom Me\tyes\nu3\tAlice Martin\t-\nu9\tJeanClaude\tagent\n"
	s.replies["linear_project_labels"] = "pl1\tInfra\npl2\tClients\n"
	onHead(t, m, "E-invoicing")
	choose := func(key, label, want string) *board.Row {
		t.Helper()
		press(m, key)
		if m.picker == nil {
			t.Fatalf("%s: no picker, %q", key, m.note)
		}
		at := slices.IndexFunc(m.picker.Items, func(it ui.PickItem) bool { return it.Label == label })
		if at < 0 {
			t.Fatalf("%s: no %q in %+v", key, label, m.picker.Items)
		}
		m.picker.Sel = at
		if m.picker.Multi {
			press(m, "tab")
		}
		press(m, "enter")
		if got := s.lastOf("linear_save_project"); got != "linear_save_project p1 "+want {
			t.Errorf("%s: %q", key, got)
		}
		if got := s.last(s.reran); got != "linear-projects --project p1" {
			t.Errorf("%s: reran %q", key, got)
		}
		return m.selected()
	}
	if h := choose("s", "Completed", `{"status":"ps3"}`).Head; h.State != "Completed" || h.Type != "completed" {
		t.Errorf("status: %+v", h)
	}
	if h := choose("p", "Urgent", `{"priority":1}`).Head; h.Priority != 1 {
		t.Errorf("priority: %+v", h)
	}
	if h := choose("a", "Tom Me", `{"lead":"me"}`).Head; h.Lead != "me" {
		t.Errorf("lead: %+v", h)
	}
	if h := choose("a", "No one", `{"lead":null}`).Head; h.Lead != "" {
		t.Errorf("no lead: %+v", h)
	}
	press(m, "a")
	if slices.ContainsFunc(m.picker.Items, func(it ui.PickItem) bool { return it.Label == "JeanClaude" }) {
		t.Error("an agent to lead it")
	}
	press(m, "esc")
	press(m, "l")
	if m.picker == nil {
		t.Fatalf("l: %q", m.note)
	}
	typed(m, "Inf")
	press(m, "tab", "enter")
	if got := s.lastOf("linear_save_project"); got != `linear_save_project p1 {"addLabels":["pl1"]}` {
		t.Errorf("l: %q", got)
	}
	if d := m.projects["project:p1"]; d != nil && len(d.Project.Labels) > 0 && d.Project.Labels[0] != "Infra" {
		t.Errorf("labels: %q", d.Project.Labels)
	}
	n := len(s.called)
	onHead(t, m, "Invoicing")
	for _, k := range []string{"s", "p", "a", "l", "c", "v", "f", "i"} {
		if press(m, k); m.picker != nil || m.ask != nil || !strings.Contains(m.note, "team's board") {
			t.Errorf("%s on a team: %q", k, m.note)
		}
	}
	if len(s.called) != n {
		t.Errorf("called for a team: %q", s.called[n:])
	}
}

// v: its health, then the text; refused by Linear: the text back at v
func TestProjectUpdate(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 180, 40)
	onHead(t, m, "E-invoicing")
	press(m, "v")
	if m.picker == nil || picked(m) != "At risk" {
		t.Fatalf("not on its health: %q", m.note)
	}
	s.replies["linear_update_project"] = "!timed out"
	press(m, "up", "enter")
	if m.ask == nil || ansi.Strip(m.ask.lead) != "on track, status update on " {
		t.Fatalf("no text asked: %+v", m.ask)
	}
	typed(m, "Shipping")
	press(m, "enter")
	if s.lastOf("linear_update_project") != "linear_update_project p1 onTrack Shipping" || !strings.Contains(s.last(s.failed), "not posted") {
		t.Fatalf("called %q, failed %q", s.called, s.failed)
	}
	delete(s.replies, "linear_update_project")
	d := m.projects["project:p1"]
	d.static, d.at = false, m.now // the demo's: never fetched
	press(m, "v", "up", "enter")
	if m.ask == nil || m.ask.Input.Value() != "Shipping" {
		t.Fatalf("its text lost: %+v", m.ask)
	}
	press(m, "enter")
	if m.selected().Head.Health != "onTrack" || s.last(s.reran) != "linear-projects --project p1" || s.times("linear_project p1") == 0 {
		t.Errorf("%+v, reran %q, called %q", m.selected().Head, s.reran, s.called)
	}
}

func TestProjectComments(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 180, 60)
	onHead(t, m, "E-invoicing")
	d := m.projects["project:p1"]
	back := func() { m.projects["project:p1"] = d; d.at, d.err = m.now, "" }
	showTab(m, tabActivity)
	talkOnKey(t, m, "update:u1")
	press(m, "c")
	typed(m, "Noted")
	press(m, "enter")
	if s.times("linear_comment project:p1 Noted update:u1") == 0 {
		t.Errorf("on an update: %q", s.called)
	}
	back()
	press(m, "d")
	typed(m, "Hello")
	press(m, "enter")
	if s.times("linear_comment project:p1 Hello ") == 0 {
		t.Errorf("C: %q", s.called)
	}
	if s.last(s.reran) != "linear-projects --project p1" {
		t.Errorf("reran %q", s.reran)
	}
}

func TestDescribeProject(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 180, 40)
	onHead(t, m, "E-invoicing")
	d := m.projects["project:p1"]
	was := d.Project.Content
	var seen string
	neovimWrites(m, "E-invoicing\n\nAll anew.\n", &seen)
	press(m, "c")
	if !strings.HasPrefix(seen, "E-invoicing\n\n# Why") {
		t.Fatalf("neovim given %q, %q", seen, m.note)
	}
	if got := s.lastOf("linear_describe_project"); got != `linear_describe_project p1 {"content":"All anew."} `+was {
		t.Errorf("saved: %q", got)
	}
	if d.Project.Content != "All anew." {
		t.Error("not shown at once")
	}
}

// f and i: an agent told its page; then it's on its row
func TestProjectAgent(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 180, 40)
	r := onHead(t, m, "E-invoicing")
	press(m, "f")
	if len(s.ran) > 0 || !strings.Contains(m.note, "No main checkout") {
		t.Fatalf("no checkout: ran %q, said %q", s.ran, m.note)
	}
	dir := t.TempDir()
	r.Home = dir
	s.replies["git_fresh_default"] = "abc123"
	press(m, "f")
	got := s.last(s.ran)
	if !strings.HasPrefix(got, "AGENT_DIR="+dir+" AGENT_PR=project:p1 AGENT_CONTEXT=You work on the Linear project E-invoicing (") ||
		!strings.Contains(got, "AGENT_AT=abc123 agent-spawn Look into the Linear project E-invoicing") {
		t.Errorf("f: %q", got)
	}
	wantIn(t, got, "Every invoice goes through", "Milestone Send invoices: next, 40% done", "A status update by Alice Martin", "Choosing a platform (https://")
	if m.eggFor(r) != eggSpawning || m.shownTab() != tabAgent {
		t.Errorf("no egg on it: %v, tab %d", m.eggFor(r), m.shownTab())
	}

	status := m.status
	status.Spaces = slices.Clone(status.Spaces)
	for i := range status.Spaces {
		if status.Spaces[i].Key == r.Key {
			status.Spaces[i].Agent = &board.Row{Session: "s9", Agent: "running", Dir: dir}
		}
	}
	m.setRows(slices.Clone(m.rows), status, true)
	r = m.selected()
	if r.Key != "project:p1" || r.Session != "s9" || m.eggFor(r) != noEgg {
		t.Fatalf("up: %+v, egg %v", r, m.eggFor(r))
	}
	press(m, "f")
	if !strings.Contains(m.note, "An agent is on it already") {
		t.Errorf("one more: %q", m.note)
	}
	m.unspawned = map[string]string{"project/p1": "no room"}
	r.Agent, r.Session = "", ""
	if m.unspawnedWhy(r) != "no room" {
		t.Error("not started: not told")
	}
}

// My note on it: kept by its key, marked on its header
func TestProjectNote(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 180, 40)
	r := onHead(t, m, "E-invoicing")
	if noteKey(r) != "project:p1" {
		t.Fatalf("its note's: %q", noteKey(r))
	}
	m.notes["project:p1"] = "Ask about the archive"
	wantIn(t, ansi.Strip(m.viewList(100)), gAnnotation)
	wantIn(t, screen(m), "Ask about the archive")
}

func TestProgressMark(t *testing.T) {
	for pct, want := range map[int]rune{0: 0xF02D9, 1: 0xF0AC3, 40: 0xF0AC4, 50: 0xF0AC5, 80: 0xF0AC7, 99: 0xF0AC7, 100: 0xF0AC8} {
		if got := glyphs.Filled(pct); got != string(want) {
			t.Errorf("%d%%: %+q, want %U", pct, got, want)
		}
	}
}
