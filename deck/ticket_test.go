package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// The Ticket tab: its state and priority first, where it belongs, when
// due, what blocks it; then its title, its description. Its comments: on
// its Discussion tab (ctrl+tab), counted, each a card
func TestTicketTab(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	showTab(m, tabMain) // (landed on: its Discussion, a comment waiting on me)
	view := ansi.Strip(m.View())
	if !regexp.MustCompile(`triage · ` + gUrgent + ` +· ` + gAssignee + ` me · ` + gLabel + ` bug`).MatchString(ansi.Strip(m.View())) {
		t.Errorf("not whose it is, with its state:\n%s", ansi.Strip(m.View()))
	}
	// How old it is, first of its dates; not known (a cache
	// from before it was listed), nothing
	if strings.Contains(view, "created ") {
		t.Errorf("an age not known, shown:\n%s", view)
	}
	m.selected().Ticket.Created = m.now.Add(-5 * 24 * time.Hour)
	if head := ansi.Strip(strings.Join(ticketTab(m.selected(), m.tickets["INV-31"], 120, m.now, ""), "\n")); !strings.Contains(head, "created 5d ago, updated ") || regexp.MustCompile(`triage .*created`).MatchString(head) {
		t.Errorf("not how old it is:\n%s", head)
	}
	for _, want := range []string{"Ticket", "triage", "Invoicing", "due ", "in the current cycle",
		"blocked by INV-30", "Credit notes can't take a total below zero", "Money::RoundingError", "clamp the total",
		"Discussion │ " + pickDigits[1].glyph} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Checks") || strings.Contains(view, "Agent") {
		t.Error("other tabs on a ticket with no agent")
	}
	if strings.Contains(view, "Carol") {
		t.Errorf("its comment on its Ticket tab:\n%s", view)
	}
	press(m, "ctrl+tab")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Carol") || !strings.Contains(view, "Two customers hit it") ||
		strings.Contains(view, "clamp the total") {
		t.Errorf("Discussion tab:\n%s", view)
	}
	press(m, "ctrl+tab") // (no agent: back on its Ticket tab)
	if view := ansi.Strip(m.View()); !strings.Contains(view, "clamp the total") {
		t.Errorf("ctrl+tab again, not its Ticket tab:\n%s", view)
	}
	if !strings.Contains(view, gInbox+" Inbox") {
		t.Errorf("no Plan section:\n%s", view)
	}
	// Its description, last in its card, under a rule
	if pane := ansi.Strip(strings.Join(ticketTab(m.selected(), m.tickets["INV-31"], 70, m.now, ""), "\n")); strings.Count(pane, "╭") != 1 ||
		strings.LastIndex(pane, "├") > strings.Index(pane, "Issuing a credit note") {
		t.Errorf("not its description in its card:\n%s", pane)
	}
	// Its thread: a card, its reply under a rule, each head ruled off (as
	// a review thread's)
	talk := ansi.Strip(strings.Join(ticketTalk(m.tickets["INV-31"], 70, m.now, "", time.Time{}), "\n"))
	if rules := regexp.MustCompile(`├─+┤`).FindAllStringIndex(talk, -1); strings.Count(talk, "╭") != 1 || len(rules) != 3 ||
		strings.Index(talk, "╭") > strings.Index(talk, "Carol") || !(strings.Index(talk, "Carol") < rules[0][0] &&
		rules[0][0] < strings.Index(talk, "Two customers") && strings.Index(talk, "Two customers") < rules[1][0] &&
		rules[1][0] < strings.Index(talk, "Dave") && strings.Index(talk, "Dave") < rules[2][0] && rules[2][0] < strings.Index(talk, "Looking into it")) {
		t.Errorf("not its thread, a card:\n%s", talk)
	}
	// Its pull request attached, in its card under a rule (its
	// glyph over two cells, a space after); one failing to fetch: why
	pickKey(t, m, "linear:INV-12")
	if view := ansi.Strip(m.View()); !strings.Contains(view, gPullRequest+"  #4127 ") || !strings.Contains(view, "in review") {
		t.Errorf("INV-12:\n%s", view)
	}
	pane := ansi.Strip(strings.Join(ticketTab(m.selected(), m.tickets["INV-12"], 70, m.now, ""), "\n"))
	if strings.Contains(pane, m.selected().Ticket.Title) { // (pinned atop the pane, see paneHead)
		t.Errorf("its title in the card, whole atop the pane:\n%s", pane)
	}
	last := 0 // one card, each part under a rule: its facts, its pull requests, its description
	for _, part := range []string{"in review", "#4127", "Totals round half up"} {
		at := strings.Index(pane, part)
		if at < last || last > 0 && strings.Count(pane[last:at], "├") != 1 {
			t.Errorf("no %q under a rule:\n%s", part, pane)
		}
		last = at
	}
	if !strings.HasPrefix(pane, "╭") || strings.Count(pane, "╭") != 1 {
		t.Errorf("not one card:\n%s", pane)
	}
	pickKey(t, m, "linear:INV-28")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "timed out") || !strings.Contains(view, "project E-invoicing") {
		t.Errorf("INV-28:\n%s", view)
	}
}

