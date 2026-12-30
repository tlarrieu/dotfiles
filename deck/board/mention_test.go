package board

import (
	"slices"
	"strings"
	"testing"
	"time"

	"deck/source"
)

func TestMentions(t *testing.T) {
	in := Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, tab("other", "o/api", "26", "-", "-", "1799990000", "5", "0", "-", "u", "q", "Mine", "-", "SUCCESS", "APPROVED", "0", "0", "b", "-", "-", "h", "yes", "-")),
		Reviews: records(reviewHeader+"\tmention\tasked\tstate\tanswered",
			tab("1799900000", "o/api", "20", "bob", "5", "0", "u", "Named", "PENDING", "0", "0", "-", "-", "c1", "no", "OPEN", "no"),
			tab("1799900000", "o/api", "21", "bob", "5", "0", "u", "Draft", "SUCCESS", "0", "0", "-", "-", "c2", "no", "DRAFT", "no"),
			tab("1799900000", "o/api", "22", "bob", "5", "0", "u", "Answered", "SUCCESS", "0", "0", "-", "-", "c3", "no", "OPEN", "yes"),
			tab("1799900000", "o/api", "23", "bob", "5", "0", "u", "Team's, named", "SUCCESS", "0", "0", "core", "-", "c4", "yes", "OPEN", "no"),
			tab("1799900000", "o/api", "24", "bob", "5", "0", "u", "Team's", "SUCCESS", "0", "0", "core", "-", "-", "yes", "OPEN", "no"),
			tab("1799900000", "o/api", "26", "bob", "5", "0", "u", "Mine", "SUCCESS", "0", "0", "-", "-", "c5", "no", "OPEN", "no")),
		Tickets: records(ticketHeader+"\tdelegate\tsession\tmention\tanswered",
			tab("1", "X-1", "T", "Todo", "unstarted", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "Ada", "-", "-", "c1", "yes"),
			tab("1", "X-2", "T", "Doing", "started", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "Ada", "Robot", "running:1799999000", "c2", "no")),
	}
	rows := Build(in)
	for key, face := range map[string]string{"pr:o/api#20": "OPEN", "pr:o/api#21": "DRAFT", "pr:o/api#23": "REVIEW_TEAM"} {
		r := find(t, rows, key)
		if r.Level != Quiet || r.Faded || r.Review != face || r.Tint != "" || !strings.Contains(r.Search, ":mention") || strings.Contains(r.Search, ":review") {
			t.Errorf("%s: %+v", key, r)
		}
	}
	if r := find(t, rows, "pr:o/api#24"); r.NeedsMe || strings.Contains(r.Search, ":mention") {
		t.Errorf("not named: %+v", r)
	}
	if r := find(t, rows, "pr:o/api#26"); strings.Contains(strings.Join(r.Reasons, " "), "asked") {
		t.Errorf("mine, no review asked: %q", r.Reasons)
	}
	if r := find(t, rows, "linear:X-2"); r.Level != Quiet || r.Faded || r.Group != Plan || r.Blink || !strings.Contains(r.Search, ":mention") {
		t.Errorf("someone else's, unanswered: %+v", r)
	}
	for _, key := range []string{"pr:o/api#22", "linear:X-1"} { // listed still
		if r := find(t, rows, key); r.NeedsMe || !r.Faded || !strings.Contains(r.Search, ":mention") {
			t.Errorf("%s, answered: %+v", key, r)
		}
	}
}

// Someone else's ticket mentioning me: its pull requests under it, but those
// with a row already
func TestMentionedPulls(t *testing.T) {
	in := Inputs{Now: time.Unix(1_800_000_000, 0),
		Reviews: records(reviewHeader, tab("1799900000", "o/api", "3", "bob", "5", "0", "u", "Asked of me", "SUCCESS", "0", "0", "-", "-")),
		Tickets: records(ticketHeader+"\tmention\tanswered\tpulls",
			tab("1", "X-1", "T", "Doing", "started", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "Ada", "c1", "no",
				`[{"pr":"o/api#1","state":"CLOSED","title":"Dropped","author":"ada","add":5,"del":2,"at":1799000000},{"pr":"o/api#2","state":"MERGED","title":"In"},{"pr":"o/api#3","state":"OPEN","title":"Asked of me"}]`),
			tab("1", "X-2", "T", "Doing", "started", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "Ada", "c2", "no", "-"))}
	rows := Build(in)
	at := slices.IndexFunc(rows, func(r *Row) bool { return r.Key == "linear:X-1" })
	if at < 0 || at+2 >= len(rows) || rows[at+1].Key != "pr:o/api#1" || rows[at+2].Key != "pr:o/api#2" || len(rows) != 5 {
		t.Fatalf("not under it: %s", tree(rows))
	}
	if r := rows[at+1]; r.Parent != rows[at] || !r.Child || r.NeedsMe || !r.Faded || r.Review != "CLOSED" || r.Title != "Dropped" || r.Since.Unix() != 1799000000 {
		t.Errorf("%+v", r)
	}
	if r := find(t, rows, "pr:o/api#3"); r.Child {
		t.Errorf("asked of me: %+v", r)
	}
}

// The review on the Bench: its ticket there with it alone, its other pull
// requests under the ticket's row in the inbox, with those to review there
func TestPullsOffTheBench(t *testing.T) {
	review := func(n string) string {
		return tab("1799900000", "o/api", n, "bob", "5", "0", "u"+n, "[X-1] "+n, "SUCCESS", "0", "0", "-", "-")
	}
	pulls := `[{"pr":"o/api#1","state":"MERGED","title":"In"},{"pr":"o/api#2","state":"MERGED","title":"In too"},{"pr":"o/api#3","state":"OPEN","title":"3"}]`
	for name, c := range map[string]struct {
		agent   bool
		reviews []string
		pulls   string
		want    string
	}{
		"no agent":          {false, []string{review("3")}, pulls, "X-1<3 1<X-1 2<X-1 +3"},
		"agent":             {true, []string{review("3")}, pulls, "X-1<3 +3 reviews 1<reviews 2<reviews"},
		"another to review": {true, []string{review("3"), review("4")}, pulls, "reviews<4 1<reviews 2<reviews +4 X-1<3 +3"},
		"none else":         {true, []string{review("3")}, "-", "X-1<3 +3"},
	} {
		in := Inputs{Now: time.Unix(1_800_000_000, 0), Reviews: records(reviewHeader, c.reviews...),
			Tickets: records(ticketHeader+"\tmention\tanswered\tpulls",
				tab("1", "X-1", "T", "Done", "completed", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", "Ada", "c1", "yes", c.pulls))}
		if c.agent {
			in.Agents = records(agentHeader, tab("1", "running", "-", "s1", "api-3", "o/api#3"))
			in.AgentFiles = map[string]source.Record{"s1": {"root": "/c/api-3"}}
			in.Work = records(workHeader, tab("o/api", "/c/api", "-", "/c/api-3", "none", "0", "0", "s1", "-", "1799999000", "1/1/0"))
		}
		rows := Build(in)
		if got := tree(rows); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
		for _, r := range rows {
			if r.Twin != nil && (r.Twin.Key != "linear:X-1" || r.NeedsMe) {
				t.Errorf("%s: its other row: %+v", name, r)
			}
		}
	}
}
