package main

import (
	"cmp"
	"os/exec"
	"strings"
	"time"

	"deck/agentd/wire"
	"deck/board"
	"deck/source"
	"deck/transcript"

	tea "github.com/charmbracelet/bubbletea"
)

// --demo: fake rows, with the detail tabs filled, to try the UI anywhere

func checks(states ...string) []check {
	names := []string{"lint", "rspec (1/4)", "rspec (2/4)", "rspec (3/4)", "rspec (4/4)", "brakeman", "build image"}
	var out []check
	for i, s := range states {
		c := check{Name: names[i%len(names)], State: s, Took: time.Duration(40+i*37) * time.Second}
		if s == "FAILURE" {
			c.Log = []logLine{{Text: "spec/models/invoice_spec.rb:88", Strong: true},
				{Text: "  expected: 10.24"}, {Text: "  got: 10.25"}, {Text: "412 examples, 1 failure"}}
		}
		out = append(out, c)
	}
	return out
}

func demoRows(now time.Time) ([]*board.Row, map[string]*detail) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	// A Sentry issue's row, as board makes them
	issue := func(is *board.Issue, last time.Time, needsMe bool) *board.Row {
		return &board.Row{Key: "sentry:" + is.ID, Group: board.Errors, Stage: board.StIssue, Project: is.Short,
			Title: board.IssueTitle(is), Author: is.Short, CI: strings.ToUpper(is.Level), Review: strings.ToUpper(is.Substatus), Since: last,
			URL: "https://acme.sentry.io/issues/" + is.ID + "/", Home: "/c/api", Issue: is, NeedsMe: needsMe, Faded: !needsMe}
	}
	// A Linear ticket's row, as board makes them
	ticket := func(t *board.Ticket, updated time.Time, needsMe bool) *board.Row {
		if !t.Unassigned {
			t.Assignee = "me" // (as linear-issues lists them)
		}
		t.Creator = cmp.Or(t.Creator, "Hugo Ferrand")
		return &board.Row{Key: board.TicketKey(t.ID), Group: board.Plan, Stage: board.StTicket, Project: t.ID,
			Title: t.Title, Author: t.ID, CI: board.TicketFace(t), Review: board.PriorityFace(t.Priority), Since: updated,
			URL: "https://linear.app/acme/issue/" + lower(t.ID), Home: "/c/api", Ticket: t, NeedsMe: needsMe, Faded: !needsMe}
	}
	pr := func(r *board.Row) *board.Row {
		r.Key, r.Sized = "pr:"+r.Repo+"#"+itoa(r.Number), true
		r.Creator = "alice" // (mine: as merge-queue lists them)
		if r.Group == board.Review {
			r.Creator = r.Author
		}
		r.URL = "https://github.com/" + r.Repo + "/pull/" + itoa(r.Number)
		return r
	}
	rows := []*board.Row{
		{Key: "agent:1", Group: board.Mine, Stage: board.StAgent, Project: "api", Title: "Investigate flaky checkout spec",
			Agent: "attention", Session: "1", NeedsMe: true},
		pr(&board.Row{Group: board.Iterate, Stage: board.StOpen, Repo: "acme/api", Number: 4127,
			Title: "Round invoice totals half to even", Author: "tl/inv-12", CI: "FAILURE", CIRunning: true, Review: "APPROVED", Add: 180, Del: 42,
			Since: ago(3 * time.Hour), Threads: 1, Comments: 2, Agent: "running", Session: "2", Tended: true, Main: true, Pinned: true,
			NeedsMe: true, Reasons: []string{"ci"}, Task: "fix", Merge: &board.Merge{Queue: "out", CI: "FAILURE", Review: "APPROVED", State: "CHECKS_FAILING",
				Threads: 1, Comments: 2, Teams: "yes"}}),
		{Key: "place:1", Group: board.Iterate, Stage: board.StOpen, Child: true, Project: "api-4",
			Title: "detached HEAD", Agent: "idle", Since: ago(time.Hour), Faded: true},
		{Key: "local:1", Group: board.Mine, Stage: board.StLocal, Project: "web", Title: "dark-mode-toggle",
			Review: "NO_PR", Ahead: 3, Changed: 5, Lines: board.Lines{Added: 8, Removed: 2}, Since: ago(10 * time.Minute), NeedsMe: true, Home: "/c/web",
			Unpushed: true},
		pr(&board.Row{Group: board.Iterate, Stage: board.StAuto, Repo: "acme/web", Number: 981,
			Title: "Show the deploy banner only to admins", CI: "SUCCESS", Review: "REVIEW_REQUIRED", Add: 12, Del: 3,
			Since: ago(26 * time.Hour), Auto: true, PlainSize: true, Faded: true, Task: "fix"}),
		pr(&board.Row{Group: board.Iterate, Stage: board.StOpen, Repo: "acme/api", Number: 4133,
			Title: "Drop the legacy webhooks table", CI: "PENDING", Review: "DRAFT", Add: 4, Del: 610,
			Since: ago(40 * time.Minute), Threads: 2, NeedsMe: true, Task: "fix", Merge: &board.Merge{Queue: "page"}}),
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
			Title: "Cache exchange rates for an hour", Author: "bob", Stack: "1/2", CI: "SUCCESS", Review: "REVIEW_REQUIRED",
			Tint: "yellow", Add: 96, Del: 20, Since: ago(5 * time.Hour), Threads: 1, NeedsMe: true, Task: "review"}),
		pr(&board.Row{Group: board.Review, Stage: board.StReview, Repo: "acme/web", Number: 975,
			Title: "Upgrade to Rails 8.1", Author: "dependabot", Bot: true, CI: "FAILURE", Review: "REVIEW_REQUIRED", Tint: "red",
			Add: 1400, Del: 900, Since: ago(30 * time.Hour), Faded: true, Task: "review"}),
		pr(&board.Row{Group: board.Review, Stage: board.StTeam, Repo: "acme/api", Number: 4111,
			Title: "Add an index on payments.reference", Author: "dave", CI: "SUCCESS", Review: "REVIEW_TEAM",
			Add: 8, Del: 0, Since: ago(2 * time.Hour), Faded: true, Task: "review"}),
		issue(&board.Issue{ID: "101", Short: "API-3F2", Level: "error", Substatus: "regressed", Priority: "high",
			Type: "Money::RoundingError", Message: "cannot round a negative total (Money::RoundingError)",
			Culprit: "InvoicesController#show", File: "app/models/money.rb", Func: "round", Assignee: "me",
			Project: "api", Events: 310, Day: 42, Users: 7, First: ago(9 * 24 * time.Hour), Unhandled: true},
			ago(3*time.Minute), true),
		issue(&board.Issue{ID: "102", Short: "API-3D9", Level: "warning", Substatus: "new", Priority: "medium",
			Type: "Faraday::TimeoutError", Message: "Net::ReadTimeout with #<TCPSocket:(closed)>",
			Culprit: "Sidekiq/ExchangeRatesJob", File: "app/services/rates.rb", Func: "fetch", Assignee: "me",
			Project: "api", Events: 4, Day: 4, First: ago(5 * time.Hour)}, ago(50*time.Minute), true),
		issue(&board.Issue{ID: "103", Short: "API-2Z1", Level: "error", Substatus: "escalating", Priority: "high",
			Type: "Stripe::RateLimitError", Message: "Too many requests made to the API too quickly",
			Culprit: "Sidekiq/PayoutsJob", File: "app/jobs/payouts_job.rb", Func: "perform", Assignee: "#payments",
			Project: "api", Events: 1200, Day: 800, First: ago(30 * 24 * time.Hour)}, ago(time.Minute), false),
		ticket(&board.Ticket{ID: "INV-28", Title: "Export invoices as Factur-X", State: "Todo", Type: "unstarted",
			Priority: 3, Estimate: "5", Team: "Invoicing", Project: "E-invoicing", Cycle: "no", Done: 1, Subs: 3, Mine: 1},
			ago(2*24*time.Hour), false),
		ticket(&board.Ticket{ID: "INV-29", Title: "Validate Factur-X against the EN 16931 schematron", State: "Triage",
			Type: "triage", Priority: 4, Team: "Invoicing", Project: "E-invoicing", Parent: "INV-28"}, ago(6*time.Hour), true),
		ticket(&board.Ticket{ID: "INV-31", Title: "Credit notes can't take a total below zero", State: "Triage", Type: "triage",
			Priority: 1, Due: now.Add(20 * time.Hour), Team: "Invoicing", Labels: []string{"bug"}, Cycle: "yes"},
			ago(25*time.Minute), true),
		ticket(&board.Ticket{ID: "INV-12", Title: "Invoice totals off by a cent", State: "In Review", Type: "started",
			Priority: 2, Estimate: "2", Team: "Invoicing", Project: "E-invoicing", Started: ago(3 * 24 * time.Hour), Cycle: "yes",
			PRs: map[string]string{"acme/api#4127": "OPEN"}},
			ago(3*time.Hour), false),
	}
	// Tagged as board tags real ones (roughly)
	tag := func(yes bool, t string) string {
		if yes {
			return t
		}
		return ""
	}
	for _, r := range rows {
		board.Tag(r, tag(r.Group == board.Review, ":review"), tag(r.Group == board.Errors, ":sentry"),
			tag(r.Ticket != nil, ":linear"), tag(r.Agent != "", ":agent"), tag(r.Unpushed, ":unpushed"),
			tag(r.Stack != "", ":stacked"), tag(r.Home != "" || r.Child, ":local"),
			tag(r.Number != 0 && (r.Stage == board.StOpen || r.Stage == board.StAuto), ":open"))
	}
	details := map[string]*detail{
		"pr:acme/api#4127": {
			Checks:            checks("SUCCESS", "SUCCESS", "FAILURE", "SUCCESS", "SUCCESS", "SUCCESS", "SUCCESS"),
			ApprovalsRequired: 2, Approvals: 1,
			Description: "Totals rounded half up, by `Money`: off by a cent on some invoices (INV-12).\n\n" +
				"## Changes\n\n- Round in the currency, to its exponent\n- Backfill the totals already issued",
			Reviewers: []reviewer{
				{Name: "Invoicing", Team: true, CodeOwner: true, State: "REQUESTED", Members: []reviewer{{Name: "dave", State: "REQUESTED"}}},
				{Name: "Platform", Team: true, State: "APPROVED", Members: []reviewer{{Name: "erin", State: "APPROVED", Stale: true}}},
				{Name: "bob", State: "CHANGES_REQUESTED", Again: true},
				{Name: "review-bot", Bot: true, State: "COMMENTED"},
			},
			Threads: []thread{
				{ID: "t1", Comment: "k1", URL: "https://github.com/acme/api/pull/4127#discussion_r1", Path: "app/models/money.rb", Start: 30, Line: 31, Author: "bob", Body: "Shouldn't this live in the **currency**, not `Money`? Yen has [no minor unit](https://en.wikipedia.org/wiki/ISO_4217).\n\n```suggestion\n    currency.round(amount)\n```",
					Replies: 1, Resolved: false, Review: "r1", At: ago(5 * time.Hour),
					Hunk: []string{"   # Half up, to the minor unit", "   def round(amount)", "-    amount.round(2)",
						"+    exponent = currency.exponent", "+    amount.round(exponent)"}, HunkOld: 28, HunkNew: 28,
					Comments: []comment{{ID: "k2", URL: "https://github.com/acme/api/pull/4127#discussion_r2", Author: "alice", Body: "Fair: moving it in the next commit.", At: ago(4 * time.Hour), Mine: true,
						Reactions: []reaction{{Content: "THUMBS_UP", Count: 1}}}}},
				{ID: "t2", Comment: "k3", Path: "db/migrate/20261201_backfill.rb", Line: 12, Author: "carol", Body: "Batch this, 2k rows at once locks the table.", Replies: 2, Resolved: true,
					Review: "r2", At: ago(26 * time.Hour)},
			},
			Reviews: []review{
				{ID: "r1", URL: "https://github.com/acme/api/pull/4127#pullrequestreview-1", Author: "bob", State: "CHANGES_REQUESTED", Body: "Rounding belongs to the currency: one change before it goes.", At: ago(5 * time.Hour)},
				{ID: "r2", Author: "carol", State: "COMMENTED", At: ago(26 * time.Hour)},
				{ID: "r3", Author: "erin", State: "APPROVED", At: ago(2 * time.Hour)},
			},
			Comments: []comment{
				{ID: "c1", URL: "https://github.com/acme/api/pull/4127#issuecomment-1", Author: "dave", Body: "Deploying this needs the rates refreshed first: I'll do it Monday.", At: ago(3 * time.Hour),
					Reactions: []reaction{{Content: "THUMBS_UP", Count: 2, Mine: true}, {Content: "EYES", Count: 1}}},
			}},
		"pr:acme/api#4120": {
			Checks: checks("SUCCESS", "SUCCESS", "SUCCESS", "SUCCESS")},
	}
	rows[2].Parent = rows[1] // api-4: a checkout of #4127
	for _, r := range rows { // API-3F2: its agent on it
		if r.Key == "sentry:101" {
			r.Session, r.Agent, r.Tended = "3", "done", true
		}
	}
	// API-3D9: under #4120, linking it
	for i, r := range rows {
		if r.Key != "sentry:102" {
			continue
		}
		rows = append(rows[:i], rows[i+1:]...)
		for j, p := range rows {
			if p.Key == "pr:acme/api#4120" {
				r.Child, r.Parent, r.Group, r.Stage = true, p, p.Group, p.Stage
				r.Issue.PRs = []string{"acme/api#4120"}
				rows = append(rows[:j+1], append([]*board.Row{r}, rows[j+1:]...)...)
				break
			}
		}
		break
	}
	// INV-29: a sub-issue of INV-28, under it
	for _, r := range rows {
		if r.Key == "linear:INV-29" {
			for _, p := range rows {
				if p.Key == "linear:INV-28" {
					r.Child, r.Parent = true, p
				}
			}
		}
	}
	// INV-12: under #4127, its branch naming it (as the board puts it)
	for i, r := range rows {
		if r.Key != "linear:INV-12" {
			continue
		}
		rows = append(rows[:i], rows[i+1:]...)
		for j, p := range rows {
			if p.Key == "pr:acme/api#4127" {
				r.Child, r.Parent, r.Group, r.Stage = true, p, p.Group, p.Stage
				rows = append(rows[:j+2], append([]*board.Row{r}, rows[j+2:]...)...) // after its checkout
				break
			}
		}
		break
	}

	// The others': made up from their rows, for each tab to show something
	for i, r := range rows {
		if key := detailKey(r); key != "" && details[key] == nil {
			details[key] = demoDetail(r, i)
		}
	}
	for _, d := range details {
		d.static = true
	}
	for _, r := range rows {
		r.SetLevel(demoLevel(r))
	}
	return rows, details
}