// A ticket's details, fetched as the pane opens on it, once (r: again,
// still shown meanwhile)
func TestFetchTicket(t *testing.T) {
	m, s := demoModel(t)
	delete(m.tickets, "INV-31")
	s.replies["linear_issue"] = `{"issue":{"description":"Fresh **words**","attachments":[],"relations":{"blocks":[{"id":"INV-50"}]}},` +
		`"comments":[{"author":{"name":"Dave"},"body":"on it?","createdAt":"2026-12-04T10:00:00Z"}]}`
	pickKey(t, m, "linear:INV-31")
	press(m, "tab")
	if s.last(s.called) != "linear_issue INV-31" {
		t.Fatalf("called: %q", s.called)
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"Fresh words", "blocks INV-50", "Discussion │ " + pickDigits[0].glyph} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
	press(m, "ctrl+tab")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Dave") || !strings.Contains(view, "on it?") {
		t.Errorf("no comment on its Discussion tab:\n%s", view)
	}
	press(m, "ctrl+shift+tab")
	press(m, "j", "k")
	if n := strings.Count(strings.Join(s.called, "\n"), "linear_issue INV-31"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
	press(m, "r")
	if n := strings.Count(strings.Join(s.called, "\n"), "linear_issue INV-31"); n != 2 {
		t.Errorf("r: fetched %d times", n)
	}
	if !strings.Contains(s.last(s.reran), "linear-issues") {
		t.Errorf("r reran %q", s.reran)
	}
}

// On a ticket with no agent: o opens it, t tells; f starts an agent on
// it, s one on my prompt: in my main clone, at origin's default branch
// fetched, told about it, on its row (AGENT_PR)
func TestTicketKeys(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	url := "https://linear.app/acme/issue/inv-31"
	s.shown[url] = true
	press(m, "o")
	if s.last(s.focused) != url {
		t.Errorf("o: %q", s.focused)
	}
	press(m, "t")
	if len(s.ran) > 0 || !strings.Contains(m.note, "Nothing checked out") {
		t.Errorf("t: ran %q, said %q", s.ran, m.note)
	}
	press(m, "f")
	if len(s.ran) > 0 || !strings.Contains(m.note, "No main checkout") {
		t.Errorf("f, no checkout: ran %q, said %q", s.ran, m.note)
	}
	dir := t.TempDir()
	m.selected().Home = dir
	s.replies["git"] = "!not a repository"
	s.replies["git_fresh_default"] = "!could not fetch"
	press(m, "f")
	if len(s.ran) > 0 || !strings.Contains(s.last(s.failed), "could not fetch origin") || m.eggFor(m.selected()) == eggSpawning {
		t.Errorf("f, offline: ran %q, said %q, egg %v", s.ran, s.last(s.failed), m.eggFor(m.selected()))
	}
	s.replies["git_fresh_default"] = "abc123"
	press(m, "f")
	env := "AGENT_DIR=" + dir + " AGENT_PR=linear:INV-31 AGENT_CONTEXT=You work on the Linear ticket INV-31 (" + url + ")"
	got := s.last(s.ran)
	if !strings.HasPrefix(got, env) || !strings.Contains(got, "clamp the total") || !strings.Contains(got, "A comment by Carol") ||
		!strings.Contains(got, "AGENT_AT=abc123 agent-spawn Start the Linear ticket INV-31") {
		t.Errorf("f: %q", got)
	}
	if !strings.Contains(s.last(s.called), "git_fresh_default "+dir) {
		t.Errorf("not fetched: %q", s.called)
	}
	// Its prompt told as what it stands for (its card, its transcript's turn)
	if told := s.lastOf("agent_prompt_told"); !strings.HasPrefix(told, "agent_prompt_told Start the Linear ticket INV-31") ||
		!strings.HasSuffix(told, " deck: start INV-31") || m.spawnPrompt(m.selected()) != "deck: start INV-31" {
		t.Errorf("not told: %q, its card %q", told, m.spawnPrompt(m.selected()))
	}
	press(m, "i")
	if m.ask == nil {
		t.Fatal("s: no prompt asked")
	}
	typed(m, "plan it")
	press(m, "enter")
	if got := s.last(s.ran); !strings.HasPrefix(got, env) || !strings.HasSuffix(got, "AGENT_AT=abc123 agent-spawn plan it") {
		t.Errorf("s: %q", got)
	}
}

