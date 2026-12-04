package main

import (
	"time"

	"deck/board"
	"deck/transcript"
)

// --demo: fake rows, with the detail tabs filled, to try the UI anywhere

func checks(states ...string) []check {
	names := []string{"lint", "rspec (1/4)", "rspec (2/4)", "rspec (3/4)", "rspec (4/4)", "brakeman", "build image"}
	var out []check
	for i, s := range states {
		c := check{Name: names[i%len(names)], State: s, Took: time.Duration(40+i*37) * time.Second}
		if s == "FAILURE" {
			c.Log = []string{"Failures:", "  1) Invoice#total rounds half to even", "     expected: 10.24",
				"          got: 10.25", "     # ./spec/models/invoice_spec.rb:88"}
		}
		out = append(out, c)
	}
	return out
}

func demoRows(now time.Time) ([]*board.Row, map[string]*detail) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	pr := func(r *board.Row) *board.Row {
		r.Key, r.Sized = "pr:"+r.Repo+"#"+itoa(r.Number), true
		r.URL = "https://github.com/" + r.Repo + "/pull/" + itoa(r.Number)
		return r
	}
	rows := []*board.Row{
		{Key: "agent:1", Group: board.Mine, Stage: board.StAgent, Project: "api", Title: "Investigate flaky checkout spec",
			Agent: "attention", Session: "1", NeedsMe: true},
		pr(&board.Row{Group: board.Iterate, Stage: board.StOpen, Repo: "acme/api", Number: 4127,
			Title: "tl/inv-12 — Round invoice totals half to even", CI: "FAILURE", Review: "APPROVED", Add: 180, Del: 42,
			Since: ago(3 * time.Hour), Threads: 1, Comments: 2, Agent: "running", Session: "2", Tended: true, Main: true, Pinned: true,
			NeedsMe: true, Task: "fix", Merge: &board.Merge{Queue: "out", CI: "FAILURE", Review: "APPROVED", State: "CHECKS_FAILING",
				Threads: 1, Comments: 2, Teams: "yes"}}),
		{Key: "place:1", Group: board.Iterate, Stage: board.StOpen, Child: true, Project: "api-4",
			Title: "detached HEAD", Agent: "idle", Since: ago(time.Hour), Faded: true},
		{Key: "local:1", Group: board.Mine, Stage: board.StLocal, Project: "web", Title: "dark-mode-toggle",
			Review: "NO_PR", Ahead: 3, Changed: 5, Since: ago(10 * time.Minute), NeedsMe: true, Home: "/c/web",
			Push: &board.Push{Clone: "/c/web", Branch: "dark-mode-toggle", Upstream: "none", Commits: 3}},
		pr(&board.Row{Group: board.Iterate, Stage: board.StAuto, Repo: "acme/web", Number: 981,
			Title: "Show the deploy banner only to admins", CI: "SUCCESS", Review: "REVIEW_REQUIRED", Add: 12, Del: 3,
			Since: ago(26 * time.Hour), Auto: true, PlainSize: true, Faded: true, Task: "fix"}),
		pr(&board.Row{Group: board.Iterate, Stage: board.StOpen, Repo: "acme/api", Number: 4133,
			Title: "Drop the legacy webhooks table", CI: "PENDING", Review: "DRAFT", Add: 4, Del: 610,
			Since: ago(40 * time.Minute), NeedsMe: true, Task: "fix", Merge: &board.Merge{Queue: "page"}}),
		pr(&board.Row{Group: board.Shipping, Stage: board.StQueued, Repo: "acme/api", Number: 4102,
			Title: "Log the request id in Sidekiq jobs", CI: "PENDING", Review: "QUEUED", Add: 30, Del: 4, QueuePos: 2,
			ETA: 12 * time.Minute, PlainSize: true, Faded: true, Merge: &board.Merge{Queue: "in"}}),
		pr(&board.Row{Group: board.Shipping, Stage: board.StDeploying, Repo: "acme/web", Number: 970,
			Title: "Fix the date picker in Safari", CI: "", Review: "DEPLOYING", Add: 20, Del: 11,
			Since: ago(8 * time.Minute), PlainSize: true, Faded: true}),
		pr(&board.Row{Group: board.Shipping, Stage: board.StDeployed, Repo: "acme/api", Number: 4090,
			Title: "Speed up the invoices index", Review: "DEPLOYED", Add: 70, Del: 66,
			Since: ago(4 * time.Hour), PlainSize: true, Faded: true}),
		pr(&board.Row{Group: board.Review, Stage: board.StReview, Repo: "acme/api", Number: 4120,
			Title: "Cache exchange rates for an hour", Author: "bob", CI: "SUCCESS", Review: "REVIEW_REQUIRED",
			Tint: "yellow", Add: 96, Del: 20, Since: ago(5 * time.Hour), NeedsMe: true, Task: "review"}),
		pr(&board.Row{Group: board.Review, Stage: board.StReview, Repo: "acme/web", Number: 975,
			Title: "Upgrade to Rails 8.1", Author: "dependabot", CI: "FAILURE", Review: "REVIEW_REQUIRED", Tint: "red",
			Add: 1400, Del: 900, Since: ago(30 * time.Hour), Faded: true, Task: "review"}),
		pr(&board.Row{Group: board.Review, Stage: board.StTeam, Repo: "acme/api", Number: 4111,
			Title: "Add an index on payments.reference", Author: "dave", CI: "SUCCESS", Review: "REVIEW_TEAM",
			Add: 8, Del: 0, Since: ago(2 * time.Hour), Faded: true, Task: "review"}),
	}
	for _, r := range rows {
		r.Search = lower(r.Label() + " " + r.Repo + " " + r.Title + " " + r.Author + " " + r.Project + " " +
			map[board.Group]string{board.Mine: ":mine", board.Iterate: ":mine", board.Review: ":review", board.Shipping: ":mine :shipping"}[r.Group] +
			map[bool]string{true: " :todo"}[r.NeedsMe])
	}
	details := map[string]*detail{
		"pr:acme/api#4127": {
			Checks: checks("SUCCESS", "SUCCESS", "FAILURE", "SUCCESS", "SUCCESS", "SUCCESS", "SUCCESS"),
			Threads: []thread{
				{Path: "app/models/money.rb", Line: 31, Author: "bob", Body: "Shouldn't this live in the **currency**, not `Money`? Yen has [no minor unit](https://en.wikipedia.org/wiki/ISO_4217).\n\n```suggestion\n    currency.round(amount)\n```", Replies: 1, Resolved: false},
				{Path: "db/migrate/20261201_backfill.rb", Line: 12, Author: "carol", Body: "Batch this, 2k rows at once locks the table.", Replies: 2, Resolved: true},
			},
			Files: []file{{Path: "app/models/money.rb", Add: 48, Del: 12}, {Path: "app/models/invoice.rb", Add: 22, Del: 18},
				{Path: "db/migrate/20261201_backfill.rb", Add: 61, Del: 0}, {Path: "spec/models/invoice_spec.rb", Add: 40, Del: 10}}},
		"pr:acme/api#4120": {
			Checks: checks("SUCCESS", "SUCCESS", "SUCCESS", "SUCCESS"),
			Files:  []file{{Path: "app/services/rates.rb", Add: 60, Del: 20}, {Path: "spec/services/rates_spec.rb", Add: 36, Del: 0}}},
	}
	for _, d := range details {
		d.static = true
	}
	return rows, details
}

