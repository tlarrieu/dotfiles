package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
	"deck/source"
	"deck/transcript"
)

const prDetails = `{"checks": [
  {"name": "lint", "state": "SUCCESS", "started": "2026-12-03T10:00:00Z", "completed": "2026-12-03T10:01:30Z", "ignored": false, "url": "u1"},
  {"name": "rspec", "state": "FAILURE", "started": "2026-12-03T10:00:00Z", "completed": "2026-12-03T10:12:00Z", "ignored": false},
  {"name": "build", "state": "PENDING", "started": "2026-12-03T10:00:00Z", "completed": null, "ignored": false},
  {"name": "required-approvals", "state": "FAILURE", "started": null, "completed": null, "ignored": true},
  {"name": "deploy preview", "state": "SKIPPED", "started": null, "completed": null, "ignored": false}],
 "threads": [
  {"path": "app/a.rb", "line": 3, "resolved": true, "outdated": false, "author": "bob", "body": "old", "replies": 0},
  {"path": "app/models/very/deep/b.rb", "line": 12, "resolved": false, "outdated": true, "author": "carol", "body": "Batch this", "replies": 2}]}`

func TestParseDetails(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, "2026-12-03T10:05:00Z")
	d, err := parseDetails([]byte(prDetails), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Checks) != 5 || d.Checks[0].Took != 90*time.Second || !d.Checks[2].Running ||
		d.Checks[2].Took != 5*time.Minute || !d.Checks[3].Ignored {
		t.Fatalf("checks: %+v", d.Checks)
	}
	if len(d.Threads) != 2 || d.Threads[1].Replies != 2 || !d.Threads[1].Outdated {
		t.Fatalf("threads: %+v", d.Threads)
	}
	if n := checksCount(d.Checks); n != 1 {
		t.Errorf("checks count %d, want 1 (the failing one, not the ignored)", n)
	}
}

// A reload changing a pull request's row (its CI failing since, say): its
// details fetched again, the pane agreeing with its row; unchanged: not
func TestDetailsFollowRow(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	showTab(m, tabMain) // its Checks tab, fetched
	reload := func(ci string) {
		var rows []*board.Row
		for _, r := range m.rows {
			c := *r
			if c.Number == 4133 && ci != "" {
				c.CI = ci
			}
			rows = append(rows, &c)
		}
		_, cmd := m.Update(boardMsg{rows: rows, status: m.status})
		drain(m, cmd)
	}
	n := strings.Count(strings.Join(s.called, "|"), "github_pr_details acme/api 4133")
	reload("")
	if got := strings.Count(strings.Join(s.called, "|"), "github_pr_details acme/api 4133"); got != n {
		t.Fatalf("fetched again, its row unchanged: %q", s.called)
	}
	reload("FAILURE")
	if got := strings.Count(strings.Join(s.called, "|"), "github_pr_details acme/api 4133"); got != n+1 {
		t.Errorf("not fetched again, its row changed: %q", s.called)
	}
}

// Its details fresher than its row (a check failing since its tracker
// ran): its tracker rerun, the row catching up; once a minute at most;
// agreeing, not
func TestRowBehindDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails // (rspec failing, build running)
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	r := m.selected()
	r.CI, r.CIRunning = "SUCCESS", false
	m.refreshing = true // r's refresh under way: not over as the row's rerun is
	showTab(m, tabMain)
	if s.last(s.reran) != "merge-queue --pr acme/api#4133" {
		t.Fatalf("not caught up: reran %q", s.reran)
	}
	if !m.refreshing {
		t.Error("the row's rerun over: r's refresh told over too")
	}
	m.refreshing = false
	n := len(s.reran)
	press(m, "r") // fetched again at once (r: every tracker rerun besides): not rerun again
	if slices.Contains(s.reran[n:], "merge-queue --pr acme/api#4133") {
		t.Errorf("rerun again within a minute: %q", s.reran[n:])
	}
	m.caughtUp = nil
	r.CI, r.CIRunning = "FAILURE", true // agreeing
	n = len(s.reran)
	press(m, "r")
	if slices.Contains(s.reran[n:], "merge-queue --pr acme/api#4133") { // (r's own: every tracker, at once)
		t.Errorf("rerun, agreeing: %q", s.reran[n:])
	}
}

// A tab's lines: built once while only the clock and the spinner come
// (each second, each frame), again once anything else does (its details
// fetched, a key, its row edited) or a minute passes
func TestTabLinesCached(t *testing.T) {
	m, _ := demoModel(t)
	m.now = m.now.Truncate(time.Minute) // (a second on: the same minute)
	built := 0
	build := func() []string { built++; return []string{"x"} }
	lines := func() { m.tabLines("pr:a#1", tabMain, 80, build) }
	lines()
	m.Update(clockMsg(m.now.Add(time.Second)))
	m.Update(spinner.TickMsg{})
	lines()
	if built != 1 {
		t.Fatalf("built %d times across the clock's, the spinner's", built)
	}
	m.Update(noteMsg{text: "something else"})
	lines()
	m.tabLines("pr:a#1", tabDiscussion, 80, build) // another tab
	m.Update(clockMsg(m.now.Add(time.Minute)))
	lines()
	if built != 4 {
		t.Errorf("built %d times, want 4 (a message, another tab, a minute)", built)
	}
}

