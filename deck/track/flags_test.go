package track

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"deck/notes"
)

const flagSettings = `{"github": {"repos": ["acme/api"], "deploy": {"workflow": "deploy.yml", "tested": "tests.yml"},
	"flags": {"acme/api": {"file": "flags.rb", "flag": "^\\s*([a-z_]+__[a-z_]+)(?::\\s*'(.+)',?)?[ \\t]*$"}}}}`

const flagsBefore = "FLAGS = %i[\n  a__old\n  b__plain\n]\nDESCRIPTIONS = {\n  a__old: 'Old',\n}\n"

// Moved, described since: no new ones
const flagsAfter = "FLAGS = %i[\n  b__plain\n  a__new\n  a__old\n  b__bare\n]\nDESCRIPTIONS = {\n  b__plain: 'At last',\n  a__new:\n    'The new one',\n  a__old: 'Old',\n}\n"

func TestMergeQueueFlags(t *testing.T) {
	w := newMergeWorld(t, flagSettings)
	w.tells("the first run")
	g := &w.github
	write(t, w.state("linear", "issues", "issues.tsv"), "#updated\tid\n1\tINV-3\n")
	onTicket, onItself := mergedPR(1, "m1", 40*time.Minute), mergedPR(2, "m2", 30*time.Minute)
	onTicket["headRefName"], onItself["title"] = "tl/inv-7/dunning", "Read utf-8 files"
	g.merged = []obj{onTicket, onItself, mergedPR(3, "m3", 20*time.Minute)}
	g.files = map[string]string{"m1^:flags.rb": flagsBefore, "m1:flags.rb": flagsAfter,
		"m2^:flags.rb": flagsBefore, "m2:flags.rb": flagsBefore + "  c__other\n", "m3^:flags.rb": flagsBefore, "m3:flags.rb": flagsBefore}
	g.releasedAt = time.Now().Add(-time.Hour)
	pending := func() map[string][]notes.Flag { return notes.AllPending(notes.Dir()) }
	same := func(when string, want map[string][]notes.Flag) {
		t.Helper()
		got := pending()
		for key := range want {
			if !slices.Equal(got[key], want[key]) {
				t.Errorf("%s: %s: %+v, want %+v", when, key, got[key], want[key])
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: %+v", when, got)
		}
	}

	g.down = []string{"isTruncated"}
	w.tells("GitHub not telling the flags")
	same("not told", nil)
	g.down = nil
	w.tells("merged")
	same("merged", map[string][]notes.Flag{
		"linear:INV-7":  {{Name: "a__new", Description: "The new one"}, {Name: "b__bare"}},
		"pr:acme/api#2": {{Name: "c__other"}}})

	g.released = []string{"m1", "m2"}
	w.tells("deployed", notice("normal", "Deployed to production", 1, "", ""),
		strings.Replace(notice("normal", "Deployed to production", 2, "", ""), "Title 2", "Read utf-8 files", 1))
	same("deployed", map[string][]notes.Flag{
		"linear:INV-7":  {{Name: "a__new", Description: "The new one", Live: true}, {Name: "b__bare", Live: true}},
		"pr:acme/api#2": {{Name: "c__other", Live: true}}})

	// Deployed a while ago, then merged too long ago: its own flag to enable
	// keeps it listed; the other's is its ticket's
	long := "acme/api#1\t1000\nacme/api#2\t1000\n"
	write(t, filepath.Join(w.dir, "deployed"), long)
	if got := w.tells("long deployed"); !slices.Equal(got, []string{"deploying 3 MERGED", "deployed 2 DEPLOYED"}) {
		t.Errorf("long deployed: %q", got)
	}
	// Its note cleared: not noted again
	_ = notes.Write(notes.Dir(), "linear:INV-7", "")
	w.tells("cleared")
	same("cleared", map[string][]notes.Flag{"pr:acme/api#2": {{Name: "c__other", Live: true}}})
	g.down = []string{"is:merged"}
	w.tells("down")
	g.down, g.merged = nil, g.merged[2:]
	if got := w.tells("no longer searched for"); !slices.Equal(got, []string{"deploying 3 MERGED", "deployed 2 DEPLOYED"}) {
		t.Errorf("no longer searched for: %q", got)
	}

	_ = notes.Update(notes.Dir(), "pr:acme/api#2", func(n string) string { return notes.Tick(n, "c__other") })
	if got := w.tells("enabled"); !slices.Equal(got, []string{"deploying 3 MERGED"}) {
		t.Errorf("enabled: %q", got)
	}
	same("enabled", nil)
}

// A ticket with a flag to enable: listed though done, whoever's; no news
func TestLinearIssuesFlagged(t *testing.T) {
	w := newLinearWorld(t, "issues")
	done := obj{"statusType": "completed", "status": "Done"}
	w.db["issues"] = []obj{ticket("INV-1"), ticket("INV-2", done), ticket("INV-3", done, obj{"assigneeId": "u2", "assignee": "Ada"}), ticket("INV-4", done)}
	w.fine(w.issues(), "the first run")
	for _, id := range []string{"INV-1", "INV-2", "INV-3"} {
		if err := notes.Write(notes.Dir(), "linear:"+id, notes.AddFlags("", []notes.Flag{{Name: "a__new"}}, "1", "https://github.com/acme/api/pull/1")); err != nil {
			t.Fatal(err)
		}
	}
	got := w.fine(w.issues(), "flagged").columns("id", "type", "assignee", "linked")
	slices.Sort(got)
	w.same("flagged", got, "INV-1 started me -", "INV-2 completed me -", "INV-3 completed Ada -")
}
