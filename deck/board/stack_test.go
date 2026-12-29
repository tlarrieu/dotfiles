package board

import (
	"strings"
	"testing"
	"time"

	"deck/source"
)

func stackedPR(n, kind, title, branch, base string) string {
	return joinPR(n, kind, title, branch) + "\t" + base
}

// A stack goes where the first of its rows would
func TestStackNests(t *testing.T) {
	for name, c := range map[string]struct {
		mine, tickets []string
		want          string
	}{
		"on another": {[]string{stackedPR("1", "other", "Top", "b1", "b3"), stackedPR("2", "other", "Else", "b2", "-"), stackedPR("3", "other", "Base", "b3", "-")},
			nil, "3 1^3 2"},
		"three deep": {[]string{stackedPR("1", "other", "Top", "b1", "b2"), stackedPR("2", "other", "Middle", "b2", "b3"), stackedPR("3", "other", "Base", "b3", "-")},
			nil, "3 2^3 1^2"},
		"their ticket shared": {[]string{stackedPR("1", "other", "[X-1] Top", "b1", "b3"), stackedPR("2", "other", "[X-1] Else", "b2", "-"), stackedPR("3", "other", "[X-1] Base", "b3", "-")},
			[]string{joinTicket("X-1", "-")}, "X-1<1 +2 +3 +1^3"},
		"a ticket each": {[]string{stackedPR("1", "other", "[X-1] Top", "b1", "b3"), stackedPR("3", "other", "[X-3] Base", "b3", "-")},
			[]string{joinTicket("X-1", "-"), joinTicket("X-3", "-")}, "X-3<3 +3 X-1<1 +1^3"},
		"in a ticket's, on one out of it": {[]string{stackedPR("1", "other", "[X-1] Top", "b1", "b3"), stackedPR("2", "other", "[X-1] Else", "b2", "-"), stackedPR("3", "other", "Base", "b3", "-")},
			[]string{joinTicket("X-1", "-")}, "X-1<1 +1 +2 3"},
		"on one queued":     {[]string{stackedPR("1", "other", "Top", "b1", "b3"), stackedPR("3", "queued", "Base", "b3", "-")}, nil, "1 3"},
		"on one not listed": {[]string{stackedPR("1", "other", "Top", "b1", "b9")}, nil, "1"},
		"on one another":    {[]string{stackedPR("1", "other", "One", "b1", "b2"), stackedPR("2", "other", "Two", "b2", "b1")}, nil, "2 1^2"},
	} {
		in := joinInputs(nil, nil, nil, c.tickets)
		in.Mine = records(mineHeader+"\tbase", c.mine...)
		rows := Build(in)
		got := strings.Fields(tree(rows))
		for i, r := range rows {
			if r.Nests() {
				got[i] += "^" + strings.TrimPrefix(r.On.Label(), "#")
			}
			if tagged := strings.Contains(r.Search, ":stacked"); r.Number != 0 && tagged != (r.Base != "") {
				t.Errorf("%s: %s tagged :stacked: %v", name, r.Key, tagged)
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %s, want %s", name, s, c.want)
		}
	}
}

// Reviews nest too; one on a pull request of mine, in another section, tells
// which alone
func TestStackReviews(t *testing.T) {
	review := func(n, base, branch string) string {
		return tab("1799990000", "o/api", n, "bob", "5", "0", "u"+n, "R"+n, "SUCCESS", "0", "0", "-", "-", base, branch)
	}
	rows := Build(Inputs{Now: time.Unix(1_800_000_000, 0),
		Mine:    []source.Record(records(mineHeader+"\tbase", stackedPR("1", "other", "Mine", "b1", "-"))),
		Reviews: records(reviewHeader+"\tbase\tbranch", review("20", "r21", "r20"), review("21", "-", "r21"), review("22", "b1", "r22"))})
	top, mine := find(t, rows, "pr:o/api#20"), find(t, rows, "pr:o/api#22")
	if !top.Nests() || top.On.Number != 21 {
		t.Errorf("on another: %+v", top)
	}
	if mine.Nests() || mine.On == nil || mine.On.Number != 1 {
		t.Errorf("on mine: %+v", mine)
	}
	if got := keys(rows); !strings.Contains(got, "pr:o/api#21 pr:o/api#20") {
		t.Errorf("order: %s", got)
	}
}