// demoLevel: a demo row's level, as the board would tell it from what the
// row is (lit as it's made: NeedsMe)
func demoLevel(r *board.Row) board.Level {
	switch {
	case !r.NeedsMe:
		return board.None
	case r.Agent == "attention":
		return board.Blocked
	case r.Agent == "done":
		return board.Done
	case r.Group == board.Errors:
		return board.Sentry
	case r.Group == board.Plan || r.Group == board.Review:
		return board.Quiet
	case r.Stage == board.StLocal:
		return board.Work
	}
	return board.MyPR
}

// demoDetail: a pull request's details as its row tells them: checks to
// its CI's state, its open threads (resolved ones besides). i: which of
// the made-up ones it gets
// demoSpaces: the projects' view's, as linear-projects would list them:
// two projects of mine (one with nothing open), my team's board
func demoSpaces(now time.Time) ([]board.Space, []*board.Row) {
	at := func(d time.Duration) string { return itoa(int(now.Add(-d).Unix())) }
	space := func(kind, id, name, state, team string) source.Record {
		return source.Record{"kind": kind, "id": id, "title": name, "state": state, "team": team, "space": kind + ":" + id,
			"url": "https://linear.app/acme/project/" + id}
	}
	ticket := func(id, title, state, typ, prio, space, project, parent, labels, assignee string, ago time.Duration) source.Record {
		return source.Record{"kind": "ticket", "id": id, "title": title, "state": state, "type": typ, "priority": prio,
			"space": space, "team": "Invoicing", "project": project, "parent": parent, "labels": labels, "assignee": assignee,
			"updated": at(ago), "url": "https://linear.app/acme/issue/" + id}
	}
	return board.Spaces([]source.Record{
		space("project", "p1", "E-invoicing", "In Progress", "Invoicing"),
		space("project", "p2", "Credit notes", "Planned", "Invoicing"),
		space("team", "t1", "Invoicing", "-", "INV"),
		ticket("INV-28", "Export invoices as Factur-X", "In Progress", "started", "3", "project:p1", "E-invoicing", "-", "Feature", "me", 2*24*time.Hour),
		ticket("INV-29", "Validate Factur-X against the EN 16931 schematron", "Todo", "unstarted", "4", "project:p1", "E-invoicing", "INV-28", "-", "-", 6*time.Hour),
		ticket("INV-33", "Send invoices through Chorus Pro", "Todo", "unstarted", "2", "project:p1", "E-invoicing", "-", "Feature,Backend", "Alice Martin", 3*time.Hour),
		ticket("INV-35", "Pick the PDP to register with", "Triage", "triage", "0", "project:p1", "E-invoicing", "-", "-", "-", time.Hour),
		ticket("INV-26", "Number invoices per fiscal year", "Done", "completed", "3", "project:p1", "E-invoicing", "-", "-", "me", 3*24*time.Hour),
		ticket("INV-27", "Stamp invoices with a QR code", "Canceled", "canceled", "4", "project:p1", "E-invoicing", "-", "-", "Alice Martin", 5*24*time.Hour),
		ticket("INV-31", "Credit notes can't take a total below zero", "Backlog", "backlog", "1", "team:t1", "-", "-", "Bug", "Bob Durand", 25*time.Minute),
		ticket("INV-40", "Rename the invoices index columns", "Backlog", "backlog", "4", "team:t1", "-", "-", "-", "-", 4*24*time.Hour),
	}, []source.Record{{"id": "INV-28", "subs": "1/2", "prs": "acme/api#4127:OPEN"}}, nil, demoLabels, "/c/api") // as linear-issues lists it
}