// The tabs fetch a pull request's details as the pane opens on them, show
// them, and fetch again on r
func TestFetchDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	delete(m.details, "pr:acme/api#4133") // no demo details: fetched
	pick(t, m, "#4133")
	m.selected().Session, m.selected().Agent = "1", "done" // its Agent tab shown, landed on
	m.selected().SetLevel(board.Done)
	drain(m, m.fetchDetails()) // (landed on its Agent tab: nothing fetched)
	if m.shownTab() != tabAgent || strings.Contains(strings.Join(s.called, "|"), "github_pr_details") {
		t.Fatal("fetched for the Agent tab")
	}
	press(m, "ctrl+tab") // Overview
	if s.last(s.called) != "github_pr_details acme/api 4133" {
		t.Fatalf("called %q", s.called)
	}
	v := m.View()
	for _, want := range []string{"Overview │ " + pickDigits[0].glyph, "Discussion │ " + pickDigits[0].glyph, "rspec", "(not counted)", "1 skipped"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in the Overview tab", want)
		}
	}
	if strings.Index(v, "rspec") > strings.Index(v, "lint") {
		t.Error("failing check not first")
	}
	calls := len(s.called)
	showTab(m, tabDiscussion) // Discussion: no fetch again
	if v := m.View(); !strings.Contains(v, "…") && !strings.Contains(v, "b.rb:12") || !strings.Contains(v, "2 more on GitHub") {
		t.Errorf("thread not shown:\n%s", v)
	}
	if len(s.called) != calls {
		t.Fatalf("fetched again: %q", s.called[calls:])
	}

	// r: fetched again
	press(m, "r")
	if s.last(s.called) != "github_pr_details acme/api 4133" || len(s.called) == calls {
		t.Fatalf("r: not fetched again: %q", s.called)
	}

	// Failing: said, in the tab
	s.replies["github_pr_details"] = "!HTTP 502"
	delete(m.details, "pr:acme/web#981")
	pick(t, m, "#981")
	showTab(m, tabMain)
	if !strings.Contains(m.View(), "Could not fetch it from GitHub: HTTP 502") {
		t.Error("failure not told")
	}
}

// --demo: every pull request's tabs filled, none fetched (its repos are
// made up)
func TestDemoDetails(t *testing.T) {
	m, s := demoModel(t)
	for _, r := range m.visible {
		if key := detailKey(r); key != "" && m.details[key] == nil {
			t.Errorf("%s: no demo details", r.Label())
		}
	}
	for range m.visible {
		for _, tab := range []int{tabMain, tabDiscussion, tabMain} { // (the diff: none in the demo)
			showTab(m, tab)
		}
		press(m, "j")
	}
	if len(s.called) > 0 {
		t.Fatalf("fetched: %q", s.called)
	}
}

// A pull request's other checkout: its pull request's details, fetched
// for it as for its row
func TestChildDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	delete(m.details, "pr:acme/api#4127")
	pick(t, m, "api-4")
	drain(m, m.fetchDetails()) // (landed on its Checks: no Agent tab, no session of its own)
	if m.shownTab() != tabMain || s.last(s.called) != "github_pr_details acme/api 4127" {
		t.Fatalf("called %q", s.called)
	}
	if v := m.View(); !strings.Contains(v, "rspec") || strings.Contains(v, "fetching it from GitHub") {
		t.Errorf("its pull request's checks not shown:\n%s", v)
	}

}

// Its pushes, among what was said by time: the commits pushed together
// (the same author's, close) in a card, each on its line; apart, cards
// apart; a force-push on its line; no stop on them
func TestDiscussionPushes(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	d := &detail{Comments: []comment{{ID: "c1", Author: "dave", Body: "Between the pushes", At: now.Add(-2 * time.Hour)}},
		History: []pushed{
			{Kind: "commit", Oid: "aaa1111", Headline: "Start it", Author: "ada", At: now.Add(-3 * time.Hour)},
			{Kind: "commit", Oid: "bbb2222", Headline: "Test it", Author: "ada", At: now.Add(-3*time.Hour + time.Minute)},
			{Kind: "force", Oid: "ccc3333", Before: "bbb2222", Author: "ada", At: now.Add(-90 * time.Minute)},
			{Kind: "commit", Oid: "ddd4444", Headline: "Fix it", Author: "ada", At: now.Add(-time.Hour)},
		}}
	lines, stops := discussionStops(d, 80, now, time.Time{}, "")
	v := ansi.Strip(strings.Join(lines, "\n"))
	at := 0
	for _, want := range []string{gCommit + "  ada pushed 2 commits · 2h ago", "├", "aaa1111  Start it", "bbb2222  Test it", "╰",
		"dave commented", "Between the pushes", gForcePush + "  ada force-pushed bbb2222 → ccc3333", "╰",
		gCommit + "  ada pushed a commit · 1h ago", "ddd4444  Fix it"} {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("no %q after %q:\n%s", want, v[:at], v)
		}
		at += i
	}
	if len(stops) != 1 || stops[0].key != "c1" {
		t.Errorf("stops: %+v", stops)
	}
}

