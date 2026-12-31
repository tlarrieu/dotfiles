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

func TestTicketTab(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	showTab(m, tabMain)
	view := screen(m)
	if !regexp.MustCompile(`triage · ` + gUrgent + ` +· ` + gAssignee + ` me · ` + gLabel + ` bug`).MatchString(screen(m)) {
		t.Errorf("not whose it is, with its state:\n%s", screen(m))
	}
	// Its age from its first date; not known (a cache from before it was
	// listed): nothing.
	if strings.Contains(view, "created ") {
		t.Errorf("an age not known, shown:\n%s", view)
	}
	m.selected().Ticket.Created = m.now.Add(-5 * 24 * time.Hour)
	if head := plainText(ticketTab(m.selected(), m.tickets["INV-31"], 120, m.now, "")); !strings.Contains(head, "created 5d ago, updated ") || regexp.MustCompile(`triage .*created`).MatchString(head) {
		t.Errorf("not how old it is:\n%s", head)
	}
	wantIn(t, view, "Ticket", "triage", "Invoicing", "due ", "in the current cycle",
		"blocked by INV-30", "Credit notes can't take a total below zero", "Money::RoundingError", "clamp the total",
		"News │ "+pickDigits[0].glyph)
	if strings.Contains(view, "Checks") || strings.Contains(view, "Agent") {
		t.Error("other tabs on a ticket with no agent")
	}
	if strings.Contains(view, "Carol") {
		t.Errorf("its comment on its Ticket tab:\n%s", view)
	}
	press(m, "ctrl+tab")
	if view := screen(m); !strings.Contains(view, "Carol") || !strings.Contains(view, "Two customers hit it") ||
		strings.Contains(view, "clamp the total") {
		t.Errorf("Activity tab:\n%s", view)
	}
	press(m, "ctrl+tab") // no agent: back on its Ticket tab
	if view := screen(m); !strings.Contains(view, "clamp the total") {
		t.Errorf("ctrl+tab again, not its Ticket tab:\n%s", view)
	}
	if !strings.Contains(view, gInbox+" Inbox") {
		t.Errorf("no Plan section:\n%s", view)
	}
	if pane := plainText(ticketTab(m.selected(), m.tickets["INV-31"], 70, m.now, "")); strings.Count(pane, "╭") != 1 ||
		strings.LastIndex(pane, "├") > strings.Index(pane, "Issuing a credit note") {
		t.Errorf("not its description in its card:\n%s", pane)
	}
	talk := plainText(ticketTalk(m.tickets["INV-31"], 70, m.now, "", time.Time{}))
	talk = talk[max(strings.Index(talk, "╭"), 0):] // its events before
	if rules := regexp.MustCompile(`├─+┤`).FindAllStringIndex(talk, -1); strings.Count(talk, "╭") != 1 || len(rules) != 3 ||
		strings.Index(talk, "╭") > strings.Index(talk, "Carol") || !(strings.Index(talk, "Carol") < rules[0][0] &&
		rules[0][0] < strings.Index(talk, "Two customers") && strings.Index(talk, "Two customers") < rules[1][0] &&
		rules[1][0] < strings.Index(talk, "Dave") && strings.Index(talk, "Dave") < rules[2][0] && rules[2][0] < strings.Index(talk, "Looking into it")) {
		t.Errorf("not its thread, a card:\n%s", talk)
	}
	// Its glyph spans two cells, so a space after it.
	pickKey(t, m, "linear:INV-12")
	if view := screen(m); !strings.Contains(view, gPullRequest+"  #4127 ") || !strings.Contains(view, "in review") {
		t.Errorf("INV-12:\n%s", view)
	}
	pane := plainText(ticketTab(m.selected(), m.tickets["INV-12"], 70, m.now, ""))
	if strings.Contains(pane, m.selected().Ticket.Title) {
		t.Errorf("its title in the card, whole atop the pane:\n%s", pane)
	}
	last := 0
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
	if view := screen(m); !strings.Contains(view, "timed out") || !strings.Contains(view, "project E-invoicing") {
		t.Errorf("INV-28:\n%s", view)
	}
}

