package main

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/charmbracelet/x/ansi"
)

// The Ticket tab: its state and priority first, where it belongs, when
// due, what blocks it; then its title, its description, its comments
func TestTicketTab(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	press(m, "tab")
	view := ansi.Strip(m.View())
	if !regexp.MustCompile(`triage · ` + gUrgent + ` +· ` + gAssignee + ` +· ` + gLabel + ` bug`).MatchString(ansi.Strip(m.View())) {
		t.Errorf("not whose it is, with its state:\n%s", ansi.Strip(m.View()))
	}
	for _, want := range []string{"Ticket", "triage", "Invoicing", "due ", "in the current cycle",
		"blocked by INV-30", "Credit notes can't take a total below zero", "Money::RoundingError", "clamp the total",
		"Carol", "Two customers hit it"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Checks") || strings.Contains(view, "Agent") {
		t.Error("other tabs on a ticket with no agent")
	}
	if !strings.Contains(view, gInbox+" Inbox") {
		t.Errorf("no Plan section:\n%s", view)
	}
	// Its description, last in its card, under a rule; its comment, a card
	if pane := ansi.Strip(strings.Join(ticketTab(m.selected(), m.tickets["INV-31"], 70, m.now, ""), "\n")); strings.Count(pane, "╭") != 2 ||
		strings.LastIndex(pane, "├") > strings.Index(pane, "Issuing a credit note") ||
		strings.Index(pane, "clamp the total") > strings.LastIndex(pane, "╭") || strings.LastIndex(pane, "╭") > strings.Index(pane, "Carol") {
		t.Errorf("not its description in its card, then its comment's:\n%s", pane)
	}
	// Its pull request attached, in its card under a rule (its
	// glyph over two cells, a space after); one failing to fetch: why
	pickKey(t, m, "linear:INV-12")
	if view := ansi.Strip(m.View()); !strings.Contains(view, gPullRequest+"  #4127 ") || !strings.Contains(view, "in review") {
		t.Errorf("INV-12:\n%s", view)
	}
	pane := ansi.Strip(strings.Join(ticketTab(m.selected(), m.tickets["INV-12"], 70, m.now, ""), "\n"))
	last := 0 // one card, each part under a rule: its title, its facts, its pull requests, its description
	for _, part := range []string{m.selected().Ticket.Title, "in review", "#4127", "Totals round half up"} {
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
	for _, want := range []string{"Fresh words", "blocks INV-50", "Dave", "on it?"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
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

// On a ticket with no agent: o opens it, enter tells; f starts an agent on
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
	press(m, "enter")
	if len(s.ran) > 0 || !strings.Contains(m.note, "No agent on it") {
		t.Errorf("enter: ran %q, said %q", s.ran, m.note)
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
	if len(s.ran) > 0 || !strings.Contains(m.note, "could not fetch origin") || m.eggFor(m.selected()) == eggSpawning {
		t.Errorf("f, offline: ran %q, said %q, egg %v", s.ran, m.note, m.eggFor(m.selected()))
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
	press(m, "s")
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
	press(m, "tab")
	view := ansi.Strip(m.View())
	if !strings.Contains(view, gMerged) {
		t.Errorf("not marked shipped:\n%s", view)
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
	press(m, "enter")
	if s.last(s.ran) != "agent-jump 1" {
		t.Errorf("blocked: ran %q", s.ran)
	}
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
	press(m, "s")
	line := strings.Split(placeCursor(m.viewAsk(120)), "\n")[3]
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
	press(m, "p")
	for key, want := range map[string]string{"space:INV-33": gAssignee + " +Alice Martin", "space:INV-35": gUnassigned + " "} {
		pickKey(t, m, key)
		m.detailOpen = true
		if view := ansi.Strip(m.View()); !regexp.MustCompile(`· ` + want).MatchString(view) {
			t.Errorf("%s: no %q in:\n%s", key, want, view)
		}
	}
}