// The Discussion tab: the reviews, each with its threads (apart by rules
// across its card; as the Code tab shows them: the code each is on, its
// lines marked as its bar, a card beside it: its state and author atop, its comments), oldest
// first, the latest last; a
// resolved thread on a line; the comments on the pull request; a bot's
// footer cut; each head with a body ruled off from it
func TestDiscussion(t *testing.T) {
	m, _ := demoModel(t)
	v := ansi.Strip(strings.Join(discussionTab(m.details["pr:acme/api#4127"], 100, m.now, time.Time{}), "\n"))
	order := []string{"carol reviewed", "backfill.rb:12  resolved · 3 comments", "bob changes requested", "├", "Rounding belongs to the currency", "├", "money.rb:30-31", "▎ 30 │ +   exponent = currency.exponent", "▎ 31 │ +   amount.round(exponent)",
		"▎ ╭─", "▎ │ " + gThread + " open · bob · 5h ago", "▎ ├─", "▎ │ Shouldn't this live", "Suggested change", "- exponent = currency.exponent", "- amount.round(exponent)", "+ currency.round(amount)",
		"▎ ├─", "▎ │ " + gReply + " alice", "Fair: moving it", "▎ ╰─", "dave commented", "├", "Deploying this", "erin approved"}
	at := 0
	for _, want := range order {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("no %q after %q:\n%s", want, v[:at], v)
		}
		at += i
	}
	if strings.Contains(v, "Batch this") || strings.Count(v, "bob") != 2 || strings.Contains(v, "▌") {
		t.Errorf("a resolved thread's body, its author not on its state's line, or a mark not its bar:\n%s", v)
	}
	// One acknowledged: still shown, marked
	d := *m.details["pr:acme/api#4127"]
	d.Comments = []comment{{Author: "dave", Body: "Deploying this needs the rates refreshed first", At: m.now, Acked: true}}
	if v := ansi.Strip(strings.Join(discussionTab(&d, 100, m.now, time.Time{}), "\n")); !regexp.MustCompile(`dave commented · .* acknowledged`).MatchString(v) ||
		!strings.Contains(v, "Deploying this") {
		t.Errorf("acknowledged comment not shown, marked:\n%s", v)
	}
	// My pending review: its threads in one card, last, each a draft (not
	// open); a draft reply in another's thread, marked; neither counted
	// unresolved, both drafts
	d = *m.details["pr:acme/api#4127"]
	d.Threads = append(slices.Clone(d.Threads),
		thread{Path: "fx.rb", Line: 3, Author: "me", Body: "Why not cache it?", At: m.now, Review: "mine", Draft: true},
		thread{Path: "fx.rb", Line: 9, Author: "me", Body: "Typo", At: m.now, Review: "mine", Draft: true})
	d.Threads[0].Comments = append(slices.Clone(d.Threads[0].Comments), comment{Author: "me", Body: "Agreed", At: m.now, Draft: true})
	v = ansi.Strip(strings.Join(discussionTab(&d, 100, m.now, time.Time{}), "\n"))
	at = 0
	for _, want := range []string{"bob changes requested", gReply + " me", "draft", "Agreed", "me pending review", "fx.rb:3", "draft", "Why not cache it?", "fx.rb:9", "draft", "Typo"} {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("drafts: no %q after %q:\n%s", want, v[:at], v)
		}
		at += i
	}
	if unresolved(d.Threads) != unresolved(m.details["pr:acme/api#4127"].Threads) || drafts(d.Threads) != 3 {
		t.Errorf("drafts counted unresolved (%d), or not as such (%d)", unresolved(d.Threads), drafts(d.Threads))
	}
	// Its tab marked (the pencil first), their count after the unresolved,
	// in parens
	m.details["pr:acme/api#4127"] = &d
	pick(t, m, "#4127")
	if want := gDraftComment + " Discussion │" + pillCount(unresolved(d.Threads)) + "(3)"; !strings.Contains(ansi.Strip(m.View()), want) {
		t.Errorf("no %q in its tabs:\n%s", want, ansi.Strip(m.View()))
	}
	// Every comment in full, however long; the code a thread is on under
	// where it is, a bar along what's said
	var long []string
	for i := range 20 {
		long = append(long, fmt.Sprintf("Paragraph %d.", i))
	}
	th := thread{Path: "a.rb", Line: 2, Author: "bob", Body: strings.Join(long, "\n\n"), At: m.now, Hunk: []string{"@@ -1,2 +1,2 @@", "+x"},
		Comments: []comment{{Author: "alice", Body: strings.Join(long, "\n\n"), At: m.now}}}
	lines, _ := threadLinesStops(th, 100, m.now, time.Time{})
	v = ansi.Strip(strings.Join(lines, "\n"))
	if strings.Count(v, "Paragraph 19.") != 2 || strings.Contains(v, "…") {
		t.Errorf("comments clipped:\n%s", v)
	}
	if strings.TrimRight(ansi.Strip(lines[1]), " ") != "▎ + x" || !strings.HasPrefix(ansi.Strip(lines[2]), "▎ ╭─") ||
		!strings.HasPrefix(ansi.Strip(lines[3]), "▎ │ "+gThread+" open · bob") || !strings.HasPrefix(ansi.Strip(lines[4]), "▎ ├─") ||
		!strings.HasPrefix(ansi.Strip(lines[len(lines)-1]), "▎ ╰─") {
		t.Errorf("not the code under where it is, then its state and author:\n%s", strings.Join(lines[:6], "\n"))
	}
	if !regexp.MustCompile(`Paragraph 19\. *│\n▎ ├─+┤\n▎ │ ` + gReply + ` alice`).MatchString(v) {
		t.Errorf("a reply not ruled apart in the card, its author atop, the bar along:\n%s", v)
	}
	d = *m.details["pr:acme/api#4127"]
	d.Comments = []comment{{Author: "dave", Body: strings.Join(long, "\n\n"), At: m.now}}
	if v := ansi.Strip(strings.Join(discussionTab(&d, 100, m.now, time.Time{}), "\n")); !strings.Contains(v, "Paragraph 19.") {
		t.Errorf("a comment clipped:\n%s", v)
	}
	if got := cleanBody("Two nits.\n\n---\n_Was this review helpful? Please 👍 or 👎_"); got != "Two nits." {
		t.Errorf("footer kept: %q", got)
	}
	if got := cleanBody("A rule\n\n---\n\nthen more"); got != "A rule\n\n---\n\nthen more" {
		t.Errorf("not a footer, cut: %q", got)
	}
}

// The Checks tab: by state, failing then running then passing, whether
// counted or not; those not counted after the others of their state
func TestChecksOrder(t *testing.T) {
	d := &detail{Checks: []check{
		{Name: "green", State: "SUCCESS"},
		{Name: "security-scan", State: "PENDING", Ignored: true},
		{Name: "optional-green", State: "SUCCESS", Ignored: true},
		{Name: "rspec", State: "FAILURE"},
		{Name: "lint", State: "PENDING"},
		{Name: "optional-red", State: "FAILURE", Ignored: true},
	}}
	var got []string
	for _, l := range checksParts(d, 76)[0][2:] { // under their title and bar
		if f := strings.Fields(l); len(f) > 1 {
			got = append(got, f[1]) // (the check's glyph, its name)
		}
	}
	want := "rspec optional-red lint security-scan green optional-green"
	if strings.Join(got, " ") != want {
		t.Errorf("order %q, want %q", strings.Join(got, " "), want)
	}
}