// Its related tickets: a box under its pull requests, those blocking it first,
// each a link
func TestTicketRelations(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-12")
	r, d := m.selected(), m.tickets["INV-12"]
	rel := &d.Issue.Relations
	rel.Related = []relation{{"INV-3", "related", "Three " + strings.Repeat("long ", 30), "Done", "completed"}, {"INV-4", "duplicateOf", "Four", "Todo", "unstarted"}}
	rel.Blocks = []relation{{ID: "INV-5"}} // kept from before
	rel.BlockedBy = []relation{{"INV-6", "blockedBy", "Six", "In Review", "started"}}
	lines := ticketTab(r, d, 70, m.now, "")
	pane := plainText(lines)
	inOrder(t, pane, "#4127", "├──", gTicketReview+"  blocked by INV-6 Six", "    blocks INV-5 ", faces["TICKET_COMPLETED"].glyph+"  INV-3 Three long",
		faces["TICKET_UNSTARTED"].glyph+"  duplicate of INV-4 Four", "├──", "Totals round half up")
	for _, l := range lines {
		if w(l) != 70 {
			t.Errorf("%d wide: %q", w(l), l)
		}
	}
	for _, id := range []string{"INV-3", "INV-4", "INV-5", "INV-6"} {
		if !strings.Contains(strings.Join(lines, "\n"), "\x1b]8;;https://linear.app/acme/issue/"+id+"\x1b") {
			t.Errorf("%s: no link", id)
		}
	}
	rel.Related, rel.Blocks, rel.BlockedBy = nil, nil, nil
	if pane := plainText(ticketTab(r, d, 70, m.now, "")); strings.Count(pane, "├") != 2 {
		t.Errorf("none: a box still:\n%s", pane)
	}
}

// a ticket's details fetched as the pane opens on it, once; r fetches again,
// the shown ones staying meanwhile.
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
	view := screen(m)
	wantIn(t, view, "Fresh words", "blocks INV-50", "News │ "+pickDigits[0].glyph)
	press(m, "ctrl+tab")
	if view := screen(m); !strings.Contains(view, "Dave") || !strings.Contains(view, "on it?") {
		t.Errorf("no comment on its Activity tab:\n%s", view)
	}
	press(m, "ctrl+shift+tab")
	press(m, "j", "k")
	if n := s.times("linear_issue INV-31"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
	press(m, "r")
	if n := s.times("linear_issue INV-31"); n != 2 {
		t.Errorf("r: fetched %d times", n)
	}
	if !strings.Contains(s.last(s.reran), "linear-issues") {
		t.Errorf("r reran %q", s.reran)
	}
}

// With no agent on it: in my main clone, at origin's default branch fetched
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

// A ticket whose pull requests all merged: marked on its row, needing me (to
// mark it done)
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
	view := screen(m)
	if !strings.Contains(view, gMerged) {
		t.Errorf("not marked shipped:\n%s", view)
	}
}

// A draft drawn as on its own row, not as one open
func TestDraftGlyph(t *testing.T) {
	colorsOn(t, termenv.ANSI)
	for state, want := range map[string]string{"DRAFT": dim.Render(gDraft + " "), "OPEN": green.Render(gPullRequest + " ")} {
		if got := prGlyph(state); got != want {
			t.Errorf("%s: %q, want %q", state, got, want)
		}
	}
}

// Under a pull request (deploying, say): not marked, its row tells
func TestShippedTicketUnderPR(t *testing.T) {
	pr := &board.Row{Repo: "acme/api", Number: 4090}
	r := &board.Row{Ticket: &board.Ticket{PRs: map[string]string{"acme/api#4090": "MERGED"}, Landing: true}}
	if !strings.Contains(indicators(r, false, 0, "", false, false, "", plainly, 0), gMerged) {
		t.Error("on its own: not marked shipped")
	}
	r.Child, r.Parent = true, pr
	if strings.Contains(indicators(r, false, 0, "", false, false, "", plainly, 0), gMerged) {
		t.Error("under its pull request: marked shipped")
	}
}

// Fetching origin for a ticket's agent: other keys keep working meanwhile (not
// deck's one job at a time)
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

