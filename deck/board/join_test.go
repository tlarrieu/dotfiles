package board

import (
	"strings"
	"testing"
	"time"

	"deck/source"
)

func joinInputs(agents, work []source.Record, mine, tickets []string) Inputs {
	return Inputs{Now: time.Unix(1_800_000_000, 0), Mine: records(mineHeader, mine...), Tickets: records(ticketHeader, tickets...),
		Agents: agents, AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}}, Work: work}
}

func joinPR(n, kind, title, branch string) string {
	return tab(kind, "o/api", n, "-", "REVIEW_REQUIRED", "1", "1", "0", "-", "u"+n, "q", title, "-", "SUCCESS", "REVIEW_REQUIRED", "0", "0", branch, "-", "-", "h", "yes", "-")
}

func joinTicket(id, prs string) string {
	return tab("1799999000", id, "T "+id, "In Progress", "started", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", prs, "-", "me")
}

// tree: each row's key, in from its parent; joined ones after a +
func tree(rows []*Row) string {
	var out []string
	for _, r := range rows {
		s := r.Key[strings.LastIndexAny(r.Key, "#:")+1:]
		if r.Joined != nil {
			s = "+" + s
		}
		if r.Child {
			s += "<" + r.Parent.Key[strings.LastIndexAny(r.Parent.Key, "#:")+1:]
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// A ticket goes over all its pull requests of a section, side by side, the one
// between them that shares nothing after
func TestTicketJoinsPullRequests(t *testing.T) {
	two := []string{joinPR("1", "other", "One", "me/x-1/a"), joinPR("2", "other", "Else", "b2"), joinPR("3", "other", "[X-1] Three", "b3")}
	for name, c := range map[string]struct {
		mine, tickets []string
		want          string
	}{
		"named by both":  {two, []string{joinTicket("X-1", "-")}, "X-1<1 +1 +3 2"},
		"attached to it": {two, []string{joinTicket("X-1", "o/api#2:DRAFT")}, "X-1<1 +1 +2 +3"},
		"one alone":      {two[:2], []string{joinTicket("X-1", "-")}, "X-1<1 +1 2"},
		"many to many": {two, []string{joinTicket("X-1", "-"), joinTicket("X-2", "o/api#2:OPEN,o/api#3:OPEN"), joinTicket("X-3", "o/api#1:OPEN")},
			"X-1<1 X-2<1 X-3<1 +1 +2 +3"},
		"in the Outbox, one": {[]string{two[0], joinPR("4", "queued", "[X-1] Four", "b4")}, []string{joinTicket("X-1", "-")}, "X-1<1 +1 outbox<4 +4"},
		"not known":          {two, []string{joinTicket("X-9", "-")}, "X-9 1 2 3"},
	} {
		if got := tree(Build(joinInputs(nil, nil, c.mine, c.tickets))); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// Its agent at work off its pull requests' branches, or having left work
// there: one more to come, the ticket on the Bench, on a second row over them
func TestTicketMoreComing(t *testing.T) {
	prs := []string{joinPR("1", "other", "One", "me/x-1/a"), joinPR("3", "other", "[X-1] Three", "b3")}
	for name, c := range map[string]struct {
		state, branch, ahead, changes string
		bench                         bool
	}{
		"at work":                         {"running", "-", "0", "0", true},
		"asking":                          {"attention", "me/x-1/new", "0", "0", true},
		"idle, changes left":              {"idle", "-", "0", "4", true},
		"done, commits left":              {"done", "me/x-1/new", "1", "0", true},
		"idle, nothing left":              {"idle", "-", "0", "0", false},
		"at work on a pull request's own": {"running", "b3", "0", "4", false},
	} {
		in := joinInputs(records(agentHeader, tab("1", c.state, "-", "s1", "api-3", "linear:X-1")),
			records(workHeader, tab("o/api", "/c/api", c.branch, "/c/api-3", "none", c.ahead, c.changes, "s1", "-", "1799999000", "1/1/0")),
			prs, []string{joinTicket("X-1", "o/api#8:MERGED")})
		rows := Build(in)
		r := find(t, rows, "linear:X-1")
		if on := !r.Child && r.Group == Mine; on != c.bench {
			t.Errorf("%s: on the bench %v: %s", name, on, tree(rows))
		}
		if find(t, rows, "pr:o/api#1").Joined == nil {
			t.Errorf("%s: its pull requests not joined: %s", name, tree(rows))
		}
		want := "X-1<1 +1 +3"
		if c.bench {
			want = "X-1 " + want
			twin := find(t, rows, "prs:X-1")
			if twin.Twin != r || twin.NeedsMe || twin.Blink || twin.Agent != "" || twin.Session != "" || twin.Group != Iterate {
				t.Errorf("%s: its second row: %+v", name, twin)
			}
		}
		if got := tree(rows); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		in.Mine = nil // the others merged: not to mark done, more coming
		if r := find(t, Build(in), "linear:X-1"); c.bench && c.state == "running" && (r.Blink || r.NeedsMe) {
			t.Errorf("%s: to mark done: %+v", name, r)
		}
	}
}

// An agent started for a ticket stays on its row, whichever of its pull
// requests' branches it is on: that one's row tells the changes, and needs
// nothing of me while it's at work
func TestTicketKeepsItsAgent(t *testing.T) {
	prs := []string{joinPR("1", "other", "One", "me/x-1/a"), joinPR("3", "other", "[X-1] Three", "b3")}
	agent := func(s, state, on string) source.Record {
		return records(agentHeader, tab("1", state, "-", s, "api-3", on))[0]
	}
	work := func(s, branch, dir string) source.Record {
		return records(workHeader, tab("o/api", "/c/api", branch, dir, "yes", "0", "4", s, "-", "1799999000", "1/1/0"))[0]
	}
	build := func(tickets []string, agents []source.Record, work ...source.Record) []*Row {
		return Build(joinInputs(agents, work, prs, tickets))
	}
	one := []string{joinTicket("X-1", "-")}

	for state, level := range map[string]Level{"running": None, "attention": Blocked, "done": Done, "idle": None} {
		rows := build(one, []source.Record{agent("s1", state, "linear:X-1")}, work("s1", "b3", "/c/api-3"))
		r, pr := find(t, rows, "linear:X-1"), find(t, rows, "pr:o/api#3")
		if got := tree(rows); got != "X-1<1 +1 +3" {
			t.Errorf("%s: %s", state, got)
		}
		if r.Session != "s1" || r.Agent != state || r.Dir != "/c/api-3" || r.Changed != 0 || r.Level != level || !strings.Contains(r.Search, ":agent") {
			t.Errorf("%s: its ticket: %+v", state, r)
		}
		if pr.Session != "" || pr.Agent != "" || pr.Lead != r || pr.Changed != 4 || !pr.Tended || pr.At != "/c/api-3" || strings.Contains(pr.Search, ":agent") {
			t.Errorf("%s: its pull request: %+v", state, pr)
		}
		if state == "running" && pr.NeedsMe {
			t.Errorf("worked on, needing me: %+v", pr)
		}
	}

	// The pull request with one of its own too, off its branch: on its row, no
	// line under it, each with its own changes
	own := work("s2", "-", "/c/api-4")
	own["changes"], own["lines"] = "2", "2/0/0"
	apart := build(one, []source.Record{agent("s1", "idle", "linear:X-1"), agent("s2", "running", "o/api#3")}, work("s1", "b3", "/c/api-3"), own)
	if got := tree(apart); got != "X-1<1 +1 +3" {
		t.Errorf("apart: %s", got)
	}
	if r := find(t, apart, "linear:X-1"); r.Session != "s1" || r.Dir != "/c/api-3" || r.Changed != 4 || r.Level != Work {
		t.Errorf("apart, its ticket: %+v", r)
	}
	if pr := find(t, apart, "pr:o/api#3"); pr.Session != "s2" || pr.Agent != "running" || pr.At != "/c/api-4" || pr.Changed != 2 || pr.Lead != nil ||
		pr.Author != "b3" || pr.NeedsMe {
		t.Errorf("apart, its pull request: %+v", pr)
	}

	// Started on the pull request itself: there
	rows := build(one, []source.Record{agent("s1", "idle", "o/api#3")}, work("s1", "b3", "/c/api-3"))
	if pr := find(t, rows, "pr:o/api#3"); pr.Session != "s1" || pr.Lead != nil || find(t, rows, "linear:X-1").Session != "" {
		t.Errorf("a pull request's own: %+v", pr)
	}
	// Its ticket not listed (done, someone else's now): where it works
	rows = build(nil, []source.Record{agent("s1", "idle", "linear:X-1")}, work("s1", "b3", "/c/api-3"))
	if pr := find(t, rows, "pr:o/api#3"); pr.Session != "s1" {
		t.Errorf("its ticket gone: %+v", pr)
	}
	// Linked only, no pull request naming it: listed still, for its agent
	rows = build([]string{joinTicket("Y-1", "-")}, []source.Record{agent("s1", "idle", "linear:Y-1")}, work("s1", "b3", "/c/api-3"))
	if r := find(t, rows, "linear:Y-1"); r.Session != "s1" || r.Group != Mine {
		t.Errorf("named by none: %+v", r)
	}
	// Two for a ticket: one on its row, the other where it works
	rows = build(one, []source.Record{agent("s1", "idle", "linear:X-1"), agent("s2", "running", "linear:X-1")},
		work("s1", "b3", "/c/api-3"), work("s2", "me/x-1/a", "/c/api-4"))
	if r, pr := find(t, rows, "linear:X-1"), find(t, rows, "pr:o/api#1"); r.Session != "s1" || pr.Session != "s2" {
		t.Errorf("two: %q on the ticket, %q on #1", r.Session, pr.Session)
	}
}

// A review's ticket is over it, alone there or not, on the bench or not
func TestTicketOverReview(t *testing.T) {
	review := func(n, title string) string {
		return tab("1799990000", "o/api", n, "bob", "5", "0", "u"+n, title, "SUCCESS", "0", "0")
	}
	ticket := joinTicket("X-1", "-")
	for name, c := range map[string]struct {
		reviews []string
		mine    []string
		agents  []source.Record
		want    string
	}{
		"one":              {[]string{review("20", "[X-1] A"), review("21", "B")}, nil, nil, "X-1<20 +20 21"},
		"two":              {[]string{review("20", "[X-1] A"), review("21", "[X-1] B")}, nil, nil, "X-1<20 +20 +21"},
		"mine too":         {[]string{review("20", "[X-1] A"), review("21", "[X-1] B")}, []string{joinPR("1", "other", "[X-1] C", "b1")}, nil, "X-1<1 +1 reviews<20 +20 +21"},
		"on the bench":     {[]string{review("20", "[X-1] A")}, nil, records(agentHeader, tab("1", "running", "-", "s1", "api-3", "o/api#20")), "X-1<20 +20"},
		"one on the bench": {[]string{review("20", "[X-1] A"), review("21", "[X-1] B")}, nil, records(agentHeader, tab("1", "running", "-", "s1", "api-3", "o/api#20")), "reviews<21 +21 X-1<20 +20"},
	} {
		in := joinInputs(c.agents, nil, c.mine, []string{ticket})
		in.Reviews = records(reviewHeader, c.reviews...)
		if c.agents != nil { // its checkout: on the bench by it
			in.Work = records(workHeader, tab("o/api", "/c/api", "-", "/c/api-3", "none", "0", "0", "s1", "-", "1799999000", "1/1/0"))
		}
		rows := Build(in)
		if got := tree(rows); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
		if r := find(t, rows, "pr:o/api#20"); r.Shares != (name == "two" || name == "mine too") {
			t.Errorf("%s: shares: %v", name, r.Shares)
		}
		for _, r := range rows {
			if r.Twin != nil && (r.Twin.Key != "linear:X-1" || r.NeedsMe || r.Group != r.Parent.Group) {
				t.Errorf("%s: its other row: %+v", name, r)
			}
		}
	}
}

// As Linear links them: their names tell for one it doesn't know alone
func TestTicketsAsLinked(t *testing.T) {
	in := joinInputs(nil, nil, []string{joinPR("1", "other", "[X-1] One", "me/x-1/a"), joinPR("2", "other", "Two", "b2"), joinPR("3", "other", "[X-3] Three", "b3")},
		[]string{joinTicket("X-1", "-"), joinTicket("X-2", "-"), joinTicket("X-3", "-")})
	in.Links = map[string][]string{"o/api#1": {}, "o/api#2": {"X-2"}}
	rows := Build(in)
	for id, want := range map[string]string{"X-1": "", "X-2": "pr:o/api#2", "X-3": "pr:o/api#3"} {
		r, under := find(t, rows, "linear:"+id), ""
		if r.Child {
			under = r.Parent.Key
		}
		if under != want {
			t.Errorf("%s under %q, want %q", id, under, want)
		}
	}
}