// The demo agents' transcripts, by session
func demoLogs() map[string]*agentLog {
	t := func(kind transcript.Kind, name, text string, lines int) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text, Lines: lines}
	}
	return map[string]*agentLog{
		"1": {static: true, entries: []transcript.Entry{
			t(transcript.Prompt, "", "The checkout spec fails one run in five on CI: find out why", 0),
			t(transcript.Tool, "Bash", "bin/rspec spec/features/checkout_spec.rb --seed 4412", 0),
			t(transcript.Result, "", "1 example, 1 failure\n\nFailures:\n  1) Checkout pays by card", 5),
			t(transcript.Tool, "Read", "spec/features/checkout_spec.rb", 0),
			t(transcript.Result, "", "     1\tRSpec.feature \"Checkout\" do", 120),
			t(transcript.Text, "", "It waits on the payment iframe with a **fixed sleep**: under load the iframe loads later.\n\n"+
				"| Option | Cost |\n|---|---|\n| Wait on `ready` | a helper |\n| Retry the spec | hides it |\n\n"+
				"Should I replace the sleep with a wait on the iframe's ready event, or retry the spec?", 0),
		}},
		"2": {static: true, entries: []transcript.Entry{
			t(transcript.Prompt, "", "/fix acme/api#4127", 0),
			t(transcript.Tool, "Bash", "gh pr checks 4127", 0),
			t(transcript.Result, "", "rspec (2/4)\tfail\t3m12s", 7),
			t(transcript.Text, "", "rspec (2/4) fails on Invoice#total: it expects 10.24, gets 10.25. Fixing the rounding.", 0),
			t(transcript.Tool, "Edit", "app/models/money.rb", 0),
			t(transcript.Result, "", "The file app/models/money.rb has been updated.", 1),
			t(transcript.Tool, "Bash", "bin/rspec spec/models/invoice_spec.rb", 0),
		}},
	}
}