// The placeholder's first letter, under the cursor: muted as the rest, not in
// reverse video; a letter typed under it: plain
func TestPlaceholderCursorMuted(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	press(m, "i")
	var line string
	for _, l := range strings.Split(placeCursor(m.viewAsk(120, 40)), "\n") {
		if strings.Contains(ansi.Strip(l), gAgentSpawning) {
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

// Whose a ticket is, in the Ticket tab: someone else's, their (dimmed) face and
// name; no one's, gUnassigned
func TestTicketAssignee(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "g", "b", "z", "a") // Alice's: folded, as closed ones.
	for key, want := range map[string]string{"space:INV-33": gAssignee + " +Alice Martin", "space:INV-35": gUnassigned + " "} {
		pickKey(t, m, key)
		if view := screen(m); !regexp.MustCompile(`· ` + want).MatchString(view) {
			t.Errorf("%s: no %q in:\n%s", key, want, view)
		}
	}
}

// In their order, whatever waits on me. A Sentry issue has no Activity tab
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
	if got[0] != tabNews || got[1] != tabAgent || got[2] != tabMain {
		t.Errorf("ctrl+tab: tabs %v", got)
	}
	press(m, "ctrl+shift+tab")
	if m.shownTab() != tabAgent {
		t.Errorf("ctrl+shift+tab: tab %d", m.shownTab())
	}
	m.setTab(tabActivity)
	pickKey(t, m, "sentry:101")
	press(m, "ctrl+tab")
	if m.shownTab() != tabMain || !shown(m, "Issue") {
		t.Errorf("an issue on Activity: tab %d", m.shownTab())
	}
}

// Threads apart, each a card; a resolved one said so; a reply whose thread's
// start isn't fetched is a card of its own.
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
	talk := plainText(ticketTalk(d, 70, m.now, "", time.Time{}))
	cards := strings.Split(talk, "╭")[1:]
	if len(cards) != 3 || !strings.Contains(cards[0], "resolved") || !strings.Contains(cards[0], "reply to the first") ||
		strings.Contains(cards[1], "resolved") || !strings.Contains(cards[2], "not fetched") {
		t.Errorf("threads:\n%s", talk)
	}
}

func TestBarRow(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 200, 30)
	bottom := func() string { return ansi.Strip(m.viewBottom()) }
	for key, want := range map[string]string{"linear:INV-31": "INV-31", "pr:acme/api#4127": gRepo + " api", "sentry:101": "API-3F2"} {
		pickKey(t, m, key)
		if b := bottom(); !strings.HasPrefix(b, "  "+gModeNormal+"  "+sepRight+" "+want+" "+sepRight) || !strings.Contains(b, sepLeft+" "+gUpdated+" ") {
			t.Errorf("%s: %q", key, b)
		}
	}
	// At its right, the row's kind, as nvim's filetype.
	for key, want := range map[string]string{"pr:acme/api#4127": gGitHub + " github",
		"sentry:101": gLevel + " sentry", "agent:1": gAgents + " agent", "place:1": gWorktree + " checkout", "local:1": gLocal + " branch"} {
		pickKey(t, m, key)
		if b := bottom(); !strings.HasSuffix(b, sepLeft+" "+want+" ") || strings.Contains(b, "g? keys") {
			t.Errorf("%s, its kind: %q", key, b)
		}
	}
	tk := m.visible[pickKey(t, m, "linear:INV-31")].Ticket
	for _, c := range []struct{ typ, state, glyph string }{{"started", "In Review", gTicketReview}, {"started", "In Progress", gTicketStarted}, {"unstarted", "Todo", gTicketTodo}} {
		tk.Type, tk.State = c.typ, c.state
		if b := bottom(); !strings.HasSuffix(b, sepLeft+" "+c.glyph+" linear ") {
			t.Errorf("%s ticket: %q", c.state, b)
		}
	}
	m.shortNames = map[string]string{"api": "a"}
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
	r.Dir = "/home/ada/dev/api-agents/api-3"
	if b := bottom(); !strings.Contains(b, gRepo+" api "+sepThin+" "+gWorktree+" 3 "+sepThin+" "+gBranch+" tl/") {
		t.Errorf("its worktree's slot: %q", b)
	}
	r.Dir = "/home/ada/dev/api-review"
	if b := bottom(); strings.Contains(b, gWorktree) {
		t.Errorf("a slot for a checkout of no agent's: %q", b)
	}
	// Refreshing: how long ago, no blanks.
	status := func() string {
		b := bottom()
		return b[strings.LastIndex(b[:strings.LastIndex(b, sepLeft)], sepLeft):strings.LastIndex(b, sepLeft)]
	}
	for _, ago := range []time.Duration{0, 30 * time.Second, 5 * time.Minute, 42 * time.Minute, 3 * time.Hour} {
		m.loadedAt = m.now.Add(-ago)
		was := status()
		m.refreshing = true
		if now := status(); now != strings.Replace(was, gUpdated+" ", ansi.Strip(m.spin.View()), 1) {
			t.Errorf("%s ago, refreshing: %q, was %q", ago, now, was)
		}
		m.refreshing = false
	}
	m.say("Copied")
	if b := bottom(); !strings.Contains(b, sepRight+" Copied ") {
		t.Errorf("no note: %q", b)
	}
	// Narrow: the row's block goes first, then where the data stands.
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

