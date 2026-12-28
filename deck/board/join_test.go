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
		"one alone":      {two[:2], []string{joinTicket("X-1", "-")}, "1 X-1<1 2"},
		"many to many": {two, []string{joinTicket("X-1", "-"), joinTicket("X-2", "o/api#2:OPEN,o/api#3:OPEN"), joinTicket("X-3", "o/api#1:OPEN")},
			"X-1<1 X-2<1 X-3<1 +1 +2 +3"},
		"in the Outbox, one": {[]string{two[0], joinPR("4", "queued", "[X-1] Four", "b4")}, []string{joinTicket("X-1", "-")}, "1 X-1<1 4"},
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
