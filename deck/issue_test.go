package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The Issue tab: its exception first (its full name), then a card (its
// level, substatus, priority's glyph, whose face; how often, where), its
// message, then where it was raised first (its file, plain, its code
// around its line), the frames leading there, its causes
func TestIssueTab(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "API-3F2")
	showTab(m, tabMain)
	view := ansi.Strip(m.View())
	for _, want := range []string{"Issue", "regressed", "RoundingError", "cannot round a negative total",
		"app/models/money.rb:31", "in round", "app/models/invoice.rb:58", "Caused by ArgumentError: negative amount",
		"42 events today, 310 in all, 7 users", "production, release 9f3c2a1, unhandled"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Checks") {
		t.Error("a pull request's tabs on an issue")
	}
	// One card, each part under a rule: the exception, its facts, its
	// message, its frames, its cause
	pane := ansi.Strip(strings.Join(issueTab(m.selected(), m.issues[m.selected().Issue.ID], 70, m.now, ""), "\n"))
	last := 0
	for _, part := range []string{"Money::RoundingError", "regressed", "cannot round", "app/models/money.rb:31", "Caused by"} {
		at := strings.Index(pane, part)
		if at < last || last > 0 && !strings.Contains(pane[last:at], "├") {
			t.Errorf("no %q under a rule:\n%s", part, pane)
		}
		last = at
	}
	if !regexp.MustCompile(`regressed · \S+ +· `+gAssignee+` `).MatchString(view) || strings.Count(pane, "╭") != 1 ||
		!strings.HasPrefix(pane, "╭") {
		t.Errorf("not one card:\n%s", pane)
	}
	if !strings.Contains(pane, "▌ 31   raise RoundingError") || !strings.Contains(pane, "  28 def round") ||
		strings.Index(pane, "28 def round") > strings.Index(pane, "app/models/invoice.rb:58") {
		t.Errorf("not the code where it was raised, numbered, its line marked, before its callers:\n%s", pane)
	}
	// Its event, failing: the issue's own file, then why
	pick(t, m, "API-2Z1")
	view = ansi.Strip(m.View())
	for _, want := range []string{"app/jobs/payouts_job.rb", "in perform", "timed out", gReviewTeam + " payments"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
}

// An issue's event, fetched as the pane opens on it, once (r: again)
func TestFetchIssue(t *testing.T) {
	m, s := demoModel(t)
	delete(m.issues, "101")
	s.replies["sentry_issue_event"] = `{"date":"2026-12-04T11:24:28Z","tags":{"release":"155dd90dc9","environment":"production"},` +
		`"exceptions":[{"type":"Money::RoundingError","value":"cannot round","frames":[{"file":"app/models/money.rb","line":7,"function":"round",` +
		`"context":[{"line":6,"code":"\t\tdef round\n"},{"line":7,"code":"\t\t\traise RoundingError\n"}]}]}]}`
	pick(t, m, "API-3F2")
	showTab(m, tabMain)
	if s.last(s.called) != "sentry_issue_event 101" {
		t.Fatalf("called: %q", s.called)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "app/models/money.rb:7") || !strings.Contains(view, "▌ 7   raise RoundingError") || !strings.Contains(view, "release 155dd90") {
		t.Errorf("event not shown:\n%s", view)
	}
	press(m, "j", "k")
	if n := strings.Count(strings.Join(s.called, "\n"), "sentry_issue_event 101"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
	showTab(m, tabMain) // (back on it: landed on its Agent tab, its agent done)
	press(m, "r")
	if n := strings.Count(strings.Join(s.called, "\n"), "sentry_issue_event 101"); n != 2 {
		t.Errorf("r: fetched %d times", n)
	}
	if !strings.Contains(s.last(s.reran), "sentry-issues") {
		t.Errorf("r reran %q", s.reran)
	}
}

// On an issue with no agent: o opens its page, t tells; f starts an
// agent investigating it, s one on my prompt: in its project's clone, at
// origin's default branch fetched, told about it, on its row (AGENT_PR)
func TestIssueKeys(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "API-3D9")
	s.shown["https://acme.sentry.io/issues/102/"] = true // a window on it: focused
	press(m, "o")
	if s.last(s.focused) != "https://acme.sentry.io/issues/102/" {
		t.Errorf("o: %q", s.focused)
	}
	press(m, "t")
	if len(s.ran) > 0 || !strings.Contains(m.note, "Nothing checked out") {
		t.Errorf("t: ran %q, said %q", s.ran, m.note)
	}
	press(m, "f")
	if len(s.ran) > 0 || !strings.Contains(m.note, "No clone of api") {
		t.Errorf("f, no clone: ran %q, said %q", s.ran, m.note)
	}
	dir := t.TempDir()
	m.selected().Home = dir
	s.replies["git"] = "!not a repository"
	s.replies["git_fresh_default"] = "abc123" // from origin's default branch, fetched
	press(m, "f")
	env := "AGENT_DIR=" + dir + " AGENT_PR=sentry:102 AGENT_CONTEXT=You work on the Sentry issue API-3D9 " +
		"(https://acme.sentry.io/issues/102/), of the api project: Faraday::TimeoutError: Net::ReadTimeout"
	got := s.last(s.ran)
	if !strings.HasPrefix(got, env) || !strings.Contains(got, "It is raised in app/services/rates.rb (fetch).") ||
		!strings.Contains(got, " AGENT_AT=abc123 agent-spawn Investigate the Sentry issue API-3D9 (https://acme.sentry.io/issues/102/): "+
			"TimeoutError: Net::ReadTimeout with #<TCPSocket:(closed)>, raised in app/services/rates.rb (Sidekiq/ExchangeRatesJob).") {
		t.Errorf("f: %q", got)
	}
	if !strings.Contains(got, "Pull requests linking it (in their description): acme/api#4120.") ||
		!strings.Contains(got, `write "Fixes API-3D9"`) {
		t.Errorf("f: no link told: %q", got)
	}
	if r := m.selected(); !r.Child || r.Parent.Label() != "#4120" {
		t.Errorf("not under #4120: %+v", r)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, gLinkLast) {
		t.Errorf("no mark:\n%s", view)
	}
	if m.eggFor(m.selected()) != eggSpawning {
		t.Error("no egg on its way")
	}
	press(m, "i")
	if m.ask == nil {
		t.Fatal("s: no prompt asked")
	}
	typed(m, "why now?")
	press(m, "enter")
	if got := s.last(s.ran); !strings.HasPrefix(got, env) || !strings.HasSuffix(got, " agent-spawn why now?") {
		t.Errorf("s: %q", got)
	}
}

// An issue with its agent: T takes it over, f says so; its pane shows
// its Agent tab, and its Issue tab
func TestIssueAgent(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "API-3F2")
	press(m, "T") // (in a terminal: taken over, once confirmed)
	if m.confirm == nil || m.confirm.yes != "Take it over" {
		t.Fatalf("T: %+v", m.confirm)
	}
	press(m, "y")
	if s.last(s.called) != "agent_adopt 3" {
		t.Errorf("T: %q", s.called)
	}
	press(m, "f")
	if len(s.ran) != 0 || !strings.Contains(m.note, "already") {
		t.Errorf("f: ran %q, said %q", s.ran, m.note)
	}
	showTab(m, tabAgent)
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Agent") || !strings.Contains(view, "Investigate the Sentry issue API-3F2") {
		t.Errorf("no Agent tab:\n%s", view)
	}
	press(m, "ctrl+tab")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "app/models/money.rb:31") {
		t.Errorf("l: no Issue tab:\n%s", view)
	}
	press(m, "ctrl+tab")
	if m.shownTab() != tabAgent {
		t.Errorf("l again: tab %d", m.shownTab())
	}
}

// Its Agent tab shown: its event not fetched (only once its Issue tab
// shows), as a pull request's details
func TestIssueAgentTabNoFetch(t *testing.T) {
	m, s := demoModel(t)
	delete(m.issues, "101")
	s.replies["sentry_issue_event"] = `{"tags":{},"exceptions":[]}`
	pick(t, m, "API-3F2")
	showTab(m, tabAgent)
	if strings.Contains(strings.Join(s.called, "\n"), "sentry_issue_event") {
		t.Errorf("fetched under its Agent tab: %q", s.called)
	}
	press(m, "ctrl+tab")
	if !strings.Contains(strings.Join(s.called, "\n"), "sentry_issue_event 101") {
		t.Errorf("not fetched once its Issue tab shows: %q", s.called)
	}
}
