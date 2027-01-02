package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/source"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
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

// A reload changing a pull request's row fetches its details again;
// unchanged, not.
func TestDetailsFollowRow(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	showTab(m, tabMain)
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
	n := s.times("github_pr_details acme/api 4133")
	reload("")
	if got := s.times("github_pr_details acme/api 4133"); got != n {
		t.Fatalf("fetched again, its row unchanged: %q", s.called)
	}
	reload("FAILURE")
	if got := s.times("github_pr_details acme/api 4133"); got != n+1 {
		t.Errorf("not fetched again, its row changed: %q", s.called)
	}
}

// Details fresher than their row rerun its tracker, once a minute at most,
// so the row catches up.
func TestRowBehindDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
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
	press(m, "r")
	if slices.Contains(s.reran[n:], "merge-queue --pr acme/api#4133") {
		t.Errorf("rerun again within a minute: %q", s.reran[n:])
	}
	m.caughtUp = nil
	r.CI, r.CIRunning = "FAILURE", true
	n = len(s.reran)
	press(m, "r")
	if slices.Contains(s.reran[n:], "merge-queue --pr acme/api#4133") {
		t.Errorf("rerun, agreeing: %q", s.reran[n:])
	}
}

// What the row tells too changed in the details (a comment, a review, a
// thread resolved): its tracker rerun; put off within a minute of the last,
// or failing: again later, never dropped. The same details: not.
func TestRowFollowsDetails(t *testing.T) {
	m, s := demoModel(t)
	const key, rerun = "pr:acme/api#4133", "merge-queue --pr acme/api#4133"
	pick(t, m, "#4133")
	r := m.selected()
	details := func(more string) string {
		return `{"checks": [{"name": "lint", "state": "` + r.CI + `"}], "threads": [{"id": "t1", "author": "bob", "resolved": ` + more + `}`
	}
	r.CI, r.CIRunning = "SUCCESS", false
	land := func(out string) {
		t.Helper()
		d, err := parseDetails([]byte(out), m.now)
		if err != nil {
			t.Fatal(err)
		}
		_, cmd := m.Update(detailMsg{key: key, id: key, d: d})
		drain(m, cmd)
	}
	times := func() (n int) {
		for _, l := range s.reran {
			n += ui.B2i(l == rerun)
		}
		return n
	}
	tick := func() { m.Update(clockMsg(m.now.Add(61 * time.Second))) } // rerun as its command is made: not run, the others slow
	first := details(`false}]`)
	land(first)
	n := times()
	for _, step := range []struct{ what, out string }{
		{"the same", first},
		{"a comment", details(`false}], "conversation": [{"id": "c1", "author": "bob", "body": "Why?"}]`)},
		{"an approval", details(`false}], "conversation": [{"id": "c1", "author": "bob", "body": "Why?"}], "reviews": [{"login": "bob", "state": "APPROVED"}], "approvals": 1`)},
		{"a thread resolved", details(`true}], "conversation": [{"id": "c1", "author": "bob", "body": "Why?"}], "reviews": [{"login": "bob", "state": "APPROVED"}], "approvals": 1`)},
	} {
		m.caughtUp = nil
		land(step.out)
		want := n + ui.B2i(step.what != "the same")
		if n = times(); n != want {
			t.Errorf("%s: rerun %d times, not %d", step.what, n, want)
			n = want
		}
	}

	land(first) // within a minute of the last
	if times() != n {
		t.Error("rerun twice within a minute")
	}
	refresh := m.refresh
	m.refresh = func(trackers ...string) tea.Cmd {
		refresh(trackers...)
		return func() tea.Msg { return refreshedMsg{failed: []string{"merge-queue"}} }
	}
	m.now = m.now.Add(61 * time.Second)
	drain(m, m.rowsBehind())
	if times() != n+1 {
		t.Errorf("put off, then dropped: %q", s.reran)
	}
	m.refresh = refresh
	tick()
	if times() != n+2 {
		t.Errorf("failed, then dropped: %q", s.reran)
	}
	tick()
	if times() != n+2 {
		t.Errorf("caught up, rerun again: %q", s.reran)
	}
}