// Unlike a pull request's, at its top: the latest first there
func TestTicketTalkFromEnd(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 20)
	pickKey(t, m, "linear:INV-31")
	d := m.tickets["INV-31"]
	for i := range 12 {
		c := ticketComment{ID: "x" + itoa(i), Body: "Comment number " + itoa(i), CreatedAt: m.now.Add(time.Duration(i-20) * time.Minute)}
		c.Author.Name = "Erin"
		d.Comments = append(d.Comments, c)
	}
	m.setTab(tabActivity)
	press(m, "tab")
	if v := screen(m); !strings.Contains(v, "Comment number 11") || strings.Contains(v, "Two customers") {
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
	if v := screen(m); !strings.Contains(v, "Two customers") || strings.Contains(v, "Comment number 11") {
		t.Errorf("gg, not at its top:\n%s", v)
	}
	press(m, "G")
	if m.scroll != 0 {
		t.Errorf("G: scroll %d", m.scroll)
	}
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabActivity)
	if !m.fromEnd() {
		t.Error("a pull request's, not from its end (its latest last too)")
	}
}

// A ticket's pull requests attached: links to them (a click opens them)
func TestTicketPRLinked(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 200, 40)
	pickKey(t, m, "linear:INV-12")
	showTab(m, tabMain)
	for _, s := range noteLinks(m.View()) {
		if s.url == "https://github.com/acme/api/pull/4127" {
			return
		}
	}
	t.Errorf("no link to it:\n%s", screen(m))
}

// Whatever the list's: one kept from before, sorted otherwise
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

// The tabs' line: at its right end the shown tab's other side, then g? keys,
// dimmed, the first to go without room; none in a peek.
func TestTabsKeysHint(t *testing.T) {
	m, _ := demoModel(t)
	for _, full := range []bool{false, true} {
		resize(m, 200, 30)
		m.detailFull = full
		for _, key := range []string{"pr:acme/api#4127", "linear:INV-31"} {
			pickKey(t, m, key)
			lines := strings.Split(m.View(), "\n")
			top := ansi.Strip(lines[0])
			if !strings.HasSuffix(top, " · g? keys ") || !strings.Contains(lines[0], dim.Render("g? keys")) || w(top) != 200 || strings.Contains(top, " deck") {
				t.Errorf("full %v, %s: %q", full, key, top)
			}
		}
	}
	side := ansi.Strip(m.sideHint())
	if !strings.Contains(side, "Activity") {
		t.Fatalf("on News: %q", side)
	}
	for _, c := range []struct {
		width int
		want  string
	}{{6 + w(side) + 9, "tabs  " + side + "· g? keys"}, {6 + w(side) + 8, "tabs" + strings.Repeat(" ", 10) + side}, {6 + w(side), "tabs  " + side}, {5 + w(side), "tabs"}} {
		if got := ansi.Strip(m.keysHint("tabs", c.width)); got != c.want {
			t.Errorf("%d wide: %q, want %q", c.width, got, c.want)
		}
	}
	showTab(m, tabMain)
	for width, want := range map[int]string{12: "tabs", 13: "tabs  g? keys"} {
		if got := ansi.Strip(m.keysHint("tabs", width)); got != want {
			t.Errorf("no other side, %d wide: %q", width, got)
		}
	}
	m.peekOn = m.selected()
	if got := m.keysHint("tabs", 80); got != "tabs" {
		t.Errorf("a peek's: %q", got)
	}
}