// In the merge queue: its merge group's checks fetched (by its commit),
// shown first under a heading, their failures counted; passing, the count
// the pull request's own
func TestQueueChecks(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = `{"queue_checks": [
	  {"name": "lockfile", "state": "FAILURE", "ignored": false},
	  {"name": "queue-lint", "state": "SUCCESS", "ignored": false}],
	 "checks": [{"name": "lint", "state": "SUCCESS", "ignored": false},
	            {"name": "rspec", "state": "SUCCESS", "ignored": false}],
	 "threads": []}`
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	m.selected().QueueCommit = "abc123"
	showTab(m, tabMain) // the pane, its Overview tab
	if s.last(s.called) != "github_pr_details acme/api 4133 abc123" {
		t.Fatalf("called %q", s.called)
	}
	d := m.details["pr:acme/api#4133"]
	if d == nil || len(d.Checks) != 4 || !d.Checks[0].Queue || d.Checks[2].Queue {
		t.Fatalf("checks: %+v", d)
	}
	v := m.View()
	order := []string{"Overview │ " + pickDigits[0].glyph, "In the merge queue", "lockfile", "queue-lint", "On the pull request 2 passed"}
	at := 0
	for _, want := range order {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("no %q after %d in:\n%s", want, at, v)
		}
		at += i + len(want)
	}
	d.Checks[0].State = "SUCCESS"
	if n := checksCount(d.Checks); n != 0 {
		t.Errorf("all passing: count %d, want none", n)
	}
}

// A pull request's reviewers, as github_pr_details tells them (a real
// one's, renamed)
const prReviewers = `{"checks": [{"name": "lint", "state": "SUCCESS", "ignored": false}],
 "approvals_required": 2, "approvals": 1,
 "requests": [
  {"at": "2026-12-08T15:22:58Z", "bot": false, "code_owner": true, "login": null, "name": "Accounting", "team": "accounting"},
  {"at": "2026-12-08T15:22:58Z", "bot": false, "code_owner": false, "login": "steven", "name": "steven", "team": null},
  {"at": "2026-12-08T15:23:05Z", "bot": false, "code_owner": false, "login": null, "name": "Back-End only", "team": "back-end"},
  {"at": "2026-12-08T15:23:05Z", "bot": false, "code_owner": false, "login": "yin", "name": "yin", "team": null},
  {"at": "2026-12-09T08:35:03Z", "bot": false, "code_owner": false, "login": "ioana", "name": "ioana", "team": null},
  {"at": "2026-12-09T09:00:00Z", "bot": false, "code_owner": false, "login": "carol", "name": "carol", "team": null}],
 "reviews": [
  {"bot": true, "login": "review-bot", "stale": true, "state": "COMMENTED", "teams": []},
  {"bot": false, "login": "jc", "stale": true, "state": "APPROVED", "teams": [{"name": "Meta approvers", "slug": "meta"}]},
  {"bot": false, "login": "carol", "stale": false, "state": "CHANGES_REQUESTED", "teams": []},
  {"bot": false, "login": "dave", "stale": false, "state": "PENDING", "teams": []}],
 "team_requests": [{"slug": "accounting", "at": "2026-12-08T15:22:58Z"}, {"slug": "meta", "at": "2026-12-08T15:22:58Z"},
  {"slug": "back-end", "at": "2026-12-08T15:23:05Z"}],
 "memberships": {"steven": ["accounting"], "yin": ["accounting", "back-end"]}}`

