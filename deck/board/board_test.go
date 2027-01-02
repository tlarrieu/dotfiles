package board

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/settings"
	"deck/source"
)

// records: header-and-lines text, as the trackers print them
func records(header string, lines ...string) []source.Record {
	return source.Parse([]byte("#" + header + "\n" + strings.Join(lines, "\n")))
}

const mineHeader = "kind\trepo\tnumber\tposition\tstate\ttime\tadditions\tdeletions\tauto\turl\tqueue_url\ttitle\tenqueued_at\tci\treview\tthreads\tcomments\tbranch\tqueue_ci\tqueue_commit\thead\tteams\tteam_approved"
const reviewHeader = "at\trepo\tnumber\tauthor\tadditions\tdeletions\turl\ttitle\tci\tthreads\tcomments\tteam\tposition"
const workHeader = "repo\tclone\tbranch\tworktree\tupstream\tahead\tchanges\tagent\tkept\ttime\tlines\tof\ttip\tredone"
const agentHeader = "started\tstate\tsince\tsession\tproject\tpr\tsubagents"

func tab(fields ...string) string { return strings.Join(fields, "\t") }

func find(t *testing.T, rows []*Row, key string) *Row {
	t.Helper()
	for _, r := range rows {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("no row %s", key)
	return nil
}

func keys(rows []*Row) string {
	var k []string
	for _, r := range rows {
		k = append(k, r.Key)
	}
	return strings.Join(k, " ")
}

func TestBuild(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ago := func(d time.Duration) string { return itoa64(now.Add(-d).Unix()) }
	in := Inputs{
		Now: now,
		Mine: records(mineHeader,
			tab("other", "o/api", "10", "-", "DRAFT", ago(time.Hour), "10", "0", "-", "u10", "q", "Draft one", "-", "SUCCESS", "DRAFT", "0", "0", "tl/abc-1/x", "-", "-", "h", "yes", "-"),
			tab("other", "o/api", "11", "-", "REVIEW_REQUIRED", ago(time.Hour), "300", "0", "-", "u11", "q", "Waiting", "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", "b11", "-", "-", "h", "yes", "-"),
			// Ready, no auto-merge: to queue
			tab("ready", "o/api", "12", "-", "-", "1000", "5", "0", "-", "u12", "q", "Ready", "-", "SUCCESS", "APPROVED", "0", "0", "b12", "-", "-", "h", "yes", "yes"),
			tab("queued", "o/api", "13", "2", "-", "600", "5", "0", "-", "u13", "q", "Queued", "-", "SUCCESS", "APPROVED", "0", "0", "b13", "PENDING", "-", "h", "yes", "yes"),
			tab("deployed", "o/api", "14", "-", "DEPLOYED", ago(time.Hour), "5", "0", "-", "u14", "q", "Shipped", "-", "SUCCESS", "APPROVED", "0", "0", "b14", "-", "-", "h", "-", "-"),
		),
		Reviews: records(reviewHeader,
			tab(ago(30*time.Hour), "o/api", "20", "bob", "500", "0", "u20", "Big", "SUCCESS", "0", "0", "-", "-"),
			tab(ago(time.Hour), "o/api", "21", "eve", "5", "0", "u21", "Small", "PENDING", "0", "0", "-", "-"),
			tab(ago(time.Hour), "o/api", "22", "dan", "5", "0", "u22", "Team's", "SUCCESS", "0", "0", "o/core", "7"),
		),
		Work: records(workHeader,
			tab("o/api", "/c/api", "tl/abc-1/x", "/c/api-agents/api-3", "yes", "0", "2", "s1", "-", ago(time.Minute), "12/3/5"),
			tab("o/api", "/c/api", "wip", "/c/api", "none", "1", "0", "-", "-", ago(time.Minute)),
		),
		Agents: records(agentHeader,
			tab("1", "running", ago(30*time.Second), "s1", "api-3", "o/api#10", "2"),
			tab("1", "attention", "-", "s2", "api-4", "-"),
		),
		AgentFiles: map[string]source.Record{
			"s1": {"root": "/c/api-agents/api-3"}, "s2": {"root": "/c/api-agents/api-4"},
		},
		ShortNames: map[string]string{"api": "a"},
		Titles:     map[string]string{"s2": "Flaky spec"},
		Worktrees:  map[string]Worktree{},
	}
	rows := Build(in)

	want := "agent:s2 local:/c/api:wip:/c/api pr:o/api#12 pr:o/api#10 pr:o/api#11 " +
		"pr:o/api#20 pr:o/api#21 pr:o/api#22 pr:o/api#13 pr:o/api#14"
	if got := keys(rows); got != want {
		t.Fatalf("order\n got %s\nwant %s", got, want)
	}

	agent := find(t, rows, "agent:s2")
	if agent.Project != "a-4" || agent.Title != "Flaky spec" || !agent.NeedsMe {
		t.Errorf("loose agent: %+v", agent)
	}

	draft := find(t, rows, "pr:o/api#10")
	if draft.Title != "Draft one" || draft.Author != "tl/abc-1" || draft.Agent != "running" || draft.Session != "s1" ||
		draft.Dir != "/c/api-agents/api-3" || draft.Changed != 2 || draft.Subagents != 2 || draft.Lines != (Lines{12, 3, 5}) || !draft.Tended || !draft.Draft {
		t.Errorf("head branch not joined: %+v", draft)
	}
	if draft.NeedsMe {
		t.Error("a draft an agent works on needs me")
	}

	if find(t, rows, "pr:o/api#11").NeedsMe {
		t.Error("waiting on reviewers needs me")
	}
	if r := find(t, rows, "pr:o/api#12"); !r.NeedsMe || r.Merge == nil || r.Merge.Queue != "out" {
		t.Errorf("ready to queue: %+v", r)
	} else if !r.Since.Equal(time.Unix(1000, 0)) {
		t.Errorf("ready to queue: since %v", r.Since)
	}
	q := find(t, rows, "pr:o/api#13")
	if q.Group != Shipping || find(t, rows, "pr:o/api#14").Group != Shipping {
		t.Error("queued, deployed: not in the deploy section")
	}
	if q.Review != "QUEUED" || q.CI != "PENDING" || q.QueuePos != 2 || q.ETA != 10*time.Minute {
		t.Errorf("queued: %+v", q)
	}
	if r := find(t, rows, "pr:o/api#20"); r.Tint != "red" || !r.NeedsMe {
		t.Errorf("a day-old review request: %+v", r)
	}
	team := find(t, rows, "pr:o/api#22")
	if team.NeedsMe || team.Review != "REVIEW_TEAM" || team.QueuePos != 7 {
		t.Errorf("team review: %+v", team)
	}
	// #21's CI pends: the author's turn first
	if find(t, rows, "pr:o/api#21").NeedsMe {
		t.Error("a review whose CI pends needs me")
	}
	if !team.Faded {
		t.Error("team review not faded")
	}
}

// An agent on a pull request, in a worktree off its head branch: a row under
// it, not one of its own.
func TestPlaces(t *testing.T) {
	in := Inputs{
		Now:  time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", "b10", "-", "-", "h", "yes", "-")),
		Agents: records(agentHeader,
			tab("1", "done", "-", "s1", "api-3", "o/api#10")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git", Branch: ""}},
	}
	rows := Build(in)
	if len(rows) != 2 || !rows[1].Child || rows[1].Session != "s1" || rows[1].Title != "detached HEAD" {
		t.Fatalf("rows: %s", keys(rows))
	}
	if !rows[1].NeedsMe || rows[1].URL != "u" || rows[1].Parent != rows[0] {
		t.Errorf("place: %+v", rows[1])
	}
}

// A backup of a pull request's branch: under it, unless checked out
func TestPlacesBackup(t *testing.T) {
	build := func(worktree, of string) []*Row {
		return Build(Inputs{
			Now:  time.Unix(1_800_000_000, 0),
			Mine: records(mineHeader, tab("other", "o/api", "10", "-", "DRAFT", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "DRAFT", "0", "0", "b10", "-", "-", "h", "yes", "-")),
			Work: records(workHeader, tab("o/api", "/c/api", "backup", worktree, "none", "1", "0", "-", "-", "1799999000", "-", of)),
		})
	}
	rows := build("-", "other b10")
	if len(rows) != 2 || !rows[1].Child || rows[1].Parent != rows[0] || rows[1].Group != rows[0].Group || rows[1].Ahead != 1 ||
		!rows[1].Backup || rows[1].URL != "" || rows[1].Task != "" ||
		rows[1].Title != "backup (checked out nowhere)" {
		t.Errorf("under its pull request: %s", keys(rows))
	}
	for _, c := range [][2]string{{"-", "-"}, {"-", "other"}, {"/c/api-2", "b10"}} {
		if r := find(t, build(c[0], c[1]), "local:/c/api:backup:"+c[0]); r.Child {
			t.Errorf("%v: under a pull request", c)
		}
	}
}

// Redone: told to delete, its pull request listed or not
func TestLeftover(t *testing.T) {
	for _, pr := range []string{"b10", "other"} {
		rows := Build(Inputs{
			Now:  time.Unix(1_800_000_000, 0),
			Mine: records(mineHeader, tab("other", "o/api", "10", "-", "DRAFT", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "DRAFT", "0", "0", pr, "-", "-", "h", "yes", "-")),
			Work: records(workHeader, tab("o/api", "/c/api", "backup", "-", "none", "1", "0", "-", "-", "1799999000", "-", "b10", "abc", "yes")),
		})
		i := slices.IndexFunc(rows, func(r *Row) bool { return r.Branch == "backup" })
		if i < 0 || !rows[i].Redone || rows[i].Tip != "abc" || rows[i].Title != "backup (leftover backup)" || rows[i].Child != (pr == "b10") {
			t.Errorf("%s: %s", pr, keys(rows))
		}
	}
}

// An agent on a head branch local-work's cache has checked out nowhere: on
// the row all the same
func TestPlacesCacheLags(t *testing.T) {
	in := Inputs{
		Now:  time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", "b10", "-", "-", "h", "yes", "-")),
		Work: records(workHeader, tab("o/api", "/c/api", "b10", "-", "origin/b10", "0", "0", "-", "-", "1799999000")),
		Agents: records(agentHeader,
			tab("1", "done", "-", "s1", "api-3", "o/api#10")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git", Branch: "b10"}},
	}
	rows := Build(in)
	if len(rows) != 1 || rows[0].Session != "s1" || rows[0].Dir != "/c/api-3" {
		t.Fatalf("rows: %s", keys(rows))
	}
}

// a review I left without approving, back as changed since: on its row,
// marked so; a team's stays a team's.
func TestReviewChanged(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader+"\tchanged",
			tab("1799990000", "o/api", "20", "bob", "5", "0", "u20", "Changed", "SUCCESS", "0", "0", "-", "-", "yes"),
			tab("1799990000", "o/api", "21", "eve", "5", "0", "u21", "Asked", "SUCCESS", "0", "0", "-", "-", "-")),
	}
	rows := Build(in)
	byNumber := map[int]*Row{}
	for _, r := range rows {
		byNumber[r.Number] = r
	}
	if r := byNumber[20]; r == nil || r.Group != Review || r.Review != "REVIEW_CHANGED" || !strings.Contains(r.Search, ":changed") {
		t.Errorf("changed: %+v", r)
	}
	if r := byNumber[21]; r == nil || r.Review != "REVIEW_REQUIRED" || strings.Contains(r.Search, ":changed") {
		t.Errorf("asked: %+v", r)
	}
}

// A draft asked of me: listed, needing nothing yet; one of mine neither
func TestReviewDraft(t *testing.T) {
	in := Inputs{
		Now:  time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "21", "-", "-", "1799990000", "5", "0", "-", "u", "q", "Mine", "-", "SUCCESS", "APPROVED", "0", "0", "b", "-", "-", "h", "yes", "-")),
		Reviews: records(reviewHeader+"\tasked\tstate",
			tab("1799000000", "o/api", "20", "bob", "5", "0", "u", "Early", "SUCCESS", "0", "0", "-", "-", "yes", "DRAFT"),
			tab("1799000000", "o/api", "21", "bot", "5", "0", "u", "Mine", "SUCCESS", "0", "0", "-", "-", "yes", "DRAFT")),
	}
	rows := Build(in)
	if r := find(t, rows, "pr:o/api#20"); r.NeedsMe || !r.Faded || r.Review != "DRAFT" || r.Tint != "" {
		t.Errorf("asked: %+v", r)
	}
	if r := find(t, rows, "pr:o/api#21"); slices.Contains(r.Reasons, "asked") {
		t.Errorf("mine: %q", r.Reasons)
	}
}