// Tab lines are built once while only the clock and spinner tick; a minute,
// or any other change, rebuilds them.
func TestTabLinesCached(t *testing.T) {
	m, _ := demoModel(t)
	m.now = m.now.Truncate(time.Minute)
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
	m.tabLines("pr:a#1", tabActivity, 80, build)
	m.Update(clockMsg(m.now.Add(time.Minute)))
	lines()
	if built != 4 {
		t.Errorf("built %d times, want 4 (a message, another tab, a minute)", built)
	}
}

func TestFetchDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	m.selected().Session, m.selected().Agent = "1", "done"
	m.selected().SetLevel(board.Done)
	drain(m, m.fetchDetails())
	if m.shownTab() != tabAgent || s.times("github_pr_details") > 0 {
		t.Fatal("fetched for the Agent tab")
	}
	press(m, "ctrl+tab")
	if s.last(s.called) != "github_pr_details acme/api 4133" {
		t.Fatalf("called %q", s.called)
	}
	v := m.View()
	wantIn(t, v, "Overview │ "+ui.PickDigits[0].Glyph, " Activity │ ", "rspec", "(not counted)", "1 skipped")
	if strings.Index(v, "rspec") > strings.Index(v, "build") {
		t.Error("failing check not first")
	}
	tab := m.tab
	press(m, "2", "2")
	wantIn(t, m.View(), "Activity │ "+ui.PickDigits[0].Glyph)
	m.setTab(tab)
	calls := len(s.called)
	showTab(m, tabActivity)
	if v := m.View(); !strings.Contains(v, "…") && !strings.Contains(v, "b.rb:12") || !strings.Contains(v, "2 more on GitHub") {
		t.Errorf("thread not shown:\n%s", v)
	}
	if len(s.called) != calls {
		t.Fatalf("fetched again: %q", s.called[calls:])
	}

	press(m, "r")
	if s.last(s.called) != "github_pr_details acme/api 4133" || len(s.called) == calls {
		t.Fatalf("r: not fetched again: %q", s.called)
	}

	s.replies["github_pr_details"] = "!HTTP 502"
	delete(m.details, "pr:acme/web#981")
	pick(t, m, "#981")
	showTab(m, tabMain)
	if !strings.Contains(m.View(), "Could not fetch it from GitHub: HTTP 502") {
		t.Error("failure not told")
	}
}

// The demo fills every pull request's tabs, fetching none; its repos are
// made up.
func TestDemoDetails(t *testing.T) {
	m, s := demoModel(t)
	for _, r := range m.visible {
		if key := detailKey(r); key != "" && m.details[key] == nil {
			t.Errorf("%s: no demo details", r.Label())
		}
	}
	for range m.visible {
		for _, tab := range []int{tabMain, tabActivity, tabMain} { // the diff: none in the demo
			showTab(m, tab)
		}
		press(m, "j")
	}
	if len(s.called) > 0 {
		t.Fatalf("fetched: %q", s.called)
	}
}

// A pull request's other checkout fetches the same details as its row.
func TestChildDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	delete(m.details, "pr:acme/api#4127")
	pick(t, m, "api-4")
	drain(m, m.fetchDetails())
	if m.shownTab() != tabMain || s.last(s.called) != "github_pr_details acme/api 4127" {
		t.Fatalf("called %q", s.called)
	}
	if v := m.View(); !strings.Contains(v, "rspec") || strings.Contains(v, "fetching it from GitHub") {
		t.Errorf("its pull request's checks not shown:\n%s", v)
	}

}