// Teams first (code owners first), each with its members: those reviewing
// on its behalf, those it auto-assigned (see assignedBy: yin to the team
// with none yet, though a member of both);
// then people, bots last. Asked again since a review: told so, not twice.
// Not submitted yet: none
func TestReviewers(t *testing.T) {
	d, err := parseDetails([]byte(prReviewers), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(rs []reviewer, in string)
	walk = func(rs []reviewer, in string) {
		for _, r := range rs {
			s := in + r.Name + ":" + r.State
			if r.CodeOwner {
				s += ",owner"
			}
			if r.Stale {
				s += ",stale"
			}
			if r.Again {
				s += ",again"
			}
			got = append(got, s)
			walk(r.Members, in+"  ")
		}
	}
	walk(d.Reviewers, "")
	want := []string{
		"Accounting:REQUESTED,owner", "  steven:REQUESTED",
		"Back-End only:REQUESTED", "  yin:REQUESTED",
		"Meta approvers:APPROVED", "  jc:APPROVED,stale",
		"carol:CHANGES_REQUESTED,again", "ioana:REQUESTED", "review-bot:COMMENTED,stale",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("reviewers:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Atop the checks, in a card: a team's members under it; full width
	lines := overviewTab(d, 70)
	text := strings.Join(lines, "\n")
	for _, want := range []string{"Approvals", gLinkLast, "code owner", "older commit", "asked again", "review-bot (bot)", "Checks 1 passed"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	for _, l := range lines {
		if n := w(l); n > 70 {
			t.Errorf("%d wide: %q", n, l)
		}
	}
	for _, l := range lines { // (a code owner: its shield, not its state's glyph)
		if strings.Contains(l, "code owner") && !strings.Contains(l, gCodeOwner) {
			t.Errorf("a code owner without its shield: %q", l)
		}
	}
	if !strings.Contains(lines[1], "Approvals 1 still required") || !strings.Contains(lines[4], gLinkLast) ||
		!strings.Contains(lines[4], "steven") {
		t.Errorf("approvals, then steven under Accounting:\n%s", text)
	}
}

// The approvals' bar: one segment a required approval (a code owner's
// missing too), as wide as the pane (one bar when too narrow for gaps); all
// given, told so; else how many still required, the owners' counted
func TestApprovalBar(t *testing.T) {
	for _, c := range []struct{ given, required, owners, width int }{{1, 2, 0, 70}, {0, 3, 0, 40}, {3, 3, 0, 41},
		{1, 5, 0, 6}, {2, 1, 0, 10}, {3, 2, 1, 60}, {0, 0, 2, 30}} {
		l := approvalLines(c.given, c.required, c.owners, c.width)
		if n := w(l[1]); n != c.width {
			t.Errorf("%+v: bar %d wide", c, n)
		}
		left := max(c.required-c.given, 0) + c.owners
		if all := strings.Contains(l[0], "all given"); all != (left == 0) {
			t.Errorf("%+v: %q", c, l[0])
		}
		if left > 0 && !strings.Contains(ansi.Strip(l[0]), fmt.Sprintf("%d still required", left)) {
			t.Errorf("%+v: not %d still required: %q", c, left, ansi.Strip(l[0]))
		}
	}
}

// Details prefetched behind the list: a few at a time, the view's rows
// first, the static (the demo's) never; one in, the next; fetched, not
// again until prefetchFresh
func TestPrefetch(t *testing.T) {
	m, _ := demoModel(t)
	if m.prefetchDetails() != nil {
		t.Fatal("prefetched in tests")
	}
	m.prefetch = true
	// The demo's details, static: all but one gone (fetched as any)
	kept := "pr:acme/api#4127"
	for k := range m.details {
		if k != kept {
			delete(m.details, k)
		}
	}
	clear(m.tickets)
	m.prefetchDetails()
	if len(m.prefetching) != prefetchAtOnce {
		t.Fatalf("prefetching %v", m.prefetching)
	}
	inView := map[string]bool{}
	for _, r := range m.visible {
		inView[detailKey(r)] = true
		if r.Ticket != nil {
			inView[board.TicketKey(r.Ticket.ID)] = true
		}
	}
	var first string
	for k := range m.prefetching {
		if !inView[k] {
			t.Errorf("%s prefetched before the view's rows", k)
		}
		if d := m.details[k]; d != nil && d.static {
			t.Errorf("%s prefetched: static", k)
		}
		if strings.HasPrefix(k, "pr:") || first == "" {
			first = k
		}
	}
	if strings.HasPrefix(first, "pr:") {
		m.Update(detailMsg{key: first, d: &detail{}})
	} else {
		m.Update(ticketMsg{id: strings.TrimPrefix(first, "linear:"), d: &ticketDetail{}})
	}
	// Over: the next one at once (not on the next second)
	if len(m.prefetching) != prefetchAtOnce || m.prefetching[first] {
		t.Errorf("not the next, or %s again: %v", first, m.prefetching)
	}
	m.now = m.now.Add(prefetchFresh)
	clear(m.prefetching)
	clear(m.fetching)
	m.prefetchDetails()
	if !m.prefetching[first] {
		t.Errorf("%s not again, prefetchFresh later: %v", first, m.prefetching)
	}
}

// The checks' bar: a stretch a state (passing, skipped, running,
// failing: GitHub's order), as long as its share, a gap between them, a cell at least
// each; as wide as asked
func TestChecksBar(t *testing.T) {
	checks := []check{{State: "SUCCESS"}, {State: "SUCCESS"}, {State: "SUCCESS"}, {State: "FAILURE"}}
	for _, c := range []struct {
		checks  []check
		skipped int
		width   int
		want    string // the stretches' lengths
	}{
		{checks, 4, 41, "15 19 5"},  // 1 failing, 3 passing, 4 skipped: 40 cells and 2 gaps
		{checks[:3], 0, 30, "30"},   // passing only: no gap
		{checks, 100, 20, "1 16 1"}, // a cell at least each
		{nil, 0, 20, ""},            // none
		{checks, 4, 2, "2"},         // too narrow for gaps: stretches run together
	} {
		bar := ansi.Strip(checksBar(c.checks, c.skipped, c.width))
		var got []string
		for _, s := range strings.Fields(bar) {
			got = append(got, strconv.Itoa(utf8.RuneCountInString(s)))
		}
		if c.want != "" && w(bar) != c.width || strings.Join(got, " ") != c.want {
			t.Errorf("%d checks, %d skipped, %d wide: %q (%s)", len(c.checks), c.skipped, c.width, bar, strings.Join(got, " "))
		}
	}
}

// Auto-assigned (see assignedBy), as GitHub's sidebar shows them (a real
// pull request's, renamed): to the team asked just before them, that they
// are a member of, not to one asked after; to one reviewed for already
// (no more asked); to one assigning someone already, none else theirs;
// asked long after, none's. Those asked first, then those who reviewed
func TestAssignedBy(t *testing.T) {
	asks := []teamAsk{{"tax-return", "2026-12-08T14:42:43Z"}, {"meta", "2026-12-08T14:42:43Z"},
		{"tax-connect", "2026-12-08T14:42:44Z"}, {"back-end", "2026-12-08T14:42:49Z"}}
	members := map[string][]string{"tilde": {"tax-return"}, "marie": {"tax-connect", "back-end"}, "ann": {"tax-connect"}}
	requests := []rawRequest{
		{Team: "tax-connect", Name: "Tax Connect", CodeOwner: true, At: "2026-12-08T14:42:44Z"},
		{Login: "tilde", Name: "tilde", At: "2026-12-08T14:42:44Z"},
		{Login: "marie", Name: "marie", At: "2026-12-08T14:42:45Z"},
		{Login: "ann", Name: "ann", At: "2026-12-08T14:42:46Z"},
		{Team: "back-end", Name: "Back-End only", At: "2026-12-08T14:42:49Z"},
		{Login: "later", Name: "later", At: "2026-12-09T10:00:00Z"},
	}
	reviews := []rawReview{{Login: "vinc", State: "APPROVED", Teams: []struct{ Slug, Name string }{{"tax-return", "Tax return"}}}}
	var got []string
	for _, r := range reviewers(requests, reviews, asks, members) {
		var under []string
		for _, m := range r.Members {
			under = append(under, m.Name)
		}
		got = append(got, r.Name+"["+strings.Join(under, " ")+"]")
	}
	want := "Tax Connect[marie ann] Back-End only[] Tax return[tilde vinc] later[]"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}

// A pull request's Overview tab: a card, its reviews and checks, its
// description (as markdown) under them, whoever's it is. Its
// description's thematic breaks rules across it, none: so
func TestOverviewTab(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Overview │ "+pickDigits[0].glyph) || strings.Contains(v, "Description") || strings.Contains(v, "Checks │") {
		t.Errorf("its tab, the only one of both:\n%s", v)
	}
	v := ansi.Strip(strings.Join(overviewTab(m.details["pr:acme/api#4127"], 80), "\n"))
	checks, desc := strings.Index(v, "rspec"), strings.Index(v, "Round in the currency")
	if checks < 0 || desc < checks || strings.Contains(v, "## Changes") || strings.Count(v, "╭") != 1 {
		t.Errorf("not one card, its checks (at %d) then its description (at %d):\n%s", checks, desc, v)
	}
	none := ansi.Strip(strings.Join(overviewTab(&detail{}, 40), "\n"))
	if lines := strings.Split(none, "\n"); len(lines) != 6 || !strings.Contains(lines[2], "No checks") || !strings.Contains(lines[4], "No description") {
		t.Errorf("none:\n%s", none)
	}
	ruled := ansi.Strip(strings.Join(cardBox(descriptionLines(&detail{Description: "---\n\nabove\n\n---\n\nbelow\n\n---"}, 36), 40), "\n"))
	if want := []string{"╭", "│ above", "├", "│ below", "╰"}; strings.Count(ruled, "\n") != len(want)-1 {
		t.Errorf("a break: not a rule across it, no blank line around:\n%s", ruled)
	} else {
		for i, l := range strings.Split(ruled, "\n") {
			if !strings.HasPrefix(l, want[i]) {
				t.Errorf("a break, line %d: %q, want %q…", i, l, want[i])
			}
		}
	}
}

// Checks none failing nor running: their bar alone, how many passed by
// their title (those cancelled, those not counted failing, still listed);
// one failing, all listed
func TestChecksSettled(t *testing.T) {
	text := func(checks ...check) string {
		return ansi.Strip(strings.Join(checksParts(&detail{Checks: checks}, 60)[0], "\n"))
	}
	green := text(check{Name: "lint", State: "SUCCESS"}, check{Name: "rspec", State: "SUCCESS"}, check{Name: "docs", State: "SKIPPED"})
	if lines := strings.Split(green, "\n"); len(lines) != 2 || !strings.Contains(lines[0], "Checks 2 passed, 1 skipped") {
		t.Errorf("all passing:\n%s", green)
	}
	cancelled := text(check{Name: "lint", State: "SUCCESS"}, check{Name: "deploy", State: "CANCELLED"})
	if !strings.Contains(cancelled, "1 passed") || !strings.Contains(cancelled, "deploy") || strings.Contains(cancelled, "lint") {
		t.Errorf("one cancelled:\n%s", cancelled)
	}
	optional := text(check{Name: "lint", State: "SUCCESS"}, check{Name: "approvals", State: "FAILURE", Ignored: true})
	if !strings.Contains(optional, "1 passed") || !strings.Contains(optional, "approvals") || strings.Contains(optional, "lint") {
		t.Errorf("one not counted failing:\n%s", optional)
	}
	red := text(check{Name: "lint", State: "SUCCESS"}, check{Name: "rspec", State: "FAILURE"})
	if strings.Contains(red, "passed") || !strings.Contains(red, "lint") || !strings.Contains(red, "rspec") {
		t.Errorf("one failing:\n%s", red)
	}
}

// Whatever the tab, the pane's title pinned under its tabs (its stage's
// glyph first, its number dimmed) in a card: joined to the card under it on Pull request
// (its top border a rule), closed over the others'; wrapped whole, the
// pane narrow
func TestPaneHead(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	head := "│ " + gAudit + " │ #4127 " + r.Title // (mine, to iterate on: its stage's glyph, in a cell of its own)
	press(m, "tab")                               // full: no list beside, its row
	tabsAt := func() ([]string, int) {
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i]) // (the pane's padding)
		}
		for i, l := range lines {
			if strings.HasPrefix(l, "╭") { // (the tabs right above, cut narrow)
				return lines, i - 1
			}
		}
		t.Fatalf("no tabs:\n%s", strings.Join(lines, "\n"))
		return nil, 0
	}
	for tab, under := range map[int]string{tabMain: "├", tabDiscussion: "╰", tabDiff: "╰"} {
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
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 16}) // (the card longer than the room)
	showTab(m, tabMain)
	before, at := tabsAt()
	press(m, "j")
	after, _ := tabsAt()
	if !strings.Contains(after[at+3], "├┄") || !strings.Contains(after[at+3], "↑ 1 line ") || after[at+4] != before[at+5] {
		t.Errorf("scrolled:\n%s", strings.Join(after, "\n"))
	}
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 30})
	lines, at := tabsAt()
	var words []string
	for _, l := range lines[at+2:] {
		if !strings.HasPrefix(l, "│") {
			break
		}
		cells := strings.Split(strings.Trim(l, "│"), "│") // (its glyph's, its title's, its size's: see diffSize)
		for _, c := range cells[:min(len(cells), 2)] {
			words = append(words, strings.Fields(c)...)
		}
	}
	if got := strings.Join(words, " "); got != gAudit+" #4127 "+r.Title+" (alice)" {
		t.Errorf("narrow: its title %q, not whole:\n%s", got, strings.Join(lines, "\n"))
	}
	for _, l := range lines[at+3:] { // (its lines after the first: in from the glyph)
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

// Fetching, whatever the tab and whoever from (GitHub, the diff, the
// transcript, Linear): said alike, a blank line above, centered
func TestLoadingAlike(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	said := func(what string) {
		t.Helper()
		listW, _ := m.panes()
		lines := strings.Split(ansi.Strip(m.View()), "\n")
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
	if !strings.Contains(head, dim.Render("(Hugo Ferrand)")) || !strings.Contains(head, bold.Render(" Round totals ")) {
		t.Errorf("not its creator dimmed after its title:\n%q", head)
	}
	wrapped := strings.Join(paneHead("", "INV-7", "Round totals", "Hugo Ferrand", "", 30), "\n")
	if !strings.Contains(wrapped, dim.Render("(Hugo")) || !strings.Contains(wrapped, dim.Render("Ferrand)")) {
		t.Errorf("wrapped, not its creator dimmed on both lines:\n%s\n%q", ansi.Strip(wrapped), wrapped)
	}
	if none := ansi.Strip(strings.Join(paneHead("", "INV-7", "Round totals", "", "", 60), "\n")); strings.Contains(none, "(") {
		t.Errorf("no creator, parens:\n%s", none)
	}
}

// The latest prompt on its turn's card, the pane's head its title alone; the
// card too tall for the window: the prompt pinned atop it, once
func TestPromptPinnedInPane(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	log := m.logs[r.Session]
	view := func(answer string) (string, []string, int) {
		t.Helper()
		log.entries = []transcript.Entry{{Kind: transcript.Prompt, Text: "Round the totals"}, {Kind: transcript.Text, Text: answer}}
		log.width = 0
		m.setTab(tabAgent)
		v := ansi.Strip(m.View())
		lines := strings.Split(v, "\n")
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "#4127 Round invoice totals") })
		if at < 0 || strings.Count(v, gPrompt+" Round the totals") != 1 {
			t.Fatalf("no head, or not its prompt once:\n%s", v)
		}
		return v, lines, at
	}
	v, lines, at := view("Done")
	if !strings.Contains(lines[at+1], "╰───┴─") || !strings.Contains(lines[at+2], "╭──") || !strings.Contains(lines[at+3], gPrompt+" Round") ||
		!strings.Contains(lines[at+4], "├──") || !strings.Contains(lines[at+5], "● Done") {
		t.Errorf("not on its card:\n%s", v)
	}
	v, lines, at = view(strings.Repeat("A line\n\n", 60) + "The end")
	if !strings.Contains(lines[at+2], "↑ ") || !strings.Contains(lines[at+3], gPrompt+" Round") || !strings.Contains(lines[at+4], "├──") ||
		!strings.Contains(v, "The end") {
		t.Errorf("not pinned:\n%s", v)
	}
}