// a review's agent, in its own detached worktree: on the review's row;
// beside a checkout of mine, each under it.
func TestReviewAgent(t *testing.T) {
	in := Inputs{
		Now:     time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader, tab("1799990000", "o/api", "20", "bob", "5", "0", "u20", "Big", "SUCCESS", "0", "0", "-", "-")),
		Agents: records(agentHeader,
			tab("1", "running", "-", "s1", "api-3", "o/api#20")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git", Branch: ""}},
	}
	rows := Build(in)
	if len(rows) != 1 || rows[0].Session != "s1" || rows[0].Agent != "running" || rows[0].At != "/c/api-3" || rows[0].Dir != "/c/api-3" {
		t.Fatalf("rows: %s %+v", keys(rows), rows[0])
	}
	in.Agents = records(agentHeader,
		tab("1", "running", "-", "s1", "api-3", "o/api#20"),
		tab("1", "idle", "-", "s2", "api-4", "o/api#20"))
	in.AgentFiles["s2"] = source.Record{"root": "/c/api-4"}
	in.Worktrees["/c/api-4"] = Worktree{Common: "/c/api/.git", Branch: "bob/big"}
	if rows := Build(in); len(rows) != 2 || rows[0].Session != "s1" || !rows[1].Child || rows[1].Dir != "/c/api-4" ||
		!strings.Contains(rows[0].Search, ":local") {
		t.Fatalf("rows: %s", keys(rows))
	}
	in.Agents = records(agentHeader, tab("1", "running", "-", "s1", "api-3", "o/api#20"))
	if rows := Build(in); strings.Contains(rows[0].Search, ":local") {
		t.Errorf("tagged :local, none showing: %q", rows[0].Search)
	}
}

func TestSpan(t *testing.T) {
	for _, c := range []struct {
		d       time.Duration
		seconds bool
		up      bool
		want    string
	}{
		{42 * time.Second, true, false, "42s"},
		{42 * time.Second, false, false, "0m"},
		{59*time.Minute + 30*time.Second, false, true, "1h"},
		{5 * time.Hour, false, false, "5h"},
		{50 * time.Hour, false, false, "2d"},
	} {
		if got := Span(c.d, c.seconds, c.up); got != c.want {
			t.Errorf("Span(%v, %v, %v) = %s, want %s", c.d, c.seconds, c.up, got, c.want)
		}
	}
}