// Pushes by the same author, close in time, share an event, each a branch under it;
// apart, events apart. A force-push has no stop.
func TestActivityPushes(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	d := &detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{ID: "c1", Author: "dave", Body: "Between the pushes", At: now.Add(-2 * time.Hour)}},
		History: []pullrequest.Pushed{
			{Kind: "commit", Oid: "aaa1111", Headline: "Start it", Author: "ada", At: now.Add(-3 * time.Hour)},
			{Kind: "commit", Oid: "bbb2222", Headline: "Test it", Author: "ada", At: now.Add(-3*time.Hour + time.Minute)},
			{Kind: "force", Oid: "ccc3333", Before: "bbb2222", Author: "ada", At: now.Add(-90 * time.Minute)},
			{Kind: "commit", Oid: "ddd4444", Headline: "Fix it", Author: "ada", At: now.Add(-time.Hour)},
		}}}
	lines, stops := activityStops(d, 80, now, time.Time{}, "")
	v := plainText(lines)
	inOrder(t, v, glyphs.BulletTie+" ada pushed 2 commits · 2h ago", "\n  ├─"+glyphs.BulletEnd+" aaa1111 Start it", "\n  ╰─"+glyphs.BulletEnd+" bbb2222 Test it", "╭",
		"dave commented", "Between the pushes", glyphs.Bullet+" ada force-pushed bbb2222 → ccc3333", "\n\n",
		glyphs.BulletTie+" ada pushed a commit · 1h ago", "\n  ╰─"+glyphs.BulletEnd+" ddd4444 Fix it")
	if len(stops) != 1 || stops[0].key != "c1" {
		t.Errorf("stops: %+v", stops)
	}
}

// An author's pushes with nothing between them: one event, when on each commit,
// whole however long its title. Another's push, a comment, a force-push part them
func TestActivityPushesJoined(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	commit := func(oid, headline, author string, hours int) pullrequest.Pushed {
		return pullrequest.Pushed{Kind: "commit", Oid: oid, Headline: headline, Author: author, At: now.Add(-time.Duration(hours) * time.Hour)}
	}
	d := &detail{Details: pullrequest.Details{Comments: []pullrequest.Comment{{ID: "c1", Author: "dave", Body: "Between the pushes", At: now.Add(-150 * time.Minute)}},
		History: []pullrequest.Pushed{
			commit("aaa1111", "Start it", "ada", 9),
			commit("bbb2222", strings.Repeat("long ", 30), "ada", 8),
			commit("ccc3333", "Test it", "ada", 7),
			commit("ddd4444", "Help", "dave", 6),
			commit("eee5555", "Fix it", "ada", 5),
			commit("fff6666", "Name it", "ada", 3),
			commit("abc7777", "Answer", "ada", 2),
			{Kind: "force", Oid: "abd8888", Before: "abc7777", Author: "ada", At: now.Add(-time.Hour)},
		}}}
	lines, _ := activityStops(d, 80, now, time.Time{}, "")
	v := plainText(lines)
	inOrder(t, v, "ada pushed 3 commits\n", "├─"+glyphs.BulletEnd+" aaa1111 Start it · 9h ago\n", "├─"+glyphs.BulletEnd+" bbb2222 long", "… · 8h ago\n", "╰─"+glyphs.BulletEnd+" ccc3333 Test it · 7h ago\n",
		"dave pushed a commit · 6h ago\n", "ddd4444 Help\n",
		"ada pushed 2 commits\n", "eee5555 Fix it · 5h ago\n", "fff6666 Name it · 3h ago\n", "Between the pushes",
		"ada pushed a commit · 2h ago\n", "abc7777 Answer\n", "force-pushed abc7777 → abd8888 · 1h ago")
	for _, l := range lines {
		if ui.Width(l) > 80 {
			t.Errorf("too wide: %q", l)
		}
	}
}

// A force-push has the commits it brought under it, whoever wrote them; not
// those from before, nor any once a later one replaced them.
func TestActivityForcePushes(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ago := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	d := &detail{Details: pullrequest.Details{History: []pullrequest.Pushed{
		{Kind: "commit", Oid: "aaa1111", Headline: "Start it", Author: "ada", At: ago(300)},
		{Kind: "force", Oid: "eee5555", Before: "fff6666", Author: "ada", At: ago(240)},
		{Kind: "commit", Oid: "bbb2222", Headline: "Test it", Author: "dave", At: ago(181)},
		{Kind: "commit", Oid: "ccc3333", Headline: "Fix it", Author: "ada", At: ago(181)},
		{Kind: "force", Oid: "ccc3333", Before: "eee5555", Author: "ada", At: ago(180)},
		{Kind: "commit", Oid: "ddd4444", Headline: "Name it", Author: "ada", At: ago(179)},
	}}}
	lines, _ := activityStops(d, 80, now, time.Time{}, "")
	v := plainText(lines)
	inOrder(t, v, "ada pushed a commit · 5h ago", "\n  ╰─"+glyphs.BulletEnd+" aaa1111 Start it", "force-pushed fff6666 → eee5555 · 4h ago\n\n",
		"ada force-pushed eee5555 → ccc3333 · 3h ago", "\n  ├─"+glyphs.BulletEnd+" bbb2222 Test it", "\n  ╰─"+glyphs.BulletEnd+" ccc3333 Fix it",
		"ada pushed a commit", "\n  ╰─"+glyphs.BulletEnd+" ddd4444 Name it")
	if strings.Contains(v, "╭") || strings.Count(v, "\n\n") != 3 {
		t.Errorf("not 4 events, unboxed:\n%s", v)
	}
}