// demoLabels: the demo's linear settings (see board.Labels): Backend mine,
// Frontend the others', a bug glyph for Bug (md bug, escaped: kept as is)
var demoLabels = board.Labels{Mine: []string{"Backend"}, Others: []string{"Frontend"},
	Glyphs: map[string]string{"Bug": "\U000F00E4"}}

func demoDetail(r *board.Row, i int) *detail {
	var d detail
	switch r.CI {
	case "FAILURE":
		d.Checks = checks("SUCCESS", "FAILURE", "SUCCESS", "SUCCESS", "SKIPPED")
	case "PENDING":
		d.Checks = checks("SUCCESS", "PENDING", "PENDING", "SUCCESS", "SKIPPED")
		for j := range d.Checks {
			d.Checks[j].Running = d.Checks[j].State == "PENDING"
		}
	default:
		d.Checks = checks("SUCCESS", "SUCCESS", "SUCCESS", "SUCCESS", "SKIPPED")
	}
	d.Checks = append(d.Checks, check{Name: "Required approvals", State: "FAILURE", Ignored: true})

	said := []thread{
		{Path: "app/models/account.rb", Line: 14, Author: "carol", Body: "Could this be a **scope**? We filter on it in `AccountsController` too."},
		{Path: "config/routes.rb", Line: 52, Author: "bob", Body: "Nit: keep these sorted.\n\n```suggestion\n  resources :invoices\n  resources :payments\n```"},
		{Path: "spec/requests/webhooks_spec.rb", Line: 8, Author: "dave", Body: "> drop the table in the same deploy\n\nThe old workers still write to it until they're replaced: drop it in a second one?"},
	}
	for j := 0; j < 2; j++ {
		t := said[(i+j)%len(said)]
		t.Resolved, t.Replies = j >= r.Threads, j+1
		d.Threads = append(d.Threads, t)
	}
	return &d
}