func byKeyOf(rows []*Row) map[string]*Row {
	out := map[string]*Row{}
	for _, r := range rows {
		out[r.Key] = r
	}
	return out
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

const issueHeader = "last\tid\tshort\tlevel\tsubstatus\tpriority\tevents\tday\tusers\tfirst\tassignee\turl\tproject\ttitle\tmessage\tculprit\tfile\tfunc\tunhandled"

// In the inbox, needing me when hot and mine (or no one's), my teams' faded
func TestIssues(t *testing.T) {
	in := Inputs{
		Now:          time.Unix(1_800_000_000, 0),
		MainCheckout: "/c/api", MainRepo: "o/api",
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", "b10", "-", "-", "h", "yes", "-")),
		Issues: records(issueHeader,
			tab("1799999000", "1", "API-1", "error", "regressed", "high", "9", "5", "2", "1799000000", "me", "u1", "api",
				"Money::RoundingError", "cannot round (Money::RoundingError)", "InvoicesController#show", "app/models/money.rb", "round", "yes"),
			tab("1799998000", "2", "API-2", "warning", "new", "-", "1", "1", "0", "1799998000", "payments", "u2", "api",
				"Stripe::RateLimitError", "-", "Sidekiq/PayoutsJob", "-", "-", "no"),
			tab("1799997000", "3", "WEB-1", "error", "ongoing", "-", "1", "0", "0", "1799000000", "-", "u3", "web",
				"TypeError", "x is undefined", "-", "-", "-", "no")),
	}
	rows := Build(in)
	if len(rows) != 4 || rows[3].Group != Iterate {
		t.Fatalf("rows: %s", keys(rows))
	}
	one, two, three := rows[0], rows[1], rows[2]
	if one.Key != "sentry:1" || one.Group != Errors || one.CI != "ERROR" || one.Review != "REGRESSED" || !one.NeedsMe ||
		one.Title != "RoundingError: cannot round" || one.Author != "API-1" || one.Label() != "API-1" || one.Home != "/c/api" || one.URL != "u1" {
		t.Errorf("mine: %+v", one)
	}
	if one.Issue.File != "app/models/money.rb" || !one.Issue.Unhandled || one.Issue.Day != 5 || one.Issue.Assignee != "me" {
		t.Errorf("mine's issue: %+v", one.Issue)
	}
	if strings.Contains(one.Search, "money.rb") || strings.Contains(two.Search, "payoutsjob") || !strings.Contains(one.Search, "cannot round") {
		t.Errorf("filtered by where they were raised: %q, %q", one.Search, two.Search)
	}
	if two.NeedsMe || !two.Faded || two.Title != "RateLimitError" || two.Issue.Message != "" || two.Issue.File != "" {
		t.Errorf("my team's: %+v %+v", two, two.Issue)
	}
	if three.NeedsMe || three.Home != "" || !strings.Contains(three.Search, ":sentry") {
		t.Errorf("ongoing, another project's: %+v", three)
	}
}

// An issue's on the Bench with an agent there, idle too; what one gone left
// has a row of its own
func TestIssueBench(t *testing.T) {
	for state, want := range map[string]bool{"running": true, "attention": true, "done": true, "idle": true, "": false} {
		in := Inputs{Now: time.Unix(1_800_000_000, 0),
			Issues: records(issueHeader, tab("1799999000", "1", "API-1", "error", "ongoing", "-", "9", "5", "2", "1799000000", "payments", "u1", "api", "TypeError", "-", "-", "-", "-", "no")),
			Work:   records(workHeader, tab("o/api", "/c/api", "-", "/c/api-3", "none", "0", "3", "s1", "-", "1799999000", "1/1/0"))}
		if state != "" {
			in.Agents = records(agentHeader, tab("1", state, "-", "s1", "api-3", "sentry:1"))
			in.AgentFiles = map[string]source.Record{"s1": {"root": "/c/api-3"}}
		}
		rows := Build(in)
		if r := find(t, rows, "sentry:1"); r.Bench != want || (len(rows) == 1) != want {
			t.Errorf("agent %q: %v: %s", state, r.Bench, keys(rows))
		}
	}
}

// An agent on an issue (AGENT_PR=sentry:<id>), in its own worktree: on the
// issue's row, not one of its own.
func TestIssueAgent(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Issues: records(issueHeader,
			tab("1799999000", "1", "API-1", "error", "ongoing", "-", "9", "5", "2", "1799000000", "payments", "u1", "api",
				"TypeError", "-", "-", "-", "-", "no")),
		Agents:     records(agentHeader, tab("1", "attention", "-", "s1", "api-3", "sentry:1")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git", Branch: ""}},
	}
	rows := Build(in)
	if len(rows) != 1 || rows[0].Session != "s1" || rows[0].Agent != "attention" || !rows[0].NeedsMe || rows[0].Dir != "/c/api-3" {
		t.Fatalf("rows: %s %+v", keys(rows), rows[0])
	}
}

// a Sentry issue a listed pull request links: under it; one linked only from
// unlisted pull requests: in the inbox (Errors).
func TestLinkedIssues(t *testing.T) {
	in := Inputs{
		Now:  time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", "b10", "-", "-", "h", "yes", "-")),
		Issues: records(issueHeader+"\tprs",
			tab("1799999000", "1", "API-1", "error", "regressed", "-", "9", "5", "2", "1799000000", "me", "u1", "api",
				"TypeError", "-", "-", "-", "-", "no", "o/web#3,o/api#10"),
			tab("1799998000", "2", "API-2", "error", "new", "-", "1", "1", "0", "1799998000", "me", "u2", "api",
				"TypeError", "-", "-", "-", "-", "no", "o/web#3")),
	}
	rows := Build(in)
	if len(rows) != 3 || rows[0].Key != "sentry:2" || rows[1].Key != "pr:o/api#10" || rows[2].Key != "sentry:1" {
		t.Fatalf("rows: %s", keys(rows))
	}
	rows = []*Row{rows[1], rows[2], rows[0]}
	// Faded though hot and mine, as its pull request.
	if !rows[0].Faded || rows[1].NeedsMe || !rows[1].Faded {
		t.Errorf("not faded as its pull request: %+v", rows[1])
	}
	if !rows[1].Child || rows[1].Parent != rows[0] || rows[1].Group != Iterate || !strings.Contains(rows[1].Search, "#10") ||
		len(rows[1].Issue.PRs) != 2 {
		t.Errorf("linked: %+v", rows[1])
	}
	if rows[2].Child || rows[2].Group != Errors {
		t.Errorf("unlinked: %+v", rows[2])
	}
}

// Even just opened, before the search tells; by short id or id. One named by
// none: in the inbox
func TestIssueNamedByMyPR(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader+"\tsentry",
			tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-", "SUCCESS", "REVIEW_REQUIRED",
				"0", "0", "fix-it", "-", "-", "h", "yes", "-", "API-1,77,INV-3")),
		Issues: records(issueHeader+"\tprs",
			tab("1799999000", "1", "API-1", "error", "new", "-", "9", "5", "2", "1799000000", "me", "u1", "api",
				"TypeError", "-", "-", "-", "-", "no", "-"),
			tab("1799998000", "77", "API-2", "error", "new", "-", "1", "1", "0", "1799998000", "me", "u2", "api",
				"KeyError", "-", "-", "-", "-", "no", "-"),
			tab("1799997000", "3", "API-3", "error", "new", "-", "1", "1", "0", "1799997000", "me", "u3", "api",
				"NameError", "-", "-", "-", "-", "no", "-")),
	}
	for _, r := range Build(in) {
		under := r.Child && r.Parent != nil && r.Parent.Key == "pr:o/api#10"
		switch r.Key {
		case "sentry:1", "sentry:77":
			if !under {
				t.Errorf("%s not under the pull request naming it: %+v", r.Key, r)
			}
		case "sentry:3":
			if r.Child {
				t.Errorf("%s named by none, under %s", r.Key, r.Parent.Key)
			}
		}
	}
}

const ticketHeader = "updated\tid\ttitle\tstate\ttype\tpriority\testimate\tdue\turl\tteam\tproject\tparent\tlabels\tstarted\tcycle\tprs\tsubs\tassignee"

// In Plan, those my branches name (any case) under their row. An agent on
// one (AGENT_PR=linear:<id>): on its row
func TestTickets(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tomorrow := now.Add(20 * time.Hour).Format("2006-01-02")
	in := Inputs{
		Now: now, MainCheckout: "/c/api",
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-",
			"SUCCESS", "REVIEW_REQUIRED", "0", "0", "tl/inv-12/round", "-", "-", "h", "yes", "-"),
			tab("ready", "o/api", "13", "-", "-", "-", "5", "0", "-", "u13", "q", "Ready", "-", "SUCCESS", "APPROVED", "0", "0",
				"tl/inv-46/dedupe", "-", "-", "h", "yes", "yes")),
		Tickets: records(ticketHeader,
			tab("1799999000", "INV-12", "Totals off", "In Review", "started", "1", "2", "-", "l12", "Invoicing", "-", "-", "-", "1799000000", "yes"),
			tab("1799998000", "INV-31", "Credit notes", "Triage", "triage", "3", "-", tomorrow, "l31", "Invoicing", "E-invoicing", "INV-1", "bug,api", "-", "no"),
			tab("1799997000", "INV-28", "Factur-X", "Todo", "unstarted", "3", "-", "-", "l28", "Invoicing", "-", "-", "-", "-", "yes"),
			tab("1799996000", "INV-40", "Later", "Backlog", "backlog", "0", "-", "-", "l40", "Invoicing", "-", "-", "-", "-", "no"),
			tab("1799995000", "INV-41", "Begun", "In Progress", "started", "3", "-", "-", "l41", "Invoicing", "-", "-", "-", "-", "-"),
			tab("1799994000", "INV-42", "Waiting", "In Review", "started", "3", "-", "-", "l42", "Invoicing", "-", "-", "-", "-", "-"),
			tab("1799993000", "INV-43", "Asked", "Triage", "triage", "4", "-", "-", "l43", "Invoicing", "-", "-", "-", "-", "-"),
			tab("1799992000", "INV-44", "Shipped", "In Review", "started", "3", "-", "-", "l44", "Invoicing", "-", "-", "-", "-", "-",
				"o/api#1:MERGED,o/api#2:CLOSED"),
			tab("1799991000", "INV-45", "Halfway", "In Review", "started", "3", "-", "-", "l45", "Invoicing", "-", "-", "-", "-", "-",
				"o/api#3:MERGED,o/api#4:OPEN"),
			tab("1799990000", "INV-46", "Dedupe", "In Progress", "started", "1", "-", "-", "l46", "Invoicing", "-", "-", "-", "-", "-")),
		Agents:     records(agentHeader, tab("1", "running", "-", "s1", "api-3", "linear:INV-28")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git", Branch: ""}},
	}
	rows := Build(in)
	byKey := byKeyOf(rows)
	if len(rows) != 12 || rows[0].Group != Plan {
		t.Fatalf("rows: %s", keys(rows))
	}
	pr, linked := byKey["pr:o/api#10"], byKey["linear:INV-12"]
	if linked == nil || !linked.Child || linked.Parent != pr || linked.Group != Iterate || linked.Author != "INV-12" ||
		linked.CI != "TICKET_REVIEW" || linked.Review != "URGENT" {
		t.Errorf("linked: %+v", linked)
	}
	if linked.NeedsMe || !linked.Faded {
		t.Errorf("not faded as its pull request: %+v", linked)
	}
	// Urgent, its work under way: needing me through the pull request alone,
	// not on its own too.
	if w := byKey["linear:INV-46"]; w == nil || !w.Child || w.Parent != byKey["pr:o/api#13"] || w.NeedsMe {
		t.Errorf("worked on: %+v", w)
	}
	due := byKey["linear:INV-31"]
	if due.Group != Plan || due.Child || !due.NeedsMe || due.CI != "TICKET_TRIAGE" || due.Review != "MEDIUM" ||
		due.Ticket.Due.IsZero() || len(due.Ticket.Labels) != 2 || due.Ticket.Parent != "INV-1" || due.Home != "/c/api" ||
		!strings.Contains(due.Search, ":linear") {
		t.Errorf("due tomorrow: %+v %+v", due, due.Ticket)
	}
	agent := byKey["linear:INV-28"]
	if agent.Session != "s1" || agent.Agent != "running" || agent.Dir != "/c/api-3" || agent.NeedsMe ||
		strings.Contains(agent.Search, ":todo") || !strings.Contains(agent.Search, ":unstarted") {
		t.Errorf("its agent: %+v", agent)
	}
	if later := byKey["linear:INV-40"]; later.NeedsMe || !later.Faded || later.Review != "NO_PRIORITY" {
		t.Errorf("backlog: %+v", later)
	}
	// Its pull requests merged: to mark done, not while one is open.
	if s := byKey["linear:INV-44"]; !s.NeedsMe || !s.Ticket.Shipped() || s.Ticket.PRs["o/api#2"] != "CLOSED" {
		t.Errorf("shipped: %+v %+v", s, s.Ticket)
	}
	if h := byKey["linear:INV-45"]; h.NeedsMe || h.Ticket.Shipped() {
		t.Errorf("halfway: %+v", h)
	}
	// Started with no work on it: needing me, in triage too; not once in
	// review, nor under the work naming it (INV-12).
	if !byKey["linear:INV-41"].NeedsMe || byKey["linear:INV-42"].NeedsMe || !byKey["linear:INV-43"].NeedsMe {
		t.Errorf("started %v, in review %v, triage %v", byKey["linear:INV-41"].NeedsMe, byKey["linear:INV-42"].NeedsMe,
			byKey["linear:INV-43"].NeedsMe)
	}
}