// A ticket whose pull requests all merged: marked on its row, needing me
// (to mark it done)
func TestShippedTicket(t *testing.T) {
	m, _ := demoModel(t)
	r := m.rows[0]
	for _, x := range m.rows {
		if x.Key == "linear:INV-28" {
			r = x
		}
	}
	r.Ticket.PRs = map[string]string{"acme/api#4090": "MERGED"}
	pickKey(t, m, "linear:INV-28")
	view := ansi.Strip(m.View())
	if !strings.Contains(view, gMerged) {
		t.Errorf("not marked shipped:\n%s", view)
	}
}

// Under a pull request (deploying, say): not marked, its row tells
func TestShippedTicketUnderPR(t *testing.T) {
	pr := &board.Row{Repo: "acme/api", Number: 4090}
	r := &board.Row{Ticket: &board.Ticket{PRs: map[string]string{"acme/api#4090": "MERGED"}, Landing: true}}
	if !strings.Contains(indicators(r, false, 0, false, false, false, 0), gMerged) {
		t.Error("on its own: not marked shipped")
	}
	r.Child, r.Parent = true, pr
	if strings.Contains(indicators(r, false, 0, false, false, false, 0), gMerged) {
		t.Error("under its pull request: marked shipped")
	}
}

// Fetching origin for a ticket's agent: other keys keep working meanwhile
// (not deck's one job at a time)
func TestTicketSpawnNotBlocking(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	m.selected().Home = t.TempDir()
	s.replies["git"] = "!not a repository"
	s.replies["git_fresh_default"] = "abc123"
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")}) // its fetch not run yet
	if len(m.syncing) != 0 || cmd == nil {
		t.Fatalf("syncing %v", m.syncing)
	}
	pickKey(t, m, "agent:1")
	press(m, "T")
	if m.confirm == nil {
		t.Error("blocked")
	}
	press(m, "esc")
	drain(m, cmd)
	if !strings.Contains(s.last(s.ran), "AGENT_AT=abc123 agent-spawn Start the Linear ticket INV-31") {
		t.Errorf("not spawned: %q", s.ran)
	}
}

// The placeholder's first letter, under the cursor: muted as the rest,
// not in reverse video; a letter typed under it: plain
func TestPlaceholderCursorMuted(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(was)
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	var line string // (its input's: in its card)
	for _, l := range strings.Split(placeCursor(m.viewAsk(120, 40)), "\n") {
		if strings.Contains(ansi.Strip(l), gAgents) { // (a new agent's: the agents' glyph, see openAgentAsk)
			line = l
		}
	}
	if strings.Contains(line, "\x1b[7") || !strings.Contains(line, "\x1b[2ma") {
		t.Errorf("placeholder: %q", line)
	}
	if got := unreverse("x\x1b[7m"); got != "x" {
		t.Errorf("unreverse plain: %q", got)
	}
	if got := unreverse("him"); got != "him" {
		t.Errorf("unreverse text: %q", got)
	}
}

// Whose a ticket is, in the Ticket tab: someone else's, their (dimmed)
// face and name; no one's, gUnassigned
func TestTicketAssignee(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "b", "z", "a") // (Alice's: folded, as closed ones, see list)
	for key, want := range map[string]string{"space:INV-33": gAssignee + " +Alice Martin", "space:INV-35": gUnassigned + " "} {
		pickKey(t, m, key)
		if view := ansi.Strip(m.View()); !regexp.MustCompile(`· ` + want).MatchString(view) {
			t.Errorf("%s: no %q in:\n%s", key, want, view)
		}
	}
}