// demoUnspawned: m's whys of agents not started, made up (one: a red egg),
// dismissed in memory
// newDemo: deck on the demo's rows, its actions stubbed: nothing run
// (agents, trackers, the merge queue, Linear's edits, the browser)
func newDemo(filter string) *model {
	now := time.Now()
	rows, details := demoRows(now)
	spaces, tickets := demoSpaces(now)
	m := newModel(append(rows, tickets...), board.Status{Spaces: spaces}, filter)
	m.details, m.logs, m.where, m.issues = details, demoLogs(now), nil, demoIssues(now)
	for _, l := range m.logs {
		l.typed = typedPrompts(promptTexts(l.entries), nil)
	}
	m.tickets = demoTickets(now)
	demoUnspawned(m)
	m.crews = demoCrews(now)
	m.running = map[string]wire.Info{"1": {Tokens: 116_000, Window: 200_000}, "2": {Cost: 11.13, Tokens: 158_000, Window: 200_000},
		"3": {Tokens: 186_000, Window: 200_000}} // (their contexts: see context.go)
	ran := make(chan error)
	close(ran)
	m.act = func([]string, string, ...string) (<-chan error, error) { return ran, nil }
	m.sh = demoSh
	m.refresh = func(...string) tea.Cmd { return func() tea.Msg { return refreshedMsg{} } }
	m.login = func() error { return nil } // (signed in at once: no browser)
	m.focus = func(string) bool { return false }
	m.clip = func(string) error { return nil }
	m.exec = func(*exec.Cmd, tea.ExecCallback) tea.Cmd { m.say("No review in the demo"); return nil }
	m.job = func(*nvimJob, func(bool, error) tea.Msg) tea.Cmd {
		m.nvimUp = false
		m.say("No neovim in the demo")
		return nil
	}
	return m
}