// þ, ß full screen: from prompt to prompt in the Agent tab, each atop the
// window; from within an answer, ß its own; past the last, the end; before
// the first, nothing. Beside the list: the rows still
func TestPromptJump(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	log := m.logs[r.Session]
	log.entries, log.width = nil, 0
	for _, p := range []string{"First", "Second", "Third"} {
		log.entries = append(log.entries, transcript.Entry{Kind: transcript.Prompt, Text: p},
			transcript.Entry{Kind: transcript.Text, Text: strings.Repeat("A line\n\n", 40) + "End of " + p})
	}
	m.setTab(tabAgent)
	press(m, "tab")
	view := func() string { return ansi.Strip(m.View()) }
	atop := func(p string) bool { // (its card's first line, then it, its rule: in place, or pinned)
		lines := strings.Split(view(), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, gPrompt+" "+p) })
		return at > 0 && strings.HasPrefix(lines[at-1], "╭") && strings.HasPrefix(lines[at+1], "├") && strings.Contains(lines[at+2], "● A line")
	}
	if !strings.Contains(view(), "End of Third") {
		t.Fatalf("not at its end:\n%s", view())
	}
	for i, c := range [][2]string{{"ß", "Third"}, {"ß", "Second"}, {"ß", "First"}, {"ß", "First"}, {"þ", "Second"}, {"þ", "Third"}} {
		press(m, c[0])
		if !atop(c[1]) {
			t.Fatalf("%d, %s: not on %s:\n%s", i, c[0], c[1], view())
		}
	}
	press(m, "þ")
	if view(); m.scroll != 0 {
		t.Errorf("þ past the last: scroll %d, not the end", m.scroll)
	}
	press(m, "þ")
	if view(); m.scroll != 0 {
		t.Errorf("þ at the end: scroll %d", m.scroll)
	}
	press(m, "ß")
	view()
	press(m, "ß")
	view()
	press(m, "j", "j", "j", "j", "j")
	view()
	if press(m, "ß"); !atop("Second") {
		t.Errorf("from within its answer:\n%s", view())
	}
	press(m, "tab") // (beside the list)
	view()
	scroll, at := m.scroll, m.cursor
	press(m, "ß")
	if view(); m.cursor == at && m.scroll != scroll {
		t.Error("beside the list: scrolled")
	}
}

