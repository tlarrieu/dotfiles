package board

import (
	"slices"
	"strings"
	"testing"
	"time"

	"deck/notes"
)

// Lit once deployed, not before: done, shipped or someone else's too
func TestFlagsToEnable(t *testing.T) {
	ticket := func(id, state, typ, assignee, linked string) string {
		return tab("1799999900", id, "T "+id, state, typ, "2", "-", "-", "u", "Team", "-", "-", "-", "-", "-", "o/api#50:MERGED", "-", assignee, linked)
	}
	deployed := func(n string) string {
		return tab("deployed", "o/api", n, "-", "DEPLOYED", "1799999000", "5", "0", "-", "u"+n, "-", "No id here", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-", "-")
	}
	in := Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine: records(mineHeader, deployed("41"), deployed("42")),
		Tickets: records(ticketHeader+"\tlinked",
			ticket("Z-1", "In Validation", "started", "me", "-"),
			ticket("Z-2", "Done", "completed", "me", "-"),
			ticket("Z-3", "In Review", "started", "Ada", "yes"))}
	flags := func(live bool) map[string][]notes.Flag {
		out := map[string][]notes.Flag{}
		for _, key := range []string{"linear:Z-1", "linear:Z-2", "linear:Z-3", "pr:o/api#41"} {
			out[key] = []notes.Flag{{Name: "a__new", Live: live}, {Name: "a__later"}}
		}
		return out
	}
	in.Flags = flags(true)
	rows := Build(in)
	for key := range in.Flags {
		if r := find(t, rows, key); !r.NeedsMe || r.Faded || !slices.Equal(r.ToEnable, []string{"a__new"}) || !strings.Contains(r.Search, ":flag") {
			t.Errorf("deployed: %s: %+v", key, r)
		}
	}
	if r := find(t, rows, "pr:o/api#42"); r.NeedsMe || strings.Contains(r.Search, ":flag") {
		t.Errorf("without a flag: %+v", r)
	}

	in.Flags = flags(false)
	for _, r := range Build(in) {
		if len(r.ToEnable) > 0 || strings.Contains(r.Search, ":flag") || r.Key == "pr:o/api#41" && r.NeedsMe || r.Key == "linear:Z-1" || r.Key == "linear:Z-3" {
			t.Errorf("not deployed yet: %+v", r)
		}
	}
}