func demoUnspawned(m *model) {
	whys := map[string]string{"acme/api#4111": "could not fetch acme/api#4111"}
	m.readUnspawned = func() map[string]string { return whys }
	m.dismiss = func(pr string) error { delete(whys, pr); return nil }
	m.unspawned = whys
}

// demoIssues: the demo issues' latest events, by id (one: still to fetch,
// failing)
func demoIssues(now time.Time) map[string]*issueEvent {
	ev := &issueEvent{fetched: fetched{static: true}}
	ev.Tags.Environment, ev.Tags.Release = "production", "9f3c2a17be"
	ev.Exceptions = append(ev.Exceptions, struct {
		Type, Value string
		Frames      []frame
	}{"Money::RoundingError", "cannot round a negative total", []frame{
		{"app/models/money.rb", 31, "round", []codeLine{{28, "  def round(mode = :half_up)"},
			{29, "    return self if cents.zero?"}, {30, ""},
			{31, "    raise RoundingError, \"cannot round a negative total\" if cents.negative?"},
			{32, "    Money.new(cents.round(mode), currency)"}, {33, "  end"}}},
		{"app/models/invoice.rb", 58, "total", nil},
		{"app/controllers/invoices_controller.rb", 12, "show", nil}}}, struct {
		Type, Value string
		Frames      []frame
	}{"ArgumentError", "negative amount: -10.25", []frame{{"app/models/credit_note.rb", 22, "amount", nil}}})
	late := &issueEvent{fetched: fetched{static: true, at: now, err: "Could not fetch its latest event from Sentry: timed out"}}
	timeout := &issueEvent{fetched: fetched{static: true}} // no stack: the issue's file
	timeout.Tags.Environment = "production"
	return map[string]*issueEvent{"101": ev, "102": timeout, "103": late}
}