// Reviews, their threads (each with the code it's on) and the comments
// follow, oldest first; a resolved thread sits on a line.
func TestActivity(t *testing.T) {
	m, _ := demoModel(t)
	v := plainText(activityTab(m.details["pr:acme/api#4127"], 100, m.now, time.Time{}))
	order := []string{"carol reviewed", "backfill.rb:12  resolved · 3 comments · Batch this", "bob changes requested", "├", "Rounding belongs to the currency", "├", "money.rb:30-31", "▎ 30 │ +   exponent = currency.exponent", "▎ 31 │ +   amount.round(exponent)",
		"▎ ╭─", "▎ │ " + glyphs.GitHub + " open · bob · 5h ago", "▎ ├─", "▎ │ Shouldn't this live", "Suggested change", "- exponent = currency.exponent", "- amount.round(exponent)", "+ currency.round(amount)",
		"▎ ├─", "▎ │ " + glyphs.Reply + " alice", "Fair: moving it", "▎ ╰─", "dave commented", "├", "Deploying this", "erin approved"}
	inOrder(t, v, order...)
	if strings.Count(v, "bob") != 2 || strings.Contains(v, "▌") {
		t.Errorf("its author not on its state's line, or a mark not its bar:\n%s", v)
	}
	// One acknowledged: still shown, marked
	d := *m.details["pr:acme/api#4127"]
	d.Comments = []pullrequest.Comment{{Author: "dave", Body: "Deploying this needs the rates refreshed first", At: m.now, Acked: true}}
	if v := plainText(activityTab(&d, 100, m.now, time.Time{})); !regexp.MustCompile(`dave commented · .* acknowledged`).MatchString(v) ||
		!strings.Contains(v, "Deploying this") {
		t.Errorf("acknowledged comment not shown, marked:\n%s", v)
	}
	// My pending review's threads come last, each a draft; a draft reply in
	// another's thread is marked; neither counts as unresolved.
	d = *m.details["pr:acme/api#4127"]
	d.Threads = append(slices.Clone(d.Threads),
		pullrequest.Thread{Path: "fx.rb", Line: 3, Author: "me", Body: "Why not cache it?", At: m.now, Review: "mine", Draft: true},
		pullrequest.Thread{Path: "fx.rb", Line: 9, Author: "me", Body: "Typo", At: m.now, Review: "mine", Draft: true})
	d.Threads[0].Comments = append(slices.Clone(d.Threads[0].Comments), pullrequest.Comment{Author: "me", Body: "Agreed", At: m.now, Draft: true, Mine: true})
	v = plainText(activityTab(&d, 100, m.now, time.Time{}))
	inOrder(t, v, "bob changes requested", glyphs.Reply+" me", "draft", "Agreed", "me pending review", "fx.rb:3", "draft", "Why not cache it?", "fx.rb:9", "draft", "Typo")
	if unresolved(d.Threads) != unresolved(m.details["pr:acme/api#4127"].Threads) || drafts(d.Threads) != 3 {
		t.Errorf("drafts counted unresolved (%d), or not as such (%d)", unresolved(d.Threads), drafts(d.Threads))
	}
	// Its tab marked (the pencil first), their count after the unresolved,
	// in parens
	m.details["pr:acme/api#4127"] = &d
	pick(t, m, "#4127")
	if want := glyphs.DraftComment + " Activity │" + m.talkCount(m.selected()) + "(3)"; !shown(m, want) {
		t.Errorf("no %q in its tabs:\n%s", want, screen(m))
	}
	quiet(m, "pr:acme/api#4127")
	showTab(m, tabActivity)
	if want := glyphs.DraftComment + " Activity │" + ui.PillCount(unresolved(d.Threads)) + "(3)"; !shown(m, want) {
		t.Errorf("no %q in its tabs:\n%s", want, screen(m))
	}
	var long []string
	for i := range 20 {
		long = append(long, fmt.Sprintf("Paragraph %d.", i))
	}
	th := pullrequest.Thread{Path: "a.rb", Line: 2, Author: "bob", Body: strings.Join(long, "\n\n"), At: m.now, Hunk: []string{"@@ -1,2 +1,2 @@", "+x"},
		Comments: []pullrequest.Comment{{Author: "alice", Body: strings.Join(long, "\n\n"), At: m.now}}}
	lines, _ := threadLinesStops(thread{Thread: th}, 100, m.now, time.Time{})
	v = plainText(lines)
	if strings.Count(v, "Paragraph 19.") != 2 || strings.Contains(v, "…") {
		t.Errorf("comments clipped:\n%s", v)
	}
	if strings.TrimRight(ansi.Strip(lines[1]), " ") != "▎ + x" || !strings.HasPrefix(ansi.Strip(lines[2]), "▎ ╭─") ||
		!strings.HasPrefix(ansi.Strip(lines[3]), "▎ │ "+glyphs.GitHub+" open · bob") || !strings.HasPrefix(ansi.Strip(lines[4]), "▎ ├─") ||
		!strings.HasPrefix(ansi.Strip(lines[len(lines)-1]), "▎ ╰─") {
		t.Errorf("not the code under where it is, then its state and author:\n%s", strings.Join(lines[:6], "\n"))
	}
	if !regexp.MustCompile(`Paragraph 19\. *│\n▎ ├─+┤\n▎ │ ` + glyphs.Reply + ` alice`).MatchString(v) {
		t.Errorf("a reply not ruled apart in the card, its author atop, the bar along:\n%s", v)
	}
	d = *m.details["pr:acme/api#4127"]
	d.Comments = []pullrequest.Comment{{Author: "dave", Body: strings.Join(long, "\n\n"), At: m.now}}
	if v := plainText(activityTab(&d, 100, m.now, time.Time{})); !strings.Contains(v, "Paragraph 19.") {
		t.Errorf("a comment clipped:\n%s", v)
	}
	if got := cleanBody("Two nits.\n\n---\n_Was this review helpful? Please 👍 or 👎_"); got != "Two nits." {
		t.Errorf("footer kept: %q", got)
	}
	if got := cleanBody("A rule\n\n---\n\nthen more"); got != "A rule\n\n---\n\nthen more" {
		t.Errorf("not a footer, cut: %q", got)
	}
}

