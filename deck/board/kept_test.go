package board

import (
	"testing"
	"time"

	"deck/source"
)

// Reviewed and dropped by the trackers: its agent, its tickets and those
// stacked on it stay with it, where it was, until let go
func TestKept(t *testing.T) {
	const header = reviewHeader + "\tbase\tbranch\tdrafts\tmention"
	review := func(n, title, base, branch string) string {
		return tab("1799990000", "o/api", n, "bob", "5", "0", "u"+n, title, "SUCCESS", "0", "0", "-", "-", base, branch, "2", "m1")
	}
	first, mid, on := review("19", "Else", "-", "b19"), review("20", "Reviewed", "-", "b20"), review("21", "On it", "b20", "b21")
	agent := func(state string) []source.Record {
		return records(agentHeader, tab("1", state, "1799999900", "s1", "api", "o/api#20", "0"))
	}
	ticket := records(ticketHeader, joinTicket("X-1", "-"))
	links := map[string][]string{"o/api#20": {"X-1"}}
	l := &Loader{in: Inputs{Now: time.Unix(1_800_000_000, 0), Reviews: records(header, first, mid, on),
		Tickets: ticket, Links: links, Agents: agent("done"),
		AgentFiles: map[string]source.Record{"s1": {"root": "/w/api-1"}}, Worktrees: map[string]Worktree{"/w/api-1": {"/c/api/.git", ""}}}}
	before := Build(l.withKept())
	if r := find(t, before, "pr:o/api#20"); r.Session != "s1" || r.Joined == nil || r.Kept {
		t.Fatalf("before: %+v", r)
	}

	l.Keep("o/api#20", true)
	if r := find(t, Build(l.withKept()), "pr:o/api#20"); r.Kept {
		t.Error("listed still: kept")
	}
	l.in.Reviews, l.in.Tickets, l.in.Links = records(header, first, on), nil, nil
	for range 2 { // each reload
		rows := Build(l.withKept())
		if got, want := tree(rows), tree(before); got != want {
			t.Errorf("kept: %s, want %s", got, want)
		}
		r := find(t, rows, "pr:o/api#20")
		if !r.Kept || r.Session != "s1" || !r.NeedsMe || r.Level != Done || r.Drafts != 0 || r.Asks() {
			t.Errorf("kept: %+v", r)
		}
		if x := find(t, rows, "pr:o/api#21"); x.On != r {
			t.Error("off its stack")
		}
	}
	l.in.Agents = agent("running")
	if r := find(t, Build(l.withKept()), "pr:o/api#20"); r.Agent != "running" || r.NeedsMe {
		t.Errorf("its agent back at work: %+v", r)
	}

	l.LetGo("o/api#20")
	rows := Build(l.withKept())
	find(t, rows, "agent:s1")
	for _, r := range rows {
		if r.Key == "pr:o/api#20" || r.Ticket != nil {
			t.Errorf("let go: %s", r.Key)
		}
	}
}

// Kept on the bench without an agent, its comments sent
func TestKeptBench(t *testing.T) {
	l := &Loader{in: Inputs{Reviews: records(reviewHeader+"\tdrafts",
		tab("1799990000", "o/api", "20", "bob", "5", "0", "u", "One", "SUCCESS", "0", "0", "-", "-", "2"))}}
	l.withKept()
	l.Keep("o/api#20", true)
	l.in.Reviews = nil
	if r := find(t, Build(l.withKept()), "pr:o/api#20"); !r.started() || r.NeedsMe || !r.Faded {
		t.Errorf("%+v", r)
	}
}