// demoTickets: the demo tickets' details, by id (one: still to fetch,
// failing)
func demoTickets(now time.Time) map[string]*ticketDetail {
	urgent := &ticketDetail{fetched: fetched{static: true}}
	urgent.Issue.Description = "Issuing a credit note for more than the invoice left raises `Money::RoundingError`.\n\n" +
		"- reproduce it on a draft invoice\n- clamp the total, or refuse the note with a clear message"
	urgent.Issue.Relations.BlockedBy = []relation{{"INV-30"}}
	carol := ticketComment{ID: "c1", Body: "Two customers hit it this morning, see API-3F2.", CreatedAt: now.Add(-40 * time.Minute)}
	carol.Author.Name = "Carol"
	reply := ticketComment{ID: "c2", ParentID: "c1", Body: "Looking into it: the rounding runs before the clamp.", CreatedAt: now.Add(-25 * time.Minute)}
	reply.Author.Name = "Dave"
	urgent.Comments = []ticketComment{carol, reply}
	review := &ticketDetail{fetched: fetched{static: true}}
	review.Issue.Description = "Totals round half up, they should round half to even."
	review.Issue.Attachments = []struct{ Title, URL string }{{"Round invoice totals half to even", "https://github.com/acme/api/pull/4127"}}
	late := &ticketDetail{fetched: fetched{static: true, at: now, err: "Could not fetch it from Linear: timed out"}}
	sub := &ticketDetail{fetched: fetched{static: true}}
	sub.Issue.Description = "Run the generated XML through the official schematron in CI."
	return map[string]*ticketDetail{"INV-31": urgent, "INV-12": review, "INV-28": late, "INV-29": sub}
}