// A pull request's reviewers, from a real one, renamed.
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

// Teams first (code owners first), with those reviewing on their behalf;
// then people, bots last
func TestReviewers(t *testing.T) {
	d, err := parseDetails([]byte(prReviewers), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(rs []pullrequest.Reviewer, in string)
	walk = func(rs []pullrequest.Reviewer, in string) {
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
	wantIn(t, text, "Approvals", glyphs.LinkLast, "code owner", "older commit", "asked again", "review-bot (bot)", "Checks 1 passed")
	for _, l := range lines {
		if n := ui.Width(l); n > 70 {
			t.Errorf("%d wide: %q", n, l)
		}
	}
	for _, l := range lines { // a code owner: its shield, not its state's glyph
		if strings.Contains(l, "code owner") && !strings.Contains(l, glyphs.CodeOwner) {
			t.Errorf("a code owner without its shield: %q", l)
		}
	}
	if !strings.Contains(lines[1], "Approvals 1 still required") || !strings.Contains(lines[4], glyphs.LinkLast) ||
		!strings.Contains(lines[4], "steven") {
		t.Errorf("approvals, then steven under Accounting:\n%s", text)
	}
}

// Details prefetch behind the list a few at a time, the view's rows first,
// never the static demo's.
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
		m.Update(detailMsg{key: first, id: first, d: &detail{}})
	} else {
		m.Update(ticketMsg{key: first, id: strings.TrimPrefix(first, "linear:"), d: &ticketDetail{}})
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

// Past the last prompt, the end; before the first, nothing. From within an
// answer, ß goes to its own
func TestPromptJump(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 140, 30)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	log := m.logs[r.Session]
	log.entries, log.width = nil, 0
	for _, p := range []string{"First", "Second", "Third"} {
		log.entries = append(log.entries, transcript.Entry{Kind: transcript.Prompt, Text: p},
			transcript.Entry{Kind: transcript.Text, Text: strings.Repeat("A line\n\n", 40) + "End of " + p})
	}
	m.setTab(tabAgent)
	press(m, "tab")
	atop := func(p string) bool {
		lines := strings.Split(screen(m), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, glyphs.Prompt+" "+p) })
		return at > 0 && strings.HasPrefix(lines[at-1], "╭") && strings.HasPrefix(lines[at+1], "├") && strings.Contains(lines[at+2], "\uf5ee A line")
	}
	if !strings.Contains(screen(m), "End of Third") {
		t.Fatalf("not at its end:\n%s", screen(m))
	}
	for i, c := range [][2]string{{"ß", "Third"}, {"ß", "Second"}, {"ß", "First"}, {"ß", "First"}, {"þ", "Second"}, {"þ", "Third"}} {
		press(m, c[0])
		if !atop(c[1]) {
			t.Fatalf("%d, %s: not on %s:\n%s", i, c[0], c[1], screen(m))
		}
	}
	press(m, "þ")
	if screen(m); m.scroll != 0 {
		t.Errorf("þ past the last: scroll %d, not the end", m.scroll)
	}
	press(m, "þ")
	if screen(m); m.scroll != 0 {
		t.Errorf("þ at the end: scroll %d", m.scroll)
	}
	press(m, "ß")
	screen(m)
	press(m, "ß")
	screen(m)
	press(m, "j", "j", "j", "j", "j")
	screen(m)
	if press(m, "ß"); !atop("Second") {
		t.Errorf("from within its answer:\n%s", screen(m))
	}
	press(m, "tab")
	screen(m)
	scroll, at := m.scroll, m.cursor
	press(m, "ß")
	if screen(m); m.cursor == at && m.scroll != scroll {
		t.Error("beside the list: scrolled")
	}
}