// Past staleAfter, yellow (not while refreshing); a failure, red
func TestBarStale(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	m, _ := demoModel(t)
	resize(m, 200, 30)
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

// A ticket's changes among its comments, by date: a line each, tied; a move
// and its way back, a description saved twice, relations in a row as one
func TestTicketEvents(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ago := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	d := &ticketDetail{fetched: fetched{static: true}, States: map[string]string{"In Review": "started", "Todo": "unstarted"}}
	d.Issue.CreatedBy, d.Issue.CreatedAt = "Ada", ago(301)
	d.Issue.Attachments = []struct{ Title, URL string }{{"Fix it", "https://github.com/acme/api/pull/7"}}
	said := ticketComment{ID: "c1", Body: "On it", CreatedAt: ago(200)}
	said.Author.Name = "Bea"
	d.Comments = []ticketComment{said}
	move := func(at int, from, to string) ticketEvent {
		return ticketEvent{"status_change", "Bea", ago(at), []string{"Moved from ", from, " to ", to, ""}, false}
	}
	d.History = []ticketEvent{
		{"description_update", "Ada", ago(300), []string{"Updated the description"}, false},
		{"description_update", "Ada", ago(299), []string{"Updated the description"}, false},
		{"relation_change", "Ada", ago(298), []string{"Added related issue ", "INV-3", ""}, false},
		{"relation_change", "Ada", ago(297), []string{"Added related issue ", "INV-4", ""}, false},
		{"relation_change", "Ada", ago(297), []string{"Added related issue ", "INV-5", ""}, false},
		{"relation_change", "Ada", ago(297), []string{"Marked it as blocked by ", "INV-2", ""}, false},
		move(190, "Todo", "In  Progress"), move(189, "In Progress", "Todo"),
		{"relation_change", "", ago(188), []string{"Blocking issue ", "INV-2", " was resolved"}, false},
		move(125, "Todo", "In Progress"), move(124, "In Progress", "Blocked"), move(123, "Blocked", "In Review"),
		{"label_change", "Bea", ago(62), []string{"Added label ", "TLS-1", ""}, false},
		{"attachment_added", "Bea", ago(61), []string{"Linked ", "Fix it", ""}, false},
		{"attachment_added", "Bea", ago(61), []string{"Linked ", "Notes", ""}, false},
		{"priority_change", "Bea", ago(60), []string{"Changed priority from ", "No priority", " to ", "High", ""}, false},
	}
	lines, stops := ticketTalkStops(d, map[string]string{"acme/api#7": "MERGED"}, "https://linear.app/acme/issue/INV-1/a-title", 80, now, "", time.Time{})
	v := plainText(lines)
	// Each glyph in line with the comments', the line after it
	first, on, last := func(g string) string { return "  " + g + "  " + gBulletTie + " " }, func(g string) string { return "\n  " + g + "  " + gBulletOn + " " },
		func(g string) string { return "\n  " + g + "  " + gBulletLast + " " }
	inOrder(t, v, first(gNew)+"Ada created it · 5h ago"+
		on(gChanges)+"Ada updated the description · 4h ago"+
		on(gEvents)+"Ada added related issues INV-3, INV-4, INV-5 · 4h ago"+
		last(gEvents)+"Ada marked it as blocked by INV-2 · 4h ago\n╭",
		"Bea commented", "On it", "╯\n"+first(gTicketTodo)+"Bea moved to In Progress, then back to Todo · 3h ago"+
			on(gEvents)+"Blocking issue INV-2 was resolved · 3h ago"+
			on(gTicketReview)+"Bea moved from Todo to In Review · 2h ago"+
			on(gLabel)+"Bea added label TLS-1 · 1h ago"+
			on(gMerged)+"Bea linked Fix it · 1h ago"+
			on(gPaperclip)+"Bea linked Notes · 1h ago"+
			last(gHigh)+"Bea changed priority from No priority to High · 1h ago")
	if n := len(lines); lines[n-1] != "" || lines[n-2] == "" {
		t.Errorf("not one blank line under the last event: %q", lines[n-2:])
	}
	d.History = nil // the comment last
	if boxed, _ := ticketTalkStops(d, nil, "", 80, now, "", time.Time{}); !strings.HasPrefix(ansi.Strip(boxed[len(boxed)-1]), "╰") {
		t.Errorf("a line under a box: %q", boxed[len(boxed)-1])
	}
	if len(stops) != 1 || stops[0].key != "c1" || !strings.HasPrefix(ansi.Strip(lines[stops[0].from-1]), "╭") {
		t.Errorf("stops: %+v\n%s", stops, v)
	}
	if v := strings.Join(lines, "\n"); !strings.Contains(v, "\x1b]8;;https://github.com/acme/api/pull/7\x1b") {
		t.Errorf("no link to the pull request:\n%s", v)
	} else {
		for id, want := range map[string]bool{"INV-2": true, "INV-3": true, "INV-4": true, "INV-5": true, "TLS-1": false} {
			if got := strings.Contains(v, "\x1b]8;;https://linear.app/acme/issue/"+id+"\x1b"); got != want {
				t.Errorf("%s linked: %v", id, got)
			}
		}
	}
	if got := issueLink("", "INV-3") + issueLink("https://evil.example/issue/INV-1", "INV-3"); got != "" {
		t.Errorf("off a page not Linear's: %q", got)
	}
}