// ctrl+tab on a ticket with an agent: from its Ticket tab, its Discussion,
// its Agent tab, back, in their order whatever waits on me (see tabOrder);
// a Sentry issue:
// no Discussion tab, its Issue tab shown for it
func TestTicketTabsCycle(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	m.selected().Session = "9"
	press(m, "tab")
	m.setTab(tabMain)
	var got []int
	for range 3 {
		press(m, "ctrl+tab")
		got = append(got, m.shownTab())
	}
	if got[0] != tabDiscussion || got[1] != tabAgent || got[2] != tabMain {
		t.Errorf("ctrl+tab: tabs %v", got)
	}
	press(m, "ctrl+shift+tab")
	if m.shownTab() != tabAgent {
		t.Errorf("ctrl+shift+tab: tab %d", m.shownTab())
	}
	m.setTab(tabDiscussion)
	pickKey(t, m, "sentry:101")
	press(m, "ctrl+tab") // (landed on its Agent tab, its agent done)
	if m.shownTab() != tabMain || !strings.Contains(ansi.Strip(m.View()), "Issue") {
		t.Errorf("an issue on Discussion: tab %d", m.shownTab())
	}
}

// Threads apart, each a card; a resolved one said so; a reply its
// thread's start not fetched: a card of its own
func TestTicketThreads(t *testing.T) {
	m, _ := demoModel(t)
	d := &ticketDetail{fetched: fetched{static: true}}
	at := m.now.Add(-time.Hour)
	add := func(id, parent, body string, resolved bool) {
		c := ticketComment{ID: id, ParentID: parent, Body: body, CreatedAt: at}
		c.Author.Name = "Eve"
		if resolved {
			c.ResolvedAt = &at
		}
		d.Comments = append(d.Comments, c)
	}
	add("a", "", "first thread", true)
	add("b", "", "second thread", false)
	add("c", "a", "reply to the first", false)
	add("d", "gone", "reply to one not fetched", false)
	talk := ansi.Strip(strings.Join(ticketTalk(d, 70, m.now, "", time.Time{}), "\n"))
	cards := strings.Split(talk, "╭")[1:]
	if len(cards) != 3 || !strings.Contains(cards[0], "resolved") || !strings.Contains(cards[0], "reply to the first") ||
		strings.Contains(cards[1], "resolved") || !strings.Contains(cards[2], "not fetched") {
		t.Errorf("threads:\n%s", talk)
	}
}