// The demo agents' subagents, by session (see subagents.go)
func demoCrews(now time.Time) map[string]transcript.Crew {
	ago := func(s int) time.Time { return now.Add(-time.Duration(s) * time.Second) }
	return map[string]transcript.Crew{"2": {Prompted: ago(200), Subagents: []transcript.Subagent{
		{ID: "a", About: "Rounding review", Started: ago(130), Last: ago(2), Tool: "Grep", On: "round(", Tokens: 61_000, Stepped: 14,
			Steps: []transcript.Step{{Tool: "Read", Text: "app/models/money.rb"}, {Text: "Two callers round before they sum: looking for others."}, {Tool: "Grep", Text: "round("}}},
		{ID: "b", About: "Invoice specs", Started: ago(128), Last: ago(5), Tool: "Read", On: "spec/models/invoice_spec.rb", Tokens: 48_000, Stepped: 2,
			Steps: []transcript.Step{{Tool: "Glob", Text: "spec/models/*invoice*"}, {Tool: "Read", Text: "spec/models/invoice_spec.rb"}}},
		{ID: "c", About: "Credit notes", Started: ago(128), Last: ago(36), State: transcript.SubDone, Said: "No other caller rounds a negative total", Tokens: 35_000},
	}, Tasks: []transcript.Task{
		{ID: "d", About: "Start the Rails server", Command: "bin/rails server -p 3000", Started: ago(2530),
			Output: []string{"=> Booting Puma", "* Listening on http://127.0.0.1:3000", "Use Ctrl-C to stop"}},
		{ID: "e", About: "Backfill run 12: status changes, stalls", Command: "/tmp/watch_run.sh 12", Monitor: true, Started: ago(720), Until: ago(-1080), Told: 5,
			Events: []transcript.Event{{At: ago(600), Text: "start -> running (ticks=481)"}, {At: ago(60), Text: "progress: ticks=675"}}},
		{ID: "f", About: "Wait for the benchmark's re-run", Command: "gh run watch", Started: ago(1900), Ended: ago(1180), State: transcript.SubDone},
		{ID: "g", About: "Run the slow specs", Command: "bin/rspec --tag slow", Started: ago(900), Ended: ago(660), State: transcript.SubFailed, How: "exit 1"},
	}}}
}

