package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/source"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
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
		_, cmd := m.Update(detailMsg{key: key, d: d})
		drain(m, cmd)
	}
	times := func() (n int) {
		for _, l := range s.reran {
			n += b2i(l == rerun)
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
		want := n + b2i(step.what != "the same")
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
	d := &detail{Comments: []comment{{ID: "c1", Author: "dave", Body: "Between the pushes", At: now.Add(-2 * time.Hour)}},
		History: []pushed{
			{Kind: "commit", Oid: "aaa1111", Headline: "Start it", Author: "ada", At: now.Add(-3 * time.Hour)},
			{Kind: "commit", Oid: "bbb2222", Headline: "Test it", Author: "ada", At: now.Add(-3*time.Hour + time.Minute)},
			{Kind: "force", Oid: "ccc3333", Before: "bbb2222", Author: "ada", At: now.Add(-90 * time.Minute)},
			{Kind: "commit", Oid: "ddd4444", Headline: "Fix it", Author: "ada", At: now.Add(-time.Hour)},
		}}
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
	commit := func(oid, headline, author string, hours int) pushed {
		return pushed{Kind: "commit", Oid: oid, Headline: headline, Author: author, At: now.Add(-time.Duration(hours) * time.Hour)}
	}
	d := &detail{Comments: []comment{{ID: "c1", Author: "dave", Body: "Between the pushes", At: now.Add(-150 * time.Minute)}},
		History: []pushed{
			commit("aaa1111", "Start it", "ada", 9),
			commit("bbb2222", strings.Repeat("long ", 30), "ada", 8),
			commit("ccc3333", "Test it", "ada", 7),
			commit("ddd4444", "Help", "dave", 6),
			commit("eee5555", "Fix it", "ada", 5),
			commit("fff6666", "Name it", "ada", 3),
			commit("abc7777", "Answer", "ada", 2),
			{Kind: "force", Oid: "abd8888", Before: "abc7777", Author: "ada", At: now.Add(-time.Hour)},
		}}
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
	d := &detail{History: []pushed{
		{Kind: "commit", Oid: "aaa1111", Headline: "Start it", Author: "ada", At: ago(300)},
		{Kind: "force", Oid: "eee5555", Before: "fff6666", Author: "ada", At: ago(240)},
		{Kind: "commit", Oid: "bbb2222", Headline: "Test it", Author: "dave", At: ago(181)},
		{Kind: "commit", Oid: "ccc3333", Headline: "Fix it", Author: "ada", At: ago(181)},
		{Kind: "force", Oid: "ccc3333", Before: "eee5555", Author: "ada", At: ago(180)},
		{Kind: "commit", Oid: "ddd4444", Headline: "Name it", Author: "ada", At: ago(179)},
	}}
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
	d.Comments = []comment{{Author: "dave", Body: "Deploying this needs the rates refreshed first", At: m.now, Acked: true}}
	if v := plainText(activityTab(&d, 100, m.now, time.Time{})); !regexp.MustCompile(`dave commented · .* acknowledged`).MatchString(v) ||
		!strings.Contains(v, "Deploying this") {
		t.Errorf("acknowledged comment not shown, marked:\n%s", v)
	}
	// My pending review's threads come last, each a draft; a draft reply in
	// another's thread is marked; neither counts as unresolved.
	d = *m.details["pr:acme/api#4127"]
	d.Threads = append(slices.Clone(d.Threads),
		thread{Path: "fx.rb", Line: 3, Author: "me", Body: "Why not cache it?", At: m.now, Review: "mine", Draft: true},
		thread{Path: "fx.rb", Line: 9, Author: "me", Body: "Typo", At: m.now, Review: "mine", Draft: true})
	d.Threads[0].Comments = append(slices.Clone(d.Threads[0].Comments), comment{Author: "me", Body: "Agreed", At: m.now, Draft: true, Mine: true})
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
	th := thread{Path: "a.rb", Line: 2, Author: "bob", Body: strings.Join(long, "\n\n"), At: m.now, Hunk: []string{"@@ -1,2 +1,2 @@", "+x"},
		Comments: []comment{{Author: "alice", Body: strings.Join(long, "\n\n"), At: m.now}}}
	lines, _ := threadLinesStops(th, 100, m.now, time.Time{})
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
	d.Comments = []comment{{Author: "dave", Body: strings.Join(long, "\n\n"), At: m.now}}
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

// Those not counted come after the others of their state.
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
	for _, l := range checksParts(d, 76)[0][2:] {
		if f := strings.Fields(l); len(f) > 1 {
			got = append(got, f[1]) // the check's glyph, its name
		}
	}
	want := "rspec optional-red lint security-scan"
	if strings.Join(got, " ") != want {
		t.Errorf("order %q, want %q", strings.Join(got, " "), want)
	}
}

// In the merge queue, the merge group's checks come first, under a heading;
// their failures count, the passing count is the pull request's own.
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
	showTab(m, tabMain)
	if s.last(s.called) != "github_pr_details acme/api 4133 abc123" {
		t.Fatalf("called %q", s.called)
	}
	d := m.details["pr:acme/api#4133"]
	if d == nil || len(d.Checks) != 4 || !d.Checks[0].Queue || d.Checks[2].Queue {
		t.Fatalf("checks: %+v", d)
	}
	v := m.View()
	order := []string{"Overview │ " + ui.PickDigits[0].Glyph, "In the merge queue 1 passed", "lockfile", "On the pull request 2 passed"}
	inOrder(t, v, order...)
	d.Checks[0].State = "SUCCESS"
	if n := checksCount(d.Checks); n != 0 {
		t.Errorf("all passing: count %d, want none", n)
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

// The approvals' bar has a segment per required approval, a code owner's
// missing too; all given, it says so, else how many are still required.
func TestApprovalBar(t *testing.T) {
	for _, c := range []struct{ given, required, owners, width int }{{1, 2, 0, 70}, {0, 3, 0, 40}, {3, 3, 0, 41},
		{1, 5, 0, 6}, {2, 1, 0, 10}, {3, 2, 1, 60}, {0, 0, 2, 30}} {
		l := approvalLines(c.given, c.required, c.owners, c.width)
		if n := ui.Width(l[1]); n != c.width {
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

// The checks' bar has a stretch per state (GitHub's order), as long as its
// share, with a gap between them and a cell at least each.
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
		if c.want != "" && ui.Width(bar) != c.width || strings.Join(got, " ") != c.want {
			t.Errorf("%d checks, %d skipped, %d wide: %q (%s)", len(c.checks), c.skipped, c.width, bar, strings.Join(got, " "))
		}
	}
}

// As GitHub's sidebar shows them: to the team asked just before them, if
// they're a member. Asked long after: to none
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

// Its description's thematic breaks rule across the card.
func TestOverviewTab(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	if v := screen(m); !strings.Contains(v, "Overview │ "+ui.PickDigits[0].Glyph) || strings.Contains(v, "Description") || strings.Contains(v, "Checks │") {
		t.Errorf("its tab, the only one of both:\n%s", v)
	}
	v := plainText(overviewTab(m.details["pr:acme/api#4127"], 80))
	checks, desc := strings.Index(v, "rspec"), strings.Index(v, "Round in the currency")
	if checks < 0 || desc < checks || strings.Contains(v, "## Changes") || strings.Count(v, "╭") != 1 {
		t.Errorf("not one card, its checks (at %d) then its description (at %d):\n%s", checks, desc, v)
	}
	none := plainText(overviewTab(&detail{}, 40))
	if lines := strings.Split(none, "\n"); len(lines) != 6 || !strings.Contains(lines[2], "No checks") || !strings.Contains(lines[4], "No description") {
		t.Errorf("none:\n%s", none)
	}
	ruled := plainText(ui.CardBox(descriptionLines(&detail{Description: "---\n\nabove\n\n---\n\nbelow\n\n---"}, 36), 40))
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

// Those passed are counted by the title, not listed (but shards, and by
// workflow); the others are.
func TestChecksPassed(t *testing.T) {
	text := func(checks ...check) string {
		return plainText(checksParts(&detail{Checks: checks}, 60)[0])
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
	if !strings.Contains(red, "1 passed") || strings.Contains(red, "lint") || !strings.Contains(red, "rspec") {
		t.Errorf("one failing:\n%s", red)
	}
}

// The lines add up to the title's counts.
func TestChecksByWorkflow(t *testing.T) {
	var checks []check
	add := func(workflow, state string, names ...string) {
		for _, n := range names {
			checks = append(checks, check{Name: n, State: state, Workflow: workflow})
		}
	}
	add("Tests", "SUCCESS", "Ruby tests (1)", "Lint", "Types", "Ruby tests (2)", "Browser tests (1)")
	add("Tests", "PENDING", "Browser tests (2)")
	add("Tests", "SKIPPED", "Report")
	add("App", "SKIPPED", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	add("Gems", "SUCCESS", "gate")
	add("Gems", "SKIPPED", "specs")
	add("Labels", "SKIPPED", "label")
	add("", "SUCCESS", "scan", "secrets")
	lines := strings.Split(plainText(checksParts(&detail{Checks: checks}, 50)[0]), "\n")
	var got []string
	for i, l := range lines {
		if n := ui.Width(l); n > 50 {
			t.Errorf("%d cells wide: %q", n, l)
		}
		if i != 1 { // the bar
			got = append(got, strings.Join(strings.Fields(l), " "))
		}
	}
	want := []string{"Checks 8 passed, 13 skipped", glyphs.Pending + " Browser tests 1/2", glyphs.Success + " Ruby tests 2/2",
		glyphs.Success + " Tests 2 passed 1 skipped", glyphs.Success + " Gems 1 passed 1 skipped", glyphs.Skipped + " App 10 skipped",
		glyphs.Success + " Others 2 passed 1 skipped"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if a, b := strings.Index(lines[4], "passed"), strings.Index(lines[7], "passed"); a != b {
		t.Errorf("not in columns:\n%s", strings.Join(lines, "\n"))
	}
}

// Past the most lines, the workflows with the fewest checks go with the
// others; a check with its own line never does.
func TestChecksCapped(t *testing.T) {
	for _, c := range []struct{ running, workflows, lines int }{
		{0, 15, 15}, {0, 16, 15}, {3, 12, 15}, {3, 20, 15}, {14, 5, 15}, {20, 5, 21},
	} {
		var checks []check
		for i := range c.running {
			checks = append(checks, check{Name: fmt.Sprintf("job-%d", i), State: "PENDING"})
		}
		passed, skipped := 0, 0
		for i := range c.workflows {
			for range i + 2 { // the first the smallest
				checks = append(checks, check{Name: "a", State: "SUCCESS", Workflow: fmt.Sprintf("wf-%d", i)})
				passed++
			}
			checks = append(checks, check{Name: "b", State: "SKIPPED", Workflow: fmt.Sprintf("wf-%d", i)})
			skipped++
		}
		text := plainText(checksParts(&detail{Checks: checks}, 60)[0])
		lines := strings.Split(text, "\n")[2:]
		if len(lines) != c.lines {
			t.Errorf("%+v: %d lines\n%s", c, len(lines), text)
		}
		if n := strings.Count(text, "job-"); n != c.running {
			t.Errorf("%+v: %d running listed", c, n)
		}
		folded := c.running+c.workflows > checksMost
		if strings.Contains(text, "Others") != folded || folded && strings.Contains(text, "wf-0 ") {
			t.Errorf("%+v: the smallest not folded\n%s", c, text)
		}
		for _, l := range lines {
			f := strings.Fields(l)
			for i, word := range f {
				n, _ := strconv.Atoi(f[max(i-1, 0)])
				switch word {
				case "passed":
					passed -= n
				case "skipped":
					skipped -= n
				}
			}
		}
		if passed != 0 || skipped != 0 {
			t.Errorf("%+v: off by %d passed, %d skipped\n%s", c, passed, skipped, text)
		}
	}
}

func TestChecksShards(t *testing.T) {
	checks := []check{
		{Name: "Ruby tests (1)", State: "PENDING", Running: true, Took: 2 * time.Minute},
		{Name: "Ruby tests (2)", State: "SUCCESS", Took: time.Minute},
		{Name: "Ruby tests (3)", State: "FAILURE", Took: time.Minute},
		{Name: "Ruby tests (10)", State: "PENDING", Running: true, Took: 5 * time.Minute},
		{Name: "Ruby tests (11)", State: "PENDING"},
		{Name: "Browser tests (1)", State: "PENDING"},
		{Name: "Browser tests (2)", State: "PENDING"},
		{Name: "Build (with assets)", State: "PENDING"},
		{Name: "Build (without assets)", State: "PENDING"},
		{Name: "Deploy (1)", State: "PENDING"},
		{Name: "Seeds (1)", State: "SUCCESS"},
		{Name: "Store tests (1)", State: "SUCCESS", Took: time.Minute},
		{Name: "Store tests (2)", State: "SUCCESS", Took: 3 * time.Minute},
		{Name: "Flaky tests (1)", State: "SUCCESS", Took: time.Minute},
		{Name: "Flaky tests (2)", State: "FAILURE", Took: 2 * time.Minute},
	}
	var got []string
	for _, l := range strings.Split(plainText(checksParts(&detail{Checks: checks}, 60)[0]), "\n")[2:] {
		if n := ui.Width(l); n > 60 {
			t.Errorf("%d cells wide: %q", n, l)
		}
		got = append(got, strings.Join(strings.Fields(l)[1:], " "))
	}
	want := []string{"Ruby tests (3) 1m", "Flaky tests (2) 2m", "Ruby tests 2/5 running 5m", "Browser tests 0/2",
		"Build (with assets)", "Build (without assets)", "Deploy (1)",
		"Store tests 2/2 3m", "Flaky tests 1/2 1m"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if checks[0].Name != "Ruby tests (1)" || checks[0].Shards != 0 {
		t.Errorf("the pull request's own checks changed: %+v", checks[0])
	}
}

func TestPaneHead(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	head := "│ " + gAudit + " │ #4127 " + r.Title
	press(m, "tab")
	tabsAt := func() ([]string, int) {
		lines := strings.Split(screen(m), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		for i, l := range lines {
			if strings.HasPrefix(l, "╭") {
				return lines, i - 1
			}
		}
		t.Fatalf("no tabs:\n%s", strings.Join(lines, "\n"))
		return nil, 0
	}
	for tab, under := range map[int]string{tabMain: "├", tabActivity: "╰", tabDiff: "╰"} {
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
	resize(m, 160, 16) // the card longer than the room
	showTab(m, tabMain)
	before, at := tabsAt()
	press(m, "j")
	after, _ := tabsAt()
	if !strings.Contains(after[at+3], "├┄") || !strings.Contains(after[at+3], "↑ 1 line ") || after[at+4] != before[at+5] {
		t.Errorf("scrolled:\n%s", strings.Join(after, "\n"))
	}
	resize(m, 30, 30)
	lines, at := tabsAt()
	var words []string
	for _, l := range lines[at+2:] {
		if !strings.HasPrefix(l, "│") {
			break
		}
		cells := strings.Split(strings.Trim(l, "│"), "│") // cells: its glyph's, its title's, its size's
		for _, c := range cells[:min(len(cells), 2)] {
			words = append(words, strings.Fields(c)...)
		}
	}
	if got := strings.Join(words, " "); got != gAudit+" #4127 "+r.Title+" (alice)" {
		t.Errorf("narrow: its title %q, not whole:\n%s", got, strings.Join(lines, "\n"))
	}
	for _, l := range lines[at+3:] { // its lines after the first: in from the glyph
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

// Whatever is fetched, and from wherever, is said alike: a blank line above,
// centered.
func TestLoadingAlike(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	said := func(what string) {
		t.Helper()
		listW, _ := m.panes()
		lines := strings.Split(screen(m), "\n")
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
	if !strings.Contains(head, theme.Dim.Render("(Hugo Ferrand)")) || !strings.Contains(head, theme.Bold.Render(" Round totals ")) {
		t.Errorf("not its creator dimmed after its title:\n%q", head)
	}
	wrapped := strings.Join(paneHead("", "INV-7", "Round totals", "Hugo Ferrand", "", 30), "\n")
	if !strings.Contains(wrapped, theme.Dim.Render("(Hugo")) || !strings.Contains(wrapped, theme.Dim.Render("Ferrand)")) {
		t.Errorf("wrapped, not its creator dimmed on both lines:\n%s\n%q", ansi.Strip(wrapped), wrapped)
	}
	if none := plainText(paneHead("", "INV-7", "Round totals", "", "", 60)); strings.Contains(none, "(") {
		t.Errorf("no creator, parens:\n%s", none)
	}
}

// The latest prompt pins atop a card too tall for the window, once; the
// pane's head is its title alone.
func TestPromptPinnedInPane(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 140, 40)
	r := m.visible[pickKey(t, m, "pr:acme/api#4127")]
	log := m.logs[r.Session]
	view := func(answer string) (string, []string, int) {
		t.Helper()
		log.entries = []transcript.Entry{{Kind: transcript.Prompt, Text: "Round the totals"}, {Kind: transcript.Text, Text: answer}}
		log.width = 0
		m.setTab(tabAgent)
		v := screen(m)
		lines := strings.Split(v, "\n")
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "#4127 Round invoice totals") })
		if at < 0 || strings.Count(v, gPrompt+" Round the totals") != 1 {
			t.Fatalf("no head, or not its prompt once:\n%s", v)
		}
		return v, lines, at
	}
	v, lines, at := view("Done")
	if !strings.Contains(lines[at+1], "╰───┴─") || !strings.Contains(lines[at+2], "╭──") || !strings.Contains(lines[at+3], gPrompt+" Round") ||
		!strings.Contains(lines[at+4], "├──") || !strings.Contains(lines[at+5], "\uf5ee Done") {
		t.Errorf("not on its card:\n%s", v)
	}
	v, lines, at = view(strings.Repeat("A line\n\n", 60) + "The end")
	if !strings.Contains(lines[at+2], "↑ ") || !strings.Contains(lines[at+3], gPrompt+" Round") || !strings.Contains(lines[at+4], "├──") ||
		!strings.Contains(v, "The end") {
		t.Errorf("not pinned:\n%s", v)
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
		at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, gPrompt+" "+p) })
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

// A prompt scrolled out of sight is pinned atop, its answer cut to 3 lines
// at most with …; what's under it stays where it was.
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
			window := ui.Torn(full[start:start+room:start+room], start, len(full)-start-room, width)
			got, _ := stickyPrompt(full, start, window, width)
			if len(got) != room {
				t.Fatalf("at %d: %d lines", start, len(got))
			}
			for _, l := range got {
				if ui.Width(l) != width {
					t.Errorf("at %d: %q, %d wide", start, ansi.Strip(l), ui.Width(l))
				}
			}
			head := ansi.Strip(got[1])
			if strings.Join(got, "\n") == strings.Join(window, "\n") {
				continue
			}
			n := slices.IndexFunc(got, func(l string) bool { return strings.HasPrefix(ansi.Strip(l), "├") })
			if n < 2 || n > 1+pinnedPromptLines || !strings.Contains(ansi.Strip(got[0]), "↑ "+itoa(start)) ||
				strings.Join(got[n+1:], "\n") != strings.Join(window[n+1:], "\n") {
				t.Errorf("at %d:\n%s", start, plainText(got))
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
		if lines, _ := stickyPrompt(full, end, full[end:], width); !strings.Contains(ansi.Strip(lines[1]), gPrompt+" second") {
			t.Errorf("at its end, not pinned: %q", ansi.Strip(lines[1]))
		}
	}
	card := ui.CardBox(append(append(cancelledAfter(ui.Wrap(gPrompt+strings.Repeat(" word", 40), width-4, theme.Bold), width-4, theme.Bold), ui.CardRule),
		strings.Split(strings.Repeat("x\n", 20), "\n")...), width)
	if got, _ := stickyPrompt(card, 12, card[12:24], width); !strings.Contains(ansi.Strip(got[3]), "…"+cancelled) || ui.Width(got[3]) != width {
		t.Errorf("cancelled not told: %q", ansi.Strip(got[3]))
	}
	if got, _ := stickyPrompt(card, 1, card[1:13], width); strings.Join(got, "") != strings.Join(card[1:13], "") {
		t.Error("a long prompt in sight still, pinned")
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
	card := func(r review) []string {
		d := &detail{}
		if r.Hidden != "" {
			d.Hidden = []review{r}
		} else {
			d.Reviews = []review{r}
		}
		return activityTab(d, 80, time.Now(), time.Time{})
	}
	for _, why := range []string{"", "resolved"} {
		got := card(review{ID: "R1", Author: "erin", State: "APPROVED", Body: "Fine by me", Hidden: why})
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
	if got := card(review{ID: "R1", Author: "erin", State: "COMMENTED", Body: "Hm", Hidden: "resolved"}); strings.Contains(got[1], theme.Cyan.Render("erin")) || strings.HasPrefix(got[0], ui.SGR(line)) {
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
	th := thread{ID: "T1", Path: strings.Repeat("deep/", 20) + "invoice.rb", Line: 3, Resolved: true, Body: "This guard only protects this one endpoint."}
	lines, _ := threadLinesStops(th, 80, time.Now(), time.Time{})
	if l := plainText(lines); len(lines) != 1 || ui.Width(l) > 80 || !strings.HasPrefix(l, "…") || !strings.Contains(l, "/invoice.rb:3  resolved · This guard only") {
		t.Errorf("a long path: %q", l)
	}
	th.Path = "invoice.rb"
	if lines, _ = threadLinesStops(th, 80, time.Now(), time.Time{}); plainText(lines) != "invoice.rb:3  resolved · This guard only protects this one endpoint." {
		t.Errorf("a short one: %q", plainText(lines))
	}
}

// Wide enough, the Overview tab puts reviews and checks side by side;
// narrower, or with no reviews, one under the other.
func TestOverviewColumns(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 300, 40)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	d := m.details["pr:acme/api#4127"]
	lines := strings.Split(plainText(overviewTab(d, 2*columnMin+7)), "\n")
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
	narrow := plainText(overviewTab(d, 2*columnMin+6))
	if strings.Contains(narrow, "┬") || strings.Index(narrow, "Checks") < strings.Index(narrow, "Approvals") {
		t.Errorf("narrow: not one under the other:\n%s", narrow)
	}
	alone := plainText(overviewTab(&detail{Checks: d.Checks}, 200))
	if strings.Contains(alone, "┬") {
		t.Errorf("no reviews: in columns:\n%s", alone)
	}
	// In its pane: the edge joined to the head's bottom (┼ under its size's
	// cell, ┬ else)
	view := screen(m)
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