// Wherever the window is: a prompt out of sight, its answer in it, pinned
// (its own card's, 3 lines at most, cut with …, cancelled told still);
// what's under it where it was, nothing else moved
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
			window := torn(full[start:start+room:start+room], start, len(full)-start-room, width)
			got := stickyPrompt(full, start, window, width)
			if len(got) != room {
				t.Fatalf("at %d: %d lines", start, len(got))
			}
			for _, l := range got {
				if w(l) != width {
					t.Errorf("at %d: %q, %d wide", start, ansi.Strip(l), w(l))
				}
			}
			head := ansi.Strip(got[1])
			if strings.Join(got, "\n") == strings.Join(window, "\n") {
				continue
			}
			n := slices.IndexFunc(got, func(l string) bool { return strings.HasPrefix(ansi.Strip(l), "├") })
			if n < 2 || n > 1+pinnedPromptLines || !strings.Contains(ansi.Strip(got[0]), "↑ "+itoa(start)) ||
				strings.Join(got[n+1:], "\n") != strings.Join(window[n+1:], "\n") {
				t.Errorf("at %d:\n%s", start, ansi.Strip(strings.Join(got, "\n")))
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
		if got := ansi.Strip(stickyPrompt(full, end, full[end:], width)[1]); !strings.Contains(got, gPrompt+" second") {
			t.Errorf("at its end, not pinned: %q", got)
		}
	}
	card := cardBox(append(append(cancelledAfter(wrap(gPrompt+strings.Repeat(" word", 40), width-4, bold), width-4, bold), cardRule),
		strings.Split(strings.Repeat("x\n", 20), "\n")...), width)
	if got := stickyPrompt(card, 12, card[12:24], width); !strings.Contains(ansi.Strip(got[3]), "…"+cancelled) || w(got[3]) != width {
		t.Errorf("cancelled not told: %q", ansi.Strip(got[3]))
	}
	if got := stickyPrompt(card, 1, card[1:13], width); strings.Join(got, "") != strings.Join(card[1:13], "") {
		t.Error("a long prompt in sight still, pinned")
	}
}