// The demo agents' transcripts, by session
func demoLogs(now time.Time) map[string]*agentLog {
	t := func(kind transcript.Kind, name, text string, lines int) transcript.Entry {
		return transcript.Entry{Kind: kind, Name: name, Text: text, Lines: lines}
	}
	return map[string]*agentLog{
		"1": {static: true, entries: []transcript.Entry{
			t(transcript.Prompt, "", "The checkout spec fails one run in five on CI: find out why", 0),
			t(transcript.Tool, "Bash", "bin/rspec spec/features/checkout_spec.rb --seed 4412", 0),
			t(transcript.Result, "", "1 example, 1 failure\n\nFailures:\n  1) Checkout pays by card\n\n"+
				"     Failure/Error: within_frame(\"payment\") { fill_in \"Card\", with: card }\n\n"+
				"     Capybara::ElementNotFound:\n       Unable to find iframe \"payment\"\n"+
				"     # ./spec/support/checkout.rb:18:in 'pay_by_card'\n     # ./spec/features/checkout_spec.rb:31\n\n"+
				"Finished in 14.2 seconds\nRandomized with seed 4412", 14),
			t(transcript.Tool, "Read", "spec/features/checkout_spec.rb", 0),
			t(transcript.Result, "", "     1\tRSpec.feature \"Checkout\" do", 120),
			t(transcript.Text, "", "It waits on the payment iframe with a **fixed sleep**: under load the iframe loads later.\n\n"+
				"| Option | Cost |\n|---|---|\n| Wait on `ready` | a helper |\n| Retry the spec | hides it |\n\n"+
				"Should I replace the sleep with a wait on the iframe's ready event, or retry the spec?", 0),
		}},
		"3": {static: true, entries: []transcript.Entry{
			t(transcript.Prompt, "", "Investigate the Sentry issue API-3F2 (https://acme.sentry.io/issues/101/): RoundingError: cannot round a negative total", 0),
			t(transcript.Tool, "Read", "app/models/money.rb", 0),
			t(transcript.Result, "", "    31\t    raise RoundingError, \"cannot round a negative total\" if negative?", 80),
			t(transcript.Text, "", "Credit notes make totals negative since **#4090** (deployed 4h ago): `Money#round` never expected one. "+
				"It's ours (`app/models/money.rb`). Fix: round the absolute value, keep the sign. Shall I?", 0),
		}},
		"2": {static: true, asked: now.Add(-200 * time.Second), entries: []transcript.Entry{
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

// demoSh: what the demo's rows fetch: #4127's diff (its Code tab's: several
// files, one viewed, one noise, a line past any window, a resolved thread:
// for é to go through), nothing else
func demoSh(fn string, args ...string) (string, error) {
	mine := strings.Join(args, " ") == "acme/api 4127"
	switch {
	case fn == "github_noise":
		return `["*.lock"]`, nil
	case fn == "github_viewed" && mine:
		return `{"id": "PR_1", "files": {"spec/models/money_spec.rb": "VIEWED"}}`, nil
	case fn == "github_viewed":
		return `{"id": "PR_1", "files": {}}`, nil
	case fn == "github_pr_diff" && mine:
		return demoDiff, nil
	}
	return "", nil
}

const demoDiff = `diff --git a/app/models/money.rb b/app/models/money.rb
--- a/app/models/money.rb
+++ b/app/models/money.rb
@@ -28,4 +28,5 @@ class Money
   # Half up, to the minor unit
   def round(amount)
-    amount.round(2)
+    exponent = currency.exponent
+    amount.round(exponent)
   end
@@ -52,4 +53,5 @@ class Money
   def split(parts)
     share = cents / parts
+    # What's left over goes to the first ones, a cent each: nothing is lost, whatever the number of parts, and their sum is the total again once we round it
     rest = cents % parts
   end
diff --git a/app/models/currency.rb b/app/models/currency.rb
--- a/app/models/currency.rb
+++ b/app/models/currency.rb
@@ -8,3 +8,7 @@ class Currency
   attr_reader :code
 
+  # How many decimals it has: none for the yen, what we round to
+  def exponent
+    EXPONENTS.fetch(code, 2)
+  end
   def symbol
diff --git a/db/migrate/20261201_backfill.rb b/db/migrate/20261201_backfill.rb
new file mode 100644
--- /dev/null
+++ b/db/migrate/20261201_backfill.rb
@@ -0,0 +1,17 @@
+class Backfill < ActiveRecord::Migration[8.1]
+  disable_ddl_transaction!
+
+  def up
+    Invoice.issued.in_batches(of: 2_000) do |batch|
+      batch.each do |invoice|
+        total = Money.round(invoice.lines.sum(&:amount))
+        next if total == invoice.total
+
+        invoice.update_columns(total: total)
+      end
+      sleep 0.1
+    end
+  end
+
+  def down = nil
+end
diff --git a/spec/models/money_spec.rb b/spec/models/money_spec.rb
--- a/spec/models/money_spec.rb
+++ b/spec/models/money_spec.rb
@@ -14,3 +14,7 @@ describe Money do
   it "rounds half up" do
     expect(described_class.round(10.245)).to eq(10.25)
   end
+
+  it "rounds the yen to the unit" do
+    expect(described_class.round(1234.5, :jpy)).to eq(1235)
+  end
diff --git a/Gemfile.lock b/Gemfile.lock
--- a/Gemfile.lock
+++ b/Gemfile.lock
@@ -40,3 +40,4 @@ GEM
     rack (3.2.4)
+    rounding (1.0.1)
     rake (13.3.1)
     rspec (3.13.2)
`