// Plan's tickets by project: those with a ticket needing me first, then the
// latest updated; those of none last, even urgent
func TestPlanProjects(t *testing.T) {
	ticket := func(updated, id, priority, project string) string {
		return tab(updated, id, "T", "Todo", "unstarted", priority, "-", "-", "u", "Team", project, "-", "-", "-", "no")
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0), Tickets: records(ticketHeader,
		ticket("1799999900", "A-1", "3", "Alpha"),
		ticket("1799999800", "N-1", "1", "-"),
		ticket("1799999700", "B-1", "1", "Beta"),
		ticket("1799999600", "A-2", "3", "Alpha"),
		ticket("1799999500", "B-2", "4", "Beta"))})
	var got []string
	for _, r := range rows {
		got = append(got, r.Ticket.ID+":"+PlanProject(r))
	}
	if want := "B-1:Beta B-2:Beta A-1:Alpha A-2:Alpha N-1:"; strings.Join(got, " ") != want {
		t.Errorf("order: %s, want %s", strings.Join(got, " "), want)
	}
}

// Flat under the topmost, in tree order; one a branch names: under it
// instead
func TestSubIssues(t *testing.T) {
	ticket := func(updated, id, typ, parent, subs string) string {
		return tab(updated, id, "T "+id, "S", typ, "3", "-", "-", "u", "Team", "Proj", parent, "-", "-", "-", "-", subs)
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-",
			"SUCCESS", "REVIEW_REQUIRED", "0", "0", "tl/p-4/x", "-", "-", "h", "yes", "-")),
		Tickets: records(ticketHeader,
			ticket("1799999900", "P-3", "unstarted", "P-2", "-"),
			ticket("1799999800", "X-1", "backlog", "-", "-"),
			ticket("1799999700", "P-2", "triage", "P-1", "0/1"),
			ticket("1799999600", "P-1", "backlog", "-", "2/5"),
			ticket("1799999500", "P-4", "unstarted", "P-1", "-"),
			ticket("1799999400", "P-5", "triage", "P-1", "-")+"\tnone")}) // no one's
	var got []string
	byKey := map[string]*Row{}
	for _, r := range rows {
		got = append(got, r.Key)
		byKey[r.Key] = r
	}
	want := "linear:P-1 linear:P-2 linear:P-3 linear:P-5 linear:X-1 linear:P-4 pr:o/api#10"
	if strings.Join(got, " ") != want {
		t.Fatalf("order: %s, want %s", strings.Join(got, " "), want)
	}
	p1, p2, p3 := byKey["linear:P-1"], byKey["linear:P-2"], byKey["linear:P-3"]
	if p1.Child || p1.Ticket.Mine != 2 || p1.Ticket.Done != 2 || p1.Ticket.Subs != 5 || p1.NeedsMe {
		t.Errorf("parent: %+v %+v", p1, p1.Ticket)
	}
	if !p2.Child || p2.Parent != p1 || !p2.NeedsMe || p2.Faded || p2.Group != Plan {
		t.Errorf("sub-issue: %+v", p2)
	}
	if !p3.Child || p3.Parent != p2 || PlanProject(p3) != "Proj" {
		t.Errorf("its sub-issue: %+v", p3)
	}
	// No one's: never needing me, not counted as mine.
	if p5 := byKey["linear:P-5"]; p5.Parent != p1 || p5.NeedsMe || !p5.Ticket.Unassigned || p5.Ticket.Assignee != "" ||
		!strings.Contains(p5.Search, ":unassigned") || byKey["linear:P-1"].Ticket.Assignee != "me" {
		t.Errorf("no one's: %+v", p5)
	}
	if p4 := byKey["linear:P-4"]; p4.Parent != byKey["pr:o/api#10"] {
		t.Errorf("named by a branch: %+v", p4)
	}
}

// Under it, in its unit, tagged as themselves: not :todo for its needing me
func TestTicketWorktrees(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Tickets: records(ticketHeader,
			tab("1799999000", "INV-31", "Urgent", "Triage", "triage", "1", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "me"),
			tab("1799998000", "INV-32", "Other", "Todo", "unstarted", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "me")),
		Agents: records(agentHeader, tab("1", "attention", "-", "s1", "api-3", "linear:INV-31"),
			tab("2", "running", "-", "s2", "api-4", "linear:INV-31")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}, "s2": {"root": "/c/api-4"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git"}, "/c/api-4": {Common: "/c/api/.git"}},
	}
	rows := Build(in)
	var got []string
	for _, r := range rows {
		got = append(got, r.Key)
	}
	if len(rows) != 3 || rows[0].Key != "linear:INV-32" || rows[1].Key != "linear:INV-31" || !rows[2].Child || rows[2].Parent != rows[1] {
		t.Fatalf("rows: %v", got)
	}
	if rows[0].Group != Plan || rows[1].Group != Mine || rows[2].Group != Mine {
		t.Errorf("sections: %v %v %v", rows[0].Group, rows[1].Group, rows[2].Group)
	}
	if !rows[1].NeedsMe || rows[2].NeedsMe || strings.Contains(rows[2].Search, ":todo") {
		t.Errorf("worktree tagged as its ticket: %+v", rows[2])
	}
}

// a pull request's head branch checked out in two clones: one on the row,
// the other a checkout under it, not lost.
func TestHeadInTwoClones(t *testing.T) {
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u", "q", "T", "-",
			"SUCCESS", "REVIEW_REQUIRED", "0", "0", "feat", "-", "-", "h", "yes", "-")),
		Work: records(workHeader,
			tab("o/api", "/c/api", "feat", "/c/api", "origin/feat", "0", "0", "-", "-", "1799999000"),
			tab("o/api", "/c/api2", "feat", "/c/api2", "origin/feat", "0", "2", "-", "-", "1799999000"))})
	var got []string
	for _, r := range rows {
		got = append(got, r.Key+"@"+r.Dir)
	}
	if len(rows) != 2 || !rows[1].Child || rows[1].Dir != "/c/api2" {
		t.Errorf("rows: %v", got)
	}
}

