package notes

import (
	"slices"
	"testing"
	"time"
)

const pull = "https://github.com/acme/api/pull/12"

func TestFlags(t *testing.T) {
	flags := []Flag{{Name: "billing__dunning", Description: "Remind late payers"}, {Name: "billing__qr"}}
	want := "Ask Odile\n\n## Feature flags\n\n" +
		"- [ ] `billing__dunning`\n  Remind late payers\n  [#12](" + pull + ") · to enable once deployed\n" +
		"- [ ] `billing__qr`\n  [#12](" + pull + ") · to enable once deployed"
	note := AddFlags("Ask Odile", flags, "12", pull)
	if note != want {
		t.Fatalf("got\n%s\nwant\n%s", note, want)
	}
	if again := AddFlags(note, flags, "12", pull); again != note {
		t.Errorf("added twice:\n%s", again)
	}
	if got := Pending(note); !slices.Equal(got, flags) {
		t.Errorf("pending: %+v", got)
	}
	at := time.Date(2026, 12, 28, 10, 22, 0, 0, time.Local)
	if got := Deployed(note, "https://github.com/acme/api/pull/1", at); got != note {
		t.Errorf("another's deployed:\n%s", got)
	}
	note = Tick(Deployed(note, pull, at), "billing__qr")
	if got := Pending(note); !slices.Equal(got, []Flag{{"billing__dunning", "Remind late payers", true}}) {
		t.Errorf("deployed, one ticked: %+v\n%s", got, note)
	}
	if got := Pending(Deployed(AddFlags("", flags[1:], "12", pull), pull, time.Time{})); len(got) != 1 || !got[0].Live {
		t.Errorf("deployed, not known when: %+v", got)
	}
}

// Under those there, before what follows; my own checklists, no flags
func TestFlagsAmongMyWords(t *testing.T) {
	mine := "## Feature flags\n\n- [ ] `mine`, not deck's\n\n## After\n\n- [ ] `rake backfill`"
	note := AddFlags(mine, []Flag{{Name: "billing__qr"}}, "12", pull)
	want := "## Feature flags\n\n- [ ] `mine`, not deck's\n- [ ] `billing__qr`\n  [#12](" + pull + ") · to enable once deployed\n\n## After\n\n- [ ] `rake backfill`"
	if note != want {
		t.Errorf("got\n%s\nwant\n%s", note, want)
	}
	if got := Pending(note); !slices.Equal(got, []Flag{{Name: "billing__qr"}}) {
		t.Errorf("pending: %+v", got)
	}
}

func TestMerge(t *testing.T) {
	const url = "https://github.com/acme/api/pull/1"
	flagged := func(note string, names ...string) string {
		for _, n := range names {
			note = AddFlags(note, []Flag{{Name: n, Description: "About " + n}}, "1", url)
		}
		return note
	}
	one := flagged("Mine", "a__one")
	for name, c := range map[string]struct{ was, mine, now, want string }{
		"nothing since":       {"a", "b", "a", "b"},
		"I changed nothing":   {"a", "a", "b", "b"},
		"a first flag":        {"Mine", "Mine, more", one, flagged("Mine, more", "a__one")},
		"one more":            {one, "Top\n\n" + one, flagged(one, "a__two"), flagged("Top\n\n"+one, "a__two")},
		"cleared":             {"Mine", "", one, flagged("", "a__one")},
		"deployed":            {one, "Top\n\n" + one, Deployed(one, url, time.Time{}), Deployed("Top\n\n"+one, url, time.Time{})},
		"ticked":              {one, "Top\n\n" + one, Tick(one, "a__one"), Tick("Top\n\n"+one, "a__one")},
		"a flag I took out":   {one, "Mine", Deployed(one, url, time.Time{}), "Mine"},
		"an agent's line":     {"Mine", "Mine, more", "Mine\n\nRun it at 5", "Mine, more\n\nRun it at 5"},
		"a line I took out":   {"One\nTwo", "One", "One\nTwo\nThree", "One\n\nThree"},
		"the same on its own": {"a", "b", "b", "b"},
	} {
		if got := Merge(c.was, c.mine, c.now); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