// The bottom line: its mode's block, then the selected row's (its
// repository, its branch; a ticket's id, a Sentry issue's), a slant after
// each; a note in the strip after them; at its right, where the data
// stands, then what shows (its kind)
func TestBarRow(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	bottom := func() string { return ansi.Strip(m.viewBottom()) }
	for key, want := range map[string]string{"linear:INV-31": "INV-31", "pr:acme/api#4127": gRepo + " api", "sentry:101": "API-3F2"} {
		pickKey(t, m, key)
		if b := bottom(); !strings.HasPrefix(b, "  "+gModeNormal+"  "+sepRight+" "+want+" "+sepRight) || !strings.Contains(b, sepLeft+" "+gUpdated+" ") {
			t.Errorf("%s: %q", key, b)
		}
	}
	// At its right, the row's kind, as nvim's filetype
	for key, want := range map[string]string{"pr:acme/api#4127": gGitHub + " github",
		"sentry:101": gLevel + " sentry", "agent:1": gAgents + " agent", "place:1": gWorktree + " checkout", "local:1": gLocal + " branch"} {
		pickKey(t, m, key)
		if b := bottom(); !strings.HasSuffix(b, sepLeft+" "+want+" ") || strings.Contains(b, "g? keys") {
			t.Errorf("%s, its kind: %q", key, b)
		}
	}
	// A ticket's: its status's glyph
	tk := m.visible[pickKey(t, m, "linear:INV-31")].Ticket
	for _, c := range []struct{ typ, state, glyph string }{{"started", "In Review", gTicketReview}, {"started", "In Progress", gTicketStarted}, {"unstarted", "Todo", gTicketTodo}} {
		tk.Type, tk.State = c.typ, c.state
		if b := bottom(); !strings.HasSuffix(b, sepLeft+" "+c.glyph+" linear ") {
			t.Errorf("%s ticket: %q", c.state, b)
		}
	}
	m.shortNames = map[string]string{"api": "a"} // (its short name, agents.projects')
	pickKey(t, m, "pr:acme/api#4127")
	if b := bottom(); !strings.Contains(b, sepRight+" "+gRepo+" a "+sepRight) {
		t.Errorf("not its short name: %q", b)
	}
	m.shortNames = nil
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	r.Branch = "tl/" + strings.Repeat("x", 50)
	if b := bottom(); !strings.Contains(b, gRepo+" api "+sepThin+" "+gBranch+" tl/"+strings.Repeat("x", 9)+"… "+sepRight) {
		t.Errorf("its branch, cut: %q", b)
	}
	r.Dir = "/home/ada/dev/api-agents/api-3" // (an agent worktree's: its slot between them)
	if b := bottom(); !strings.Contains(b, gRepo+" api "+sepThin+" "+gWorktree+" 3 "+sepThin+" "+gBranch+" tl/") {
		t.Errorf("its worktree's slot: %q", b)
	}
	r.Dir = "/home/ada/dev/api-review"
	if b := bottom(); strings.Contains(b, gWorktree) {
		t.Errorf("a slot for a checkout of no agent's: %q", b)
	}
	// Refreshing: its block as wide as it was, how long ago (no blanks)
	status := func() string {
		b := bottom()
		return b[strings.LastIndex(b[:strings.LastIndex(b, sepLeft)], sepLeft):strings.LastIndex(b, sepLeft)]
	}
	for _, ago := range []time.Duration{0, 30 * time.Second, 5 * time.Minute, 42 * time.Minute, 3 * time.Hour} {
		m.loadedAt = m.now.Add(-ago)
		was := status()
		m.refreshing = true
		if now := status(); w(now) != w(was) || strings.Contains(strings.TrimSpace(now[len(sepLeft):]), " ") {
			t.Errorf("%s ago, refreshing: %q, was %q", ago, now, was)
		}
		m.refreshing = false
	}
	m.say("Copied")
	if b := bottom(); !strings.Contains(b, sepRight+" Copied ") {
		t.Errorf("no note: %q", b)
	}
	// Narrow: the row's block first gone, then where the data stands
	m.width = 40
	if b := bottom(); strings.Contains(b, "api") || w(m.viewBottom()) > 40 {
		t.Errorf("narrow: %q", b)
	}
}

// A ticket's dates warmed by their age: over a week yellow, over two red
func TestAgeStyle(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	for _, c := range []struct {
		ago  time.Duration
		want lipgloss.Style
	}{{6 * day, plain()}, {8 * day, yellow}, {15 * day, red}} {
		if got := ageStyle(now.Add(-c.ago), now).GetForeground(); got != c.want.GetForeground() {
			t.Errorf("%v ago: %v, want %v", c.ago, got, c.want.GetForeground())
		}
	}
	if yellow.GetForeground() == red.GetForeground() || yellow.GetForeground() == plain().GetForeground() {
		t.Fatal("the colors told apart by nothing")
	}
}

// A ticket's Discussion tab, as the Agent tab: at its end, its latest
// comment in view; k up from it, j back down, gg its top, G its end. A
// pull request's: from its top (the latest first there)
func TestTicketTalkFromEnd(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 20})
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	for i := range 12 {
		c := ticketComment{ID: "x" + itoa(i), Body: "Comment number " + itoa(i), CreatedAt: m.now.Add(time.Duration(i-20) * time.Minute)}
		c.Author.Name = "Erin"
		d.Comments = append(d.Comments, c)
	}
	m.setTab(tabDiscussion)
	press(m, "tab")
	view := func() string { return ansi.Strip(m.View()) }
	if v := view(); !strings.Contains(v, "Comment number 11") || strings.Contains(v, "Two customers") {
		t.Fatalf("not at its end:\n%s", v)
	}
	press(m, "k", "k")
	if m.scroll != 2 {
		t.Errorf("k, k: scroll %d", m.scroll)
	}
	press(m, "j")
	if m.scroll != 1 {
		t.Errorf("j: scroll %d", m.scroll)
	}
	press(m, "g", "g")
	if v := view(); !strings.Contains(v, "Two customers") || strings.Contains(v, "Comment number 11") {
		t.Errorf("gg, not at its top:\n%s", v)
	}
	press(m, "G")
	if m.scroll != 0 {
		t.Errorf("G: scroll %d", m.scroll)
	}
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabDiscussion)
	if !m.fromEnd() {
		t.Error("a pull request's, not from its end (its latest last too)")
	}
}