// The prompts a script sent (agent-pr's), as recorded (see
// source.TaskPrompts): what they stand for, whatever their wording or
// wrapping, in the Agent tab's turns; others: as typed
func TestTaskPrompt(t *testing.T) {
	sent := "You work on pull request #4127.\n\nPush your changes to it, then resolve\nwhat they address."
	told := map[string]string{source.PromptKey(sent): "agent-pr: push & resolve #4127"}
	for prompt, want := range map[string]string{
		sent: "agent-pr: push & resolve #4127",
		"  You work on pull request #4127.\n\nPush your changes to it, then resolve what they address.\n": "agent-pr: push & resolve #4127",
		"Push your changes to it": "Push your changes to it",
	} {
		if got := taskPrompt(prompt, told); got != want {
			t.Errorf("%q: %q, want %q", prompt, got, want)
		}
	}
	entries := []transcript.Entry{{Kind: transcript.Prompt, Text: sent}, {Kind: transcript.Text, Text: sent}}
	taskPrompts(entries, told)
	if entries[0].Text != "agent-pr: push & resolve #4127" || entries[1].Text != sent {
		t.Errorf("entries: %+v", entries)
	}
}

// The reviews and comments hidden on GitHub: apart (out of what waits on
// me, answers, edits), folded in the Discussion tab, why told, their body
// not shown; their threads on their own
func TestDiscussionHidden(t *testing.T) {
	raw := `{"discussion_reviews":[
	  {"id":"R1","author":"bot","state":"COMMENTED","body":"Old findings","at":"2026-12-16T10:00:00Z","hidden":"outdated"},
	  {"id":"R2","author":"erin","state":"APPROVED","body":"","at":"2026-12-16T11:00:00Z","hidden":null}],
	 "conversation":[{"id":"C1","author":"dave","body":"Spammy","at":"2026-12-16T12:00:00Z","hidden":"spam"}],
	 "threads":[{"id":"T1","path":"a.rb","line":3,"author":"bot","body":"Here","at":"2026-12-16T10:00:00Z","review":"R1","resolved":true}]}`
	d, err := parseDetails([]byte(raw), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Reviews) != 1 || len(d.Comments) != 0 || len(d.Hidden) != 2 {
		t.Fatalf("reviews %d, comments %d, hidden %d", len(d.Reviews), len(d.Comments), len(d.Hidden))
	}
	v := ansi.Strip(strings.Join(discussionTab(d, 100, time.Now(), time.Time{}), "\n"))
	for _, want := range []string{"bot reviewed", "hidden (outdated)", "dave commented", "hidden (spam)", "a.rb:3", "erin approved"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Old findings") || strings.Contains(v, "Spammy") {
		t.Errorf("a hidden body shown:\n%s", v)
	}
}

// Its Overview tab wide enough for two columns (see columnMin): its
// reviews and its checks side by side, the edge between them joined to
// the pane's head and to the description's rule; narrower, or no
// reviews, one under the other
func TestOverviewColumns(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 300, Height: 40})
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	d := m.details["pr:acme/api#4127"]
	lines := strings.Split(ansi.Strip(strings.Join(overviewTab(d, 2*columnMin+7), "\n")), "\n")
	approvals, checks := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "Approvals") && strings.Contains(l, "Checks") {
			approvals, checks = i, i
		}
	}
	if approvals != 1 || checks != 1 || strings.Count(lines[0], "┬") != 1 {
		t.Fatalf("wide: not side by side:\n%s", strings.Join(lines, "\n"))
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "├") && strings.Count(l, "┴") == 1 }) {
		t.Errorf("wide: its edge not joined to the description's rule:\n%s", strings.Join(lines, "\n"))
	}
	narrow := ansi.Strip(strings.Join(overviewTab(d, 2*columnMin+6), "\n"))
	if strings.Contains(narrow, "┬") || strings.Index(narrow, "Checks") < strings.Index(narrow, "Approvals") {
		t.Errorf("narrow: not one under the other:\n%s", narrow)
	}
	alone := ansi.Strip(strings.Join(overviewTab(&detail{Checks: d.Checks}, 200), "\n"))
	if strings.Contains(alone, "┬") {
		t.Errorf("no reviews: in columns:\n%s", alone)
	}
	// In its pane: the edge joined to the head's bottom (┼ under its size's
	// cell, ┬ else)
	view := ansi.Strip(m.View())
	for _, l := range strings.Split(view, "\n") {
		if at := strings.Index(l, "├───┴"); at >= 0 {
			l = l[at:]
			if strings.Count(l, "┬")+strings.Count(l, "┼") != 1 {
				t.Errorf("its head's bottom, the edge not joined: %q", l)
			}
			return
		}
	}
	t.Errorf("no head's bottom:\n%s", view)
}