// On the row of the pull request it opened, faded while it works, its CI
// failing or not
func TestTicketAgentOnItsPR(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "10", "-", "CHECKS_FAILING", "1", "1", "0", "-", "u", "q", "T", "-",
			"FAILURE", "REVIEW_REQUIRED", "0", "0", "tl/inv-1", "-", "-", "h", "yes", "-")),
		Work: records(workHeader,
			tab("o/api", "/c/api", "tl/inv-1", "/c/api-3", "origin/tl/inv-1", "0", "0", "s1", "-", "1799999000")),
		Agents:     records(agentHeader, tab("1", "running", "-", "s1", "api-3", "linear:INV-1")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Worktrees:  map[string]Worktree{"/c/api-3": {Common: "/c/api/.git", Branch: "tl/inv-1"}},
	}
	rows := Build(in)
	if len(rows) != 1 || rows[0].Agent != "running" || rows[0].Session != "s1" {
		t.Fatalf("rows: %s", keys(rows))
	}
	if rows[0].NeedsMe || !rows[0].Faded {
		t.Errorf("its agent at work, needing me: %+v", rows[0])
	}
	// Its agent needing me: the row too
	in.Agents = records(agentHeader, tab("1", "attention", "-", "s1", "api-3", "linear:INV-1"))
	if rows := Build(in); !rows[0].NeedsMe {
		t.Errorf("its agent needing me, the row not: %+v", rows[0])
	}
}

// A stacked pull request's place in its stack, as the trackers print it (stack:
// <position>/<size>, - in none): on its row, tagged :stacked
func TestStacked(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader+"\tci_running\tstack",
			tab("1799990000", "o/api", "20", "bob", "5", "0", "u20", "On top", "SUCCESS", "0", "0", "-", "-", "no", "2/3"),
			tab("1799990000", "o/api", "21", "bob", "5", "0", "u21", "Alone", "SUCCESS", "0", "0", "-", "-", "no", "-")),
	}
	rows := Build(in)
	got := byKeyOf(rows)
	if r := got["pr:o/api#20"]; r == nil || r.Stack != "2/3" || !strings.Contains(r.Search, ":stacked") {
		t.Errorf("stacked: %+v", r)
	}
	if r := got["pr:o/api#21"]; r == nil || r.Stack != "" || strings.Contains(r.Search, ":stacked") {
		t.Errorf("in no stack: %+v", r)
	}
}

const spaceHeader = "kind\tupdated\tid\ttitle\tstate\ttype\tpriority\testimate\tdue\turl\tteam\tproject\tspace\tparent\tlabels\tassignee\tstarted\tcycle\tdelegate\tsession"

