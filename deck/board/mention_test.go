package board

import (
	"strings"
	"testing"
	"time"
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