// A ticket's pull requests attached: links to them (a click opens them)
func TestTicketPRLinked(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	pickKey(t, m, "linear:INV-12")
	showTab(m, tabMain) // (its Ticket tab)
	for _, s := range noteLinks(m.View()) {
		if s.url == "https://github.com/acme/api/pull/4127" {
			return
		}
	}
	t.Errorf("no link to it:\n%s", ansi.Strip(m.View()))
}

// A team's statuses in Linear's order whatever the list's (one kept from
// before, sorted otherwise): by type, then in progress, on hold, in
// review, validation
func TestStatesOrdered(t *testing.T) {
	m, _ := demoModel(t)
	r := m.visible[pickKey(t, m, "linear:INV-31")]
	m.openStates(r, []string{"s5\tDone\tcompleted", "s3\tSupport validation\tstarted", "s1\tIn Progress\tstarted",
		"s2\tOn Hold\tstarted", "s4\tIn Review\tstarted", "s0\tTodo\tunstarted"})
	var got []string
	for _, it := range m.picker.items {
		got = append(got, it.label)
	}
	if want := "Todo,In Progress,On Hold,In Review,Support validation,Done"; strings.Join(got, ",") != want {
		t.Errorf("%s, want %s", strings.Join(got, ","), want)
	}
}

// The tabs' line: g? keys at its right end, over the cards' edge, dimmed; no
// room for it, or in a peek: none
func TestTabsKeysHint(t *testing.T) {
	m, _ := demoModel(t)
	for _, full := range []bool{false, true} {
		m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
		m.detailFull = full
		for _, key := range []string{"pr:acme/api#4127", "linear:INV-31"} {
			pickKey(t, m, key)
			lines := strings.Split(m.View(), "\n")
			top := ansi.Strip(lines[0])
			if !strings.HasSuffix(top, "  g? keys ") || !strings.Contains(lines[0], dim.Render("g? keys")) || w(top) != 200 || strings.Contains(top, " deck") {
				t.Errorf("full %v, %s: %q", full, key, top)
			}
		}
	}
	if got := m.keysHint("tabs", 11); got != "tabs" {
		t.Errorf("no room: %q", got)
	}
	if got := ansi.Strip(m.keysHint("tabs", 13)); got != "tabs  g? keys" {
		t.Errorf("just room: %q", got)
	}
	m.peekOn = m.selected()
	if got := m.keysHint("tabs", 80); got != "tabs" {
		t.Errorf("a peek's: %q", got)
	}
}

// Where the data stands: how long ago, no "ago"; past staleAfter, its
// block yellow (not while refreshing); a failure told: red, on the strip
func TestBarStale(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	block := func(bg string) string {
		text, _ := m.barStatus()
		return barStyle(barTones.ink, bg).Render(" " + text + " ")
	}
	m.loadedAt = m.now.Add(-3 * time.Minute)
	if text, _ := m.barStatus(); text != gUpdated+" 3m" {
		t.Errorf("fresh: %q", text)
	}
	if b := m.viewBottom(); strings.Contains(b, block(barTones.stale)) {
		t.Errorf("3m, yellow: %q", b)
	}
	m.loadedAt = m.now.Add(-6 * time.Minute)
	if b := m.viewBottom(); !strings.Contains(b, block(barTones.stale)) {
		t.Errorf("6m, not yellow: %q", b)
	}
	m.refreshing = true
	if b := m.viewBottom(); strings.Contains(b, block(barTones.stale)) {
		t.Errorf("refreshing, yellow: %q", b)
	}
	m.refreshing = false
	m.status.Failed, m.failUntil = "GitHub", m.now.Add(failShown)
	text, _ := m.barStatus()
	if b := m.viewBottom(); !strings.Contains(b, barStyle(barTones.fail, "").Render(text)) {
		t.Errorf("failed, not red: %q", b)
	}
}