// Under way first, closed last, then by priority (none last), then the
// latest; a sub-issue under its parent in the same space only
func TestSpaces(t *testing.T) {
	spaces, rows := Spaces(records(spaceHeader,
		tab("project", "-", "p1", "E-invoicing", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "-"),
		tab("team", "-", "t1", "Invoicing", "-", "-", "-", "-", "-", "-", "INV", "-", "team:t1", "-", "-", "-"),
		tab("ticket", "100", "A-1", "Backlog one", "Backlog", "backlog", "1", "-", "-", "u", "Invoicing", "-", "team:t1", "-", "-", "-"),
		tab("ticket", "300", "A-2", "No priority", "Todo", "unstarted", "0", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", "-", "-", "Alice Martin"),
		tab("ticket", "200", "A-3", "High", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", "-", "Bug,Backend", "me", "-", "no"),
		tab("ticket", "50", "A-4", "Started", "In Progress", "started", "4", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", "-", "-", "me", "40", "yes", "JeanClaude", "running:30"),
		tab("ticket", "400", "A-5", "Sub of A-3", "Todo", "unstarted", "3", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", "A-3", "-", "-"),
		tab("ticket", "500", "A-6", "Sub of A-3, elsewhere", "Todo", "unstarted", "3", "-", "-", "u", "Invoicing", "-", "team:t1", "A-3", "-", "-"),
		tab("ticket", "900", "A-7", "Canceled, urgent", "Canceled", "canceled", "1", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", "-", "-", "me"),
		tab("ticket", "10", "A-8", "Done", "Done", "completed", "4", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", "-", "-", "me")),
		records(ticketHeader, tab("200", "A-3", "High", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "E-invoicing", "-", "Bug,Backend",
			"-", "no", "o/api#7:OPEN", "1/2", "me")), nil, nil, Labels{}, "/c/api")
	if len(spaces) != 2 || spaces[0].Key != "project:p1" || spaces[0].Team || !spaces[1].Team || spaces[1].Name != "Invoicing" {
		t.Fatalf("spaces: %+v", spaces)
	}
	if got := keys(rows); got != "space:A-4 space:A-3 space:A-5 space:A-2 space:A-8 space:A-7 space:A-6 space:A-1" {
		t.Fatalf("rows: %s", got)
	}
	byKey := map[string]*Row{}
	for _, r := range rows {
		byKey[r.Key] = r
		if r.Group != Projects || r.NeedsMe || r.Home != "/c/api" { // an agent startable on any, mine or not
			t.Errorf("%s: %+v", r.Key, r)
		}
	}
	if sub := byKey["space:A-5"]; !sub.Child || sub.Parent != byKey["space:A-3"] || byKey["space:A-6"].Child {
		t.Errorf("sub-issues: %+v %+v", sub, byKey["space:A-6"])
	}
	if a2, a3, a5 := byKey["space:A-2"], byKey["space:A-3"], byKey["space:A-5"]; !a2.Faded || a3.Faded || a3.Ticket.Unassigned || !a5.Ticket.Unassigned ||
		a2.Ticket.Assignee != "Alice Martin" || strings.Join(a3.Ticket.Labels, ",") != "Bug,Backend" ||
		byKey["space:A-4"].Ticket.Delegate != "JeanClaude" || a3.Ticket.Delegate != "" ||
		byKey["space:A-4"].Ticket.Session != "running" || byKey["space:A-4"].Ticket.SessionAt.Unix() != 30 || a3.Ticket.Session != "" {
		t.Errorf("assignees: %+v %+v %+v", a2.Ticket, a3.Ticket, a5.Ticket)
	}
	if a3, a4 := byKey["space:A-3"].Ticket, byKey["space:A-4"].Ticket; a4.Started.Unix() != 40 || a4.Cycle != "yes" || a3.Cycle != "no" ||
		a3.Done != 1 || a3.Subs != 2 || a3.PRs["o/api#7"] != "OPEN" || a4.Subs != 0 || a4.PRs != nil {
		t.Errorf("facts: %+v %+v", a3, a4)
	}
	if !byKey["space:A-7"].Faded || !byKey["space:A-8"].Faded {
		t.Errorf("closed, not faded: %+v %+v", byKey["space:A-7"], byKey["space:A-8"])
	}
}

// Its agent told on its project's board too, from its own row
func TestLendAgents(t *testing.T) {
	space := func(id string) *Row { return &Row{Key: "space:" + id, Group: Projects, Ticket: &Ticket{ID: id}} }
	tickets := []*Row{space("A-1"), space("A-2")}
	own := &Row{Key: TicketKey("A-1"), Ticket: &Ticket{ID: "A-1"}, Agent: "running", Session: "s1", Dir: "/w"}
	lendAgents(tickets, []*Row{{Key: "pr:o/r#1", Session: "s2"}, own, {Key: TwinKey("A-1"), Ticket: own.Ticket, Twin: own}, {Key: TicketKey("A-2"), Ticket: &Ticket{ID: "A-2"}}})
	if r := tickets[0]; r.Session != "s1" || r.Agent != "running" || r.Dir != "/w" || r.NeedsMe {
		t.Errorf("%+v", r)
	}
	if tickets[1].Session != "" {
		t.Errorf("none on it: %+v", tickets[1])
	}
}

// One deleted: last, faded; its sub-issue, not deleted: on its own, not under it
func TestSpacesTrashed(t *testing.T) {
	_, rows := Spaces(records(spaceHeader,
		tab("team", "-", "t1", "Invoicing", "-", "-", "-", "-", "-", "-", "INV", "-", "team:t1", "-", "-", "-"),
		tab("ticket", "900", "A-1", "Deleted", "Todo", "trashed", "1", "-", "-", "u", "Invoicing", "-", "team:t1", "-", "-", "-"),
		tab("ticket", "200", "A-2", "Its sub-issue", "Todo", "unstarted", "0", "-", "-", "u", "Invoicing", "-", "team:t1", "A-1", "-", "-"),
		tab("ticket", "100", "A-3", "Done", "Done", "completed", "0", "-", "-", "u", "Invoicing", "-", "team:t1", "-", "-", "-"),
		tab("ticket", "300", "A-4", "Another, deleted", "Todo", "trashed", "0", "-", "-", "u", "Invoicing", "-", "team:t1", "A-2", "-", "-")),
		nil, nil, nil, Labels{}, "/c/api")
	if got := keys(rows); got != "space:A-2 space:A-4 space:A-3 space:A-1" {
		t.Fatalf("rows: %s", got)
	}
	if rows[0].Child || !rows[1].Child || !rows[3].Faded || !rows[3].Ticket.Closed() {
		t.Errorf("%+v %+v %+v", rows[0], rows[1], rows[3])
	}
}

// Faded, under the space's open ones, above its closed ones. A parent in
// another area takes its sub-issues down with it
func TestSpacesAreas(t *testing.T) {
	ticket := func(updated, id, typ, parent, labels string) string {
		return tab("ticket", updated, id, id, "S", typ, "2", "-", "-", "u", "Invoicing", "E-invoicing", "project:p1", parent, labels, "-")
	}
	_, rows := Spaces(records(spaceHeader,
		tab("project", "-", "p1", "E-invoicing", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "-"),
		ticket("900", "B-1", "started", "-", "Frontend"),
		ticket("300", "B-2", "unstarted", "-", "Frontend,Backend,SST,Bug,Defect"),
		ticket("100", "B-3", "backlog", "-", "-"),
		ticket("200", "B-4", "unstarted", "-", "Backend"),
		ticket("800", "B-5", "unstarted", "B-4", "Frontend"),
		ticket("700", "B-6", "unstarted", "-", "frontend"),
		ticket("600", "B-7", "unstarted", "B-6", "-"),
		ticket("999", "B-8", "completed", "-", "Frontend")),
		nil, nil, nil, Labels{Mine: []string{"backend"}, Others: []string{"Frontend"},
			Glyphs: map[string]string{"Bug": "b", "defect": "b", "SST": "f", "Cooldown": ""}}, "")
	if got := keys(rows); got != "space:B-2 space:B-4 space:B-5 space:B-3 space:B-1 space:B-6 space:B-7 space:B-8" {
		t.Fatalf("rows: %s", got)
	}
	byKey := byKeyOf(rows)
	for key, elsewhere := range map[string]bool{"space:B-1": true, "space:B-2": false, "space:B-3": false, "space:B-5": true, "space:B-6": true, "space:B-7": false} {
		if r := byKey[key]; r.Elsewhere != elsewhere || r.Faded != elsewhere {
			t.Errorf("%s: elsewhere %v, faded %v", key, r.Elsewhere, r.Faded)
		}
	}
	if g := byKey["space:B-2"].Glyphs; strings.Join(g, "") != "fb" {
		t.Errorf("glyphs: %q", g)
	}
	if g := byKey["space:B-4"].Glyphs; g != nil {
		t.Errorf("no glyph set, shown: %q", g)
	}
}

// Auto-merging and approved, its checks running: in the Outbox, ahead of the
// queue; not yet approved, or failing: still Iterate
func TestAutoApprovedShips(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	in := Inputs{Now: now, Mine: records(mineHeader,
		tab("other", "o/api", "30", "-", "CHECKS_PENDING", "1", "5", "0", "auto", "u30", "q", "Approved", "-", "PENDING", "APPROVED", "0", "0", "b30", "-", "-", "h", "yes", "yes"),
		tab("other", "o/api", "31", "-", "REVIEW_REQUIRED", "1", "5", "0", "auto", "u31", "q", "Waiting", "-", "PENDING", "REVIEW_REQUIRED", "0", "0", "b31", "-", "-", "h", "yes", "-"),
		tab("other", "o/api", "32", "-", "CHECKS_FAILING", "1", "5", "0", "auto", "u32", "q", "Failing", "-", "FAILURE", "APPROVED", "0", "0", "b32", "-", "-", "h", "yes", "yes"),
		tab("other", "o/api", "33", "-", "CHECKS_PENDING", "1", "5", "0", "auto", "u33", "q", "Elsewhere", "-", "PENDING", "APPROVED", "0", "0", "b33", "-", "-", "h", "yes", "no"),
		tab("queued", "o/api", "34", "1", "-", "600", "5", "0", "-", "u34", "q", "Queued", "-", "SUCCESS", "APPROVED", "0", "0", "b34", "PENDING", "-", "h", "yes", "yes"),
	)}
	rows := Build(in)
	for n, want := range map[string]Group{"30": Shipping, "31": Iterate, "32": Iterate, "33": Iterate, "34": Shipping} {
		if g := find(t, rows, "pr:o/api#"+n).Group; g != want {
			t.Errorf("#%s: group %d, want %d", n, g, want)
		}
	}
	if !strings.Contains(keys(rows), "pr:o/api#30 pr:o/api#34") {
		t.Errorf("order: %s", keys(rows))
	}
}

// Under it, faded, never needing me. One no row names: not shown
func TestLinkedTickets(t *testing.T) {
	header := ticketHeader + "\tlinked"
	ticket := func(id, assignee string) string {
		return tab("1799999900", id, "T "+id, "In Review", "started", "1", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", assignee, "yes")
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader, tab("1799999000", "o/api", "20", "bob", "5", "0", "u20", "[X-9] Theirs", "SUCCESS", "0", "0", "-", "-")),
		Tickets: records(header, ticket("X-9", "Alice Doe"), ticket("X-7", "none"), ticket("X-8", "Bob"))})
	x9 := find(t, rows, "linear:X-9")
	if !x9.Child || x9.Parent == nil || x9.Parent.Key != "pr:o/api#20" || !x9.Faded || x9.NeedsMe || x9.Ticket.Assignee != "Alice Doe" {
		t.Errorf("someone else's, under its pull request: %+v %+v", x9, x9.Ticket)
	}
	for _, r := range rows {
		if r.Key == "linear:X-8" || r.Key == "linear:X-7" {
			t.Errorf("named by no row, shown: %s", r.Key)
		}
	}
}

// Closed, whoever's: there all the same, needing nothing of me
func TestLinkedClosedTickets(t *testing.T) {
	ticket := func(id, assignee string) string {
		return tab("1799999900", id, "T "+id, "Done", "completed", "1", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "o/api#20:OPEN", "-", assignee, "yes")
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader, tab("1799999000", "o/api", "20", "bob", "5", "0", "u20", "[X-9] Theirs, X-8", "SUCCESS", "0", "0", "-", "-")),
		Tickets: records(ticketHeader+"\tlinked", ticket("X-9", "Alice Doe"), ticket("X-8", "me"))})
	for _, id := range []string{"X-9", "X-8"} {
		if x := find(t, rows, "linear:"+id); !x.Child || x.Parent == nil || x.Parent.Key != "pr:o/api#20" || !x.Faded || x.NeedsMe || x.Blink {
			t.Errorf("%s: %+v", id, x)
		}
	}
}

// Never under a merged one, which leaves it on its own at the top; it blinks
// once to mark done, not while one still deploys
func TestTicketsAttached(t *testing.T) {
	ticket := func(id, prs, subs string) string {
		return tab("1799999900", id, "T "+id, "In Review", "started", "2", "-", "-", "u", "Team", "-", "-", "-", "-", "-", prs, subs, "me")
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader,
			tab("other", "o/api", "40", "-", "CHECKS_PENDING", "1", "5", "0", "-", "u40", "-", "No id here", "-", "PENDING", "REVIEW_REQUIRED", "0", "0", "b40", "-", "-", "h", "yes", "-"),
			tab("deployed", "o/api", "41", "-", "DEPLOYED", "1799999000", "5", "0", "-", "u41", "-", "[X-2] Deployed", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-"),
			tab("deployed", "o/api", "42", "-", "DEPLOYED", "1799999000", "5", "0", "-", "u42", "-", "Deployed, no id", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-"),
			tab("deploying", "o/api", "43", "-", "DEPLOYING", "1799999000", "5", "0", "-", "u43", "-", "Deploying, no id", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-")),
		Tickets: records(ticketHeader,
			ticket("X-1", "o/api#40:OPEN", "-"),
			ticket("X-2", "o/api#41:MERGED", "-"),
			ticket("X-3", "o/api#42:MERGED", "1/2"),
			ticket("X-4", "o/api#41:MERGED,o/api#43:MERGED", "-"),
			ticket("X-5", "o/api#44:MERGED", "-"))})
	if x1 := find(t, rows, "linear:X-1"); x1.Parent == nil || x1.Parent.Key != "pr:o/api#40" || x1.Blink {
		t.Errorf("not under the pull request it's attached to: %+v", x1)
	}
	x2, x3 := find(t, rows, "linear:X-2"), find(t, rows, "linear:X-3")
	if x2.Child || x3.Child || x2.Group != Plan || !x2.NeedsMe {
		t.Errorf("under a merged pull request: %+v %+v", x2, x3)
	}
	if !x2.Blink || x3.Blink {
		t.Errorf("blinking: %v (all done), %v (a sub-issue to go)", x2.Blink, x3.Blink)
	}
	if x4 := find(t, rows, "linear:X-4"); x4.Blink || x4.NeedsMe || !x4.Ticket.Landing || !x4.Ticket.Shipped() ||
		x4.Parent == nil || x4.Parent.Key != "pr:o/api#43" || x4.Group != Shipping {
		t.Errorf("one still deploying: under it, not to mark done yet: %+v %+v", x4, x4.Ticket)
	}
	if x5 := find(t, rows, "linear:X-5"); !x5.Blink || !x5.NeedsMe || x5.Ticket.Landing {
		t.Errorf("in the Outbox no more, not to mark done: %+v %+v", x5, x5.Ticket)
	}
}

// Shipped: out of the list unless someone else's word came last. Done,
// talked about since: needing me, not to mark done
func TestTicketsWaitingTalked(t *testing.T) {
	header := ticketHeader + "\tlinked\tdelegate\tsession\tcreated\tcreator\ttalk"
	ticket := func(id, state, typ, priority, prs, talk string) string {
		return tab("1799999900", id, "T "+id, state, typ, priority, "-", "-", "u", "Team", "-", "-", "-", "-", "-",
			prs, "-", "me", "-", "-", "-", "-", "-", talk)
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Tickets: records(header,
			ticket("Y-1", "In Validation", "started", "1", "o/api#50:MERGED", "-"),
			ticket("Y-2", "Done", "completed", "3", "o/api#50:MERGED", "c9"),
			ticket("Y-3", "In Review", "started", "3", "o/api#50:MERGED", "-"),
			ticket("Y-4", "Support validation", "started", "3", "o/api#51:MERGED", "c7"),
			ticket("Y-5", "In Validation", "started", "3", "o/api#52:OPEN", "-"))})
	for _, r := range rows {
		if r.Key == "linear:Y-1" {
			t.Errorf("in validation, shipped: listed %+v", r)
		}
	}
	if y2 := find(t, rows, "linear:Y-2"); !y2.NeedsMe || y2.Blink || y2.Group != Plan || y2.Ticket.Talk != "c9" {
		t.Errorf("talked about since done: %+v %+v", y2, y2.Ticket)
	}
	if y3 := find(t, rows, "linear:Y-3"); !y3.NeedsMe || !y3.Blink {
		t.Errorf("to mark done: %+v", y3)
	}
	if y4 := find(t, rows, "linear:Y-4"); !y4.NeedsMe || y4.Blink || y4.Group != Plan {
		t.Errorf("in validation, someone else's word last: %+v", y4)
	}
	if y5 := find(t, rows, "linear:Y-5"); y5.NeedsMe || y5.Blink {
		t.Errorf("in validation, its pull request open: %+v", y5)
	}
}

// Spaces with the most open tickets of mine first (closed and others' not
// counted), ties as listed; pinned ones before all.
func TestSpacesByMine(t *testing.T) {
	spaces, rows := Spaces(records(spaceHeader,
		tab("project", "-", "p1", "Few of mine", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "-"),
		tab("project", "-", "p2", "Most of mine", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p2", "-", "-", "-"),
		tab("project", "-", "p3", "None", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p3", "-", "-", "-"),
		tab("ticket", "1", "A-1", "Mine", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "me"),
		tab("ticket", "2", "A-2", "Done, mine", "Done", "completed", "2", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "me"),
		tab("ticket", "3", "A-3", "Done, mine", "Done", "completed", "2", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "me"),
		tab("ticket", "4", "A-4", "Mine", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p2", "-", "-", "me"),
		tab("ticket", "5", "A-5", "Mine", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p2", "-", "-", "me"),
		tab("ticket", "6", "A-6", "Someone's", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p3", "-", "-", "Alice Martin"),
		tab("ticket", "7", "A-7", "Someone's", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p3", "-", "-", "Alice Martin"),
		tab("ticket", "8", "A-8", "Someone's", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p3", "-", "-", "Alice Martin")), nil, nil, nil, Labels{}, "")
	var names []string
	for _, s := range spaces {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, ", "); got != "Most of mine, Few of mine, None" {
		t.Errorf("spaces: %s", got)
	}
	// Pinned (any case) first, in their order.
	spaces, _ = Spaces(records(spaceHeader,
		tab("project", "-", "p1", "Few of mine", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "-"),
		tab("project", "-", "p2", "Most of mine", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p2", "-", "-", "-"),
		tab("project", "-", "p3", "None", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p3", "-", "-", "-"),
		tab("ticket", "4", "A-4", "Mine", "Todo", "unstarted", "2", "-", "-", "u", "Invoicing", "-", "project:p2", "-", "-", "me")),
		nil, nil, []string{"none", "Few of mine", "Gone since"}, Labels{}, "")
	names = nil
	for _, s := range spaces {
		names = append(names, fmt.Sprintf("%s %v", s.Name, s.Pinned))
	}
	if got := strings.Join(names, ", "); got != "None true, Few of mine true, Most of mine false" {
		t.Errorf("pinned: %s", got)
	}
	if got := keys(rows); !strings.Contains(" "+strings.Join(strings.Fields(got)[:2], " ")+" ", " space:A-4 ") ||
		!strings.Contains(strings.Join(strings.Fields(got)[:2], " "), "space:A-5") {
		t.Errorf("rows not in their space's order: %s", got)
	}
}

// On the Bench, never needing me while its session runs, urgent aside; the
// agent's pull request under it, as mine do
func TestDelegatedTickets(t *testing.T) {
	header := ticketHeader + "\tlinked\tdelegate\tsession"
	ticket := func(id, prs, delegate, session string) string {
		return tab("1799999900", id, "T "+id, "Todo", "unstarted", "1", "-", "-", "u", "Team", "-", "-", "-", "-", "-", prs, "-", "me", "-", delegate, session)
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader+"\tauthor",
			tab("other", "o/api", "50", "-", "DRAFT", "1", "5", "0", "-", "u50", "-", "[X-3] By the agent", "-", "PENDING", "DRAFT", "0", "0", "b50", "-", "-", "h", "-", "-", "agent-bot")),
		Tickets: records(header,
			ticket("X-1", "-", "JeanClaude", "running:1799999000"),
			ticket("X-2", "-", "JeanClaude", "done:1799999000"),
			ticket("X-3", "o/api#50:OPEN", "JeanClaude", "done:1799999000"),
			ticket("X-4", "-", "-", "-"))})
	x1, x2, x3, x4 := find(t, rows, "linear:X-1"), find(t, rows, "linear:X-2"), find(t, rows, "linear:X-3"), find(t, rows, "linear:X-4")
	if x1.Group != Mine || x2.Group != Mine || x4.Group != Plan {
		t.Errorf("groups: %v %v, not delegated %v", x1.Group, x2.Group, x4.Group)
	}
	if x1.NeedsMe || !x2.NeedsMe || !x4.NeedsMe {
		t.Errorf("needing me (urgent all): running %v, done %v, not delegated %v", x1.NeedsMe, x2.NeedsMe, x4.NeedsMe)
	}
	if x3.Parent == nil || x3.Parent.Key != "pr:o/api#50" || x3.Parent.Author != "agent-bot" || x3.Group != Iterate {
		t.Errorf("not under its agent's pull request: %+v", x3)
	}
}

// A pull request a bot opened: marked so, its login among github.bots (any
// case) or an app's (<name>[bot]); a person's not
func TestBotAuthor(t *testing.T) {
	in := Inputs{
		Now:  time.Unix(1_800_000_000, 0),
		Bots: map[string]bool{"pl-jeanclaude": true},
		Reviews: records(reviewHeader,
			tab("1799990000", "o/api", "20", "PL-JeanClaude", "5", "0", "u20", "Big", "SUCCESS", "0", "0", "-", "-"),
			tab("1799990000", "o/api", "21", "renovate[bot]", "5", "0", "u21", "Deps", "SUCCESS", "0", "0", "-", "-"),
			tab("1799990000", "o/api", "22", "bob", "5", "0", "u22", "Fix", "SUCCESS", "0", "0", "-", "-")),
	}
	bots := map[int]bool{}
	for _, r := range Build(in) {
		bots[r.Number] = r.Bot
	}
	if !bots[20] || !bots[21] || bots[22] {
		t.Errorf("bots: %v", bots)
	}
}

// Under Iterate alone, as I pilot it; needing me until I approve it
func TestAgentPRAskedOfMe(t *testing.T) {
	mine := records(mineHeader+"\tauthor",
		tab("other", "o/api", "50", "-", "BLOCKED", "1799999000", "5", "0", "-", "u50", "-", "[X-5] The agent's", "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", "b50", "-", "-", "h", "yes", "-", "jeanclaude"))
	for _, approved := range []string{"-", "yes"} {
		rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0), Mine: mine,
			Reviews: records(reviewHeader+"\tapproved",
				tab("1799999000", "o/api", "50", "jeanclaude", "5", "0", "u50", "[X-5] The agent's", "SUCCESS", "0", "0", "backend", "-", approved))})
		n := 0
		for _, r := range rows {
			if r.Key == "pr:o/api#50" {
				n++
			}
		}
		r := find(t, rows, "pr:o/api#50")
		if n != 1 || r.Group != Iterate {
			t.Errorf("approved %s: %d rows, in %v", approved, n, r.Group)
		}
		if r.NeedsMe != (approved != "yes") {
			t.Errorf("approved %s: needing me %v", approved, r.NeedsMe)
		}
	}
}

// My pending review's comments, as the trackers print them (drafts): on the
// row, mine or another's; none while it deploys
func TestDrafts(t *testing.T) {
	in := Inputs{
		Now: time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader+"\tdrafts",
			tab("1799990000", "o/api", "20", "bob", "5", "0", "u20", "Theirs", "SUCCESS", "2", "0", "-", "-", "3")),
		Mine: records(mineHeader+"\tdrafts",
			tab("other", "o/api", "11", "-", "REVIEW_REQUIRED", "1799990000", "300", "0", "-", "u11", "q", "Mine", "-", "SUCCESS", "REVIEW_REQUIRED", "1", "0", "b11", "-", "-", "h", "yes", "-", "1"),
			tab("deployed", "o/api", "14", "-", "DEPLOYED", "1799990000", "5", "0", "-", "u14", "q", "Shipped", "-", "SUCCESS", "APPROVED", "0", "0", "b14", "-", "-", "h", "-", "-", "2")),
	}
	got := byKeyOf(Build(in))
	for key, want := range map[string]int{"pr:o/api#20": 3, "pr:o/api#11": 1, "pr:o/api#14": 0} {
		if r := got[key]; r == nil || r.Drafts != want {
			t.Errorf("%s: drafts %+v, want %d", key, r, want)
		}
	}
}

// Told by its state's name: any other started one gets the started face
func TestTicketFaceByState(t *testing.T) {
	for state, want := range map[string]string{"In Review": "TICKET_REVIEW", "On Hold": "TICKET_HOLD",
		"Support validation": "TICKET_VALIDATION", "In Progress": "TICKET_STARTED"} {
		if got := TicketFace(&Ticket{State: state, Type: "started"}); got != want {
			t.Errorf("%s: %s, not %s", state, got, want)
		}
	}
}

// On duty for a project: its open tickets in the inbox, no one's needing me,
// someone else's faded; those listed already, once. A team's: those in no
// project
func TestDuty(t *testing.T) {
	ticket := func(id, typ, team, project, assignee, delegate string) string {
		return tab("ticket", "1799999900", id, "T "+id, "S", typ, "3", "-", "-", "u", team, project, "project:x", "-", "-", assignee, "-", "-", delegate)
	}
	in := Inputs{Now: time.Unix(1_800_000_000, 0),
		Projects: records(spaceHeader,
			ticket("SUP-1", "triage", "Core", "Support", "-", "-"),
			ticket("SUP-2", "started", "Core", "Support", "Ada", "Robot"),
			ticket("SUP-3", "started", "Core", "Support", "me", "-"),
			ticket("SUP-4", "completed", "Core", "Support", "-", "-"),
			ticket("SUP-5", "backlog", "Core", "Support", "-", "-"),
			ticket("SUP-6", "triage", "Core", "-", "-", "-"),
			ticket("SUP-7", "triage", "Core", "Other", "-", "-")),
		Tickets: records(ticketHeader+"\tlinked",
			tab("1799999900", "SUP-3", "T", "S", "started", "3", "-", "-", "u", "Core", "Support", "-", "-", "-", "-", "-", "-", "me", "-"),
			tab("1799999900", "SUP-5", "T", "S", "backlog", "3", "-", "-", "u", "Core", "Support", "-", "-", "-", "-", "-", "-", "none", "yes"))}
	listed := func(projects ...string) string {
		in.Duty = settings.Duty{Projects: projects}
		var ids []string
		for _, r := range Build(in) {
			ids = append(ids, r.Ticket.ID)
		}
		slices.Sort(ids)
		return strings.Join(ids, " ")
	}
	if got := listed(); got != "SUP-3" {
		t.Errorf("off duty: %s", got)
	}
	if got := listed("core"); got != "SUP-3 SUP-6" {
		t.Errorf("a team's: %s", got)
	}
	if got := listed("support"); got != "SUP-1 SUP-2 SUP-3 SUP-5" {
		t.Errorf("on duty: %s", got)
	}
	rows := byKeyOf(Build(in))
	for _, id := range []string{"SUP-1", "SUP-5"} {
		if r := rows["linear:"+id]; r.Group != Plan || !r.NeedsMe || r.Faded || !strings.Contains(r.Search, ":duty") {
			t.Errorf("no one's: %+v", r)
		}
	}
	if r := rows["linear:SUP-2"]; r.Group != Plan || r.NeedsMe || !r.Faded || r.Ticket.Assignee != "Ada" {
		t.Errorf("someone else's, delegated: %+v", r)
	}
	if r := rows["linear:SUP-3"]; !r.NeedsMe || r.Faded {
		t.Errorf("mine: %+v", r)
	}
	if in.Projects[0].Get("assignee") != "-" {
		t.Error("the loader's record changed")
	}
}

func TestOrderSpacesDuty(t *testing.T) {
	var got []string
	for _, s := range OrderSpaces([]Space{{Name: "A"}, {Name: "B"}, {Name: "C"}, {Name: "D"}}, nil, []string{"d", "C"}, []string{"B", "C"}) {
		got = append(got, fmt.Sprint(s.Name, s.Duty, s.Pinned))
	}
	if strings.Join(got, " ") != "Dtrue false Ctrue true Bfalse true Afalse false" {
		t.Errorf("%q", got)
	}
}

// A project's agent: on its own row, named by the project, and on the project's
// too, unless one wants me more there
func TestProjectAgent(t *testing.T) {
	projects := records(spaceHeader,
		tab("project", "-", "p1", "E-invoicing", "In Progress", "-", "-", "-", "-", "u", "Invoicing", "-", "project:p1", "-", "-", "-"),
		tab("team", "-", "t1", "Invoicing", "-", "-", "-", "-", "-", "-", "INV", "-", "team:t1", "-", "-", "-"))
	in := Inputs{Now: time.Unix(1_800_000_000, 0), Projects: projects,
		Agents:     records(agentHeader, tab("1", "running", "-", "s1", "api-3", "project:p1"), tab("2", "attention", "-", "s2", "api-4", "project:p1")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}, "s2": {"root": "/c/api-4"}},
		Titles:     map[string]string{"s1": "Look into it"}}
	built := Build(in)
	byKey := byKeyOf(built)
	if a, b := byKey["agent:s1"], byKey["agent:s2"]; a == nil || a.Title != "E-invoicing · Look into it" || b == nil || b.Title != "E-invoicing" || !b.NeedsMe {
		t.Fatalf("their rows: %+v %+v", a, b)
	}
	spaces, _ := Spaces(projects, nil, nil, nil, Labels{}, "/c/api")
	staff(spaces, built, in.Agents)
	heads := Headed(built, spaces)
	head, team := byKeyOf(heads)["project:p1"], byKeyOf(heads)["team:t1"]
	if head.Session != "s2" || head.Agent != "attention" || head.Dir != "/c/api-4" || head.NeedsMe || head.Home != "/c/api" || !strings.Contains(head.Search, ":agent") {
		t.Errorf("the project's: %+v", head)
	}
	if team.Session != "" {
		t.Errorf("a team's: %+v", team)
	}
}

// An agent in its repository's main worktree told from one in another, or in
// no repository
func TestPrimary(t *testing.T) {
	agent := func(s, project string) source.Record {
		return source.Record{"session": s, "state": "idle", "project": project, "pr": "-", "since": "-", "started": "1"}
	}
	rows := Build(Inputs{Now: time.Now(),
		Agents:     []source.Record{agent("s1", "api"), agent("s2", "api-3"), agent("s3", "notes")},
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api"}, "s2": {"root": "/c/api-3"}, "s3": {"root": "/notes"}},
		Worktrees:  map[string]Worktree{"/c/api": {Common: "/c/api/.git"}, "/c/api-3": {Common: "/c/api/.git"}}})
	want := map[string]bool{"agent:s1": true, "agent:s2": false, "agent:s3": false}
	if len(rows) != len(want) {
		t.Fatalf("%d rows", len(rows))
	}
	for _, r := range rows {
		if r.Primary != want[r.Key] {
			t.Errorf("%s: %v", r.Key, r.Primary)
		}
	}
}
