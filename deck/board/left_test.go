package board

import (
	"strings"
	"testing"
	"time"

	"deck/source"
)

// An agent's worktree goes on its ticket's row, its issue's: the work it left
// there tells on it, as on a line of its own
func TestFoldedWorkLeft(t *testing.T) {
	for name, c := range map[string]struct {
		state, ahead, changes, assignee string
		level                           Level
		unpushed                        bool
	}{
		"changes, idle":           {"idle", "0", "17", "me", Work, false},
		"changes, at work":        {"running", "0", "17", "me", None, false},
		"changes, not seen yet":   {"done", "0", "17", "me", Done, false},
		"commits, idle":           {"idle", "2", "0", "me", Work, true},
		"commits, at work":        {"running", "2", "0", "me", None, true},
		"nothing left":            {"idle", "0", "0", "me", None, false},
		"on someone else's":       {"idle", "0", "17", "Ada", Work, false},
		"someone else's, at work": {"running", "2", "0", "Ada", None, true},
	} {
		in := Inputs{Now: time.Unix(1_800_000_000, 0),
			Tickets:    records(ticketHeader, tab("1799999000", "INV-31", "Rounding", "In Progress", "started", "3", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "-", "-", c.assignee)),
			Agents:     records(agentHeader, tab("1", c.state, "-", "s1", "api-3", "linear:INV-31")),
			AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
			Work:       records(workHeader, tab("o/api", "/c/api", "me/inv-31/rounding", "/c/api-3", "none", c.ahead, c.changes, "s1", "-", "1799999000", "67/14/1"))}
		rows := Build(in)
		r := find(t, rows, "linear:INV-31")
		if len(rows) != 1 || r.Dir != "/c/api-3" {
			t.Fatalf("%s: not folded: %s", name, keys(rows))
		}
		if r.Level != c.level || r.NeedsMe != c.level.Lit() || r.Unpushed != c.unpushed || strings.Contains(r.Search, ":unpushed") != c.unpushed {
			t.Errorf("%s: level %s, unpushed %v, %q", name, r.Level, r.Unpushed, r.Search)
		}
		if r.Faded == r.NeedsMe {
			t.Errorf("%s: faded %v", name, r.Faded)
		}
	}

	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Issues: records(issueHeader, tab("1799999000", "1", "API-1", "error", "ongoing", "-", "9", "5", "2", "1799000000", "-", "u1", "api",
			"TypeError", "-", "-", "-", "-", "no")),
		Agents:     records(agentHeader, tab("1", "idle", "-", "s1", "api-3", "sentry:1")),
		AgentFiles: map[string]source.Record{"s1": {"root": "/c/api-3"}},
		Work:       records(workHeader, tab("o/api", "/c/api", "fix", "/c/api-3", "none", "1", "2", "s1", "-", "1799999000", "1/1/0"))})
	if len(rows) != 1 || rows[0].Level != Work || !rows[0].Unpushed {
		t.Errorf("an issue's: %s %+v", keys(rows), rows[0])
	}
}