// Prompts a script sent (agent-pr's) show as recorded, whatever their
// wording; others as typed.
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

// Hidden reviews and comments are left out of what waits on me, answers and
// edits; folded in the Activity tab, why told, with how they begin (spam's
// not).
func TestActivityHidden(t *testing.T) {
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
	v := plainText(activityTab(d, 100, time.Now(), time.Time{}))
	wantIn(t, v, "bot reviewed", "hidden (outdated) · Old findings", "dave commented", "hidden (spam)", "a.rb:3  resolved · Here", "erin approved")
	if strings.Contains(v, "Spammy") {
		t.Errorf("spam shown:\n%s", v)
	}
}

// An approval, hidden or not: its glyph and whose it is lit, its border green,
// its edges scrolled past too
func TestActivityApproval(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	line := theme.Green.Faint(true)
	card := func(r pullrequest.Review) []string {
		d := &detail{}
		if r.Hidden != "" {
			d.Hidden = []pullrequest.Review{r}
		} else {
			d.Reviews = []pullrequest.Review{r}
		}
		return activityTab(d, 80, time.Now(), time.Time{})
	}
	for _, why := range []string{"", "resolved"} {
		got := card(pullrequest.Review{ID: "R1", Author: "erin", State: "APPROVED", Body: "Fine by me", Hidden: why})
		for _, want := range []string{theme.Green.Render(glyphs.Approved + " "), theme.Cyan.Render("erin")} {
			if !strings.Contains(got[1], want) {
				t.Errorf("hidden %q: no %q in %q", why, want, got[1])
			}
		}
		for _, l := range got {
			if !strings.HasPrefix(l, ui.SGR(line)) {
				t.Errorf("hidden %q: its border: %q", why, l)
			}
		}
		if edge := ui.Torn(append(got, got...), 3, 3, 80); !strings.HasPrefix(edge[0], ui.SGR(line)) || !strings.HasPrefix(edge[len(edge)-1], ui.SGR(line)) {
			t.Errorf("hidden %q: its edges, torn: %q", why, edge)
		}
	}
	if got := card(pullrequest.Review{ID: "R1", Author: "erin", State: "COMMENTED", Body: "Hm", Hidden: "resolved"}); strings.Contains(got[1], theme.Cyan.Render("erin")) || strings.HasPrefix(got[0], ui.SGR(line)) {
		t.Errorf("a comment's: %q", got)
	}
}

// Quiet ones (by one muted, a bot with nothing to say): a dimmed line each,
// with how they begin, in full once opened; nothing waiting on me. Hidden on
// GitHub, then shown again there: quiet still
func TestActivityQuiet(t *testing.T) {
	raw := `{"discussion_reviews":[
	  {"id":"R1","author":"robot","bot":true,"state":"COMMENTED","body":"✅ No issues found.\n\nRead in 3s","at":"2026-12-16T10:00:00Z","quiet":true},
	  {"id":"R2","author":"noisy","bot":true,"state":"COMMENTED","body":"","at":"2026-12-16T10:00:00Z","quiet":true}],
	 "conversation":[{"id":"C1","author":"noisy","bot":true,"at":"2026-12-16T12:00:00Z","quiet":true,
	  "body":"<!-- linkback -->\n<details>\n<summary><a href=\"https://example.com/X-1\">X-1 Round totals half to even, once and for all</a></summary>\n<p>\n\n## Context\n\nLong story\n</p>\n</details>"}]}`
	d, err := parseDetails([]byte(raw), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Reviews)+len(d.Comments) != 0 || talkWaits(d, false) || talkWaits(d, true) {
		t.Errorf("waiting on me: %+v", d)
	}
	tab := func(open string) (string, []stop) {
		lines, stops := activityStops(d, 100, time.Now(), time.Time{}, open)
		return plainText(lines), stops
	}
	v, stops := tab("")
	wantIn(t, v, "robot reviewed", " · ✅ No issues found. Read in 3s", "noisy commented", " · X-1 Round totals half to even, once and for all")
	if strings.Contains(v, "Long story") || strings.Contains(v, "hidden") || len(stops) != 2 || strings.Count(v, "\n") != 5 {
		t.Errorf("not a line each (%d stops):\n%s", len(stops), v)
	}
	v, _ = tab("R1")
	wantIn(t, v, "│ Read in 3s", "X-1 Round totals half to even, once and for all")
	hide(d, "R1", "outdated")
	if v, stops = tab(""); !strings.Contains(v, "hidden (outdated)") || !stops[0].hidden {
		t.Errorf("hidden:\n%s", v)
	}
	unhide(d, "R1")
	if v, stops = tab(""); strings.Contains(v, "hidden") || stops[0].hidden || len(d.Hidden) != 3 || len(d.Reviews) != 0 {
		t.Errorf("shown again: %+v\n%s", d.Hidden, v)
	}
}

// How a folded comment begins: its first line, a short one with the next; a
// long path cut to leave it half the line
func TestBegins(t *testing.T) {
	for body, want := range map[string]string{
		"": "", "<!-- mark -->": "", "Fixed": " · Fixed",
		"This guard only protects this one endpoint.\n\nMore":        " · This guard only protects this one endpoint.",
		"🟡 **Suggestion** `[Backend Testing]`\n\nThis check repeats": " · 🟡 Suggestion [Backend Testing] This check repeats",
	} {
		if got := begins(body); got != want {
			t.Errorf("%q: %q, want %q", body, got, want)
		}
	}
	th := pullrequest.Thread{ID: "T1", Path: strings.Repeat("deep/", 20) + "invoice.rb", Line: 3, Resolved: true, Body: "This guard only protects this one endpoint."}
	lines, _ := threadLinesStops(thread{Thread: th}, 80, time.Now(), time.Time{})
	if l := plainText(lines); len(lines) != 1 || ui.Width(l) > 80 || !strings.HasPrefix(l, "…") || !strings.Contains(l, "/invoice.rb:3  resolved · This guard only") {
		t.Errorf("a long path: %q", l)
	}
	th.Path = "invoice.rb"
	if lines, _ = threadLinesStops(thread{Thread: th}, 80, time.Now(), time.Time{}); plainText(lines) != "invoice.rb:3  resolved · This guard only protects this one endpoint." {
		t.Errorf("a short one: %q", plainText(lines))
	}
}
