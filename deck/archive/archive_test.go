package archive

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestBack(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	was := State{Said: at.Unix() - 600, Mention: "c1", Asked: Me, AskedAt: 100, Draft: true}
	for name, c := range map[string]struct {
		change func(now *State, e *Entry)
		back   bool
	}{
		"nothing": {func(*State, *Entry) {}, false},
		"said before it was archived, told since": {func(n *State, _ *Entry) { n.Said += 60 }, true},
		"never said, then told":                   {func(n *State, e *Entry) { e.Said = -1 }, true},
		"not told then, said before":              {func(n *State, e *Entry) { e.Said = 0 }, false},
		"not told then, said since":               {func(n *State, e *Entry) { e.Said, n.Said = 0, at.Unix()+1 }, true},
		"a comment deleted":                       {func(n *State, _ *Entry) { n.Said -= 60 }, false},
		"another mention":                         {func(n *State, _ *Entry) { n.Mention = "c2" }, true},
		"the mention gone":                        {func(n *State, _ *Entry) { n.Mention = "" }, false},
		"asked again":                             {func(n *State, _ *Entry) { n.AskedAt++ }, true},
		"asked no more":                           {func(n *State, _ *Entry) { n.Asked, n.AskedAt = "", 200 }, false},
		"asked of my team instead":                {func(n *State, _ *Entry) { n.Asked, n.AskedAt = Team, 200 }, false},
		"of my team, then by name":                {func(_ *State, e *Entry) { e.Asked = Team }, true},
		"asked of my team":                        {func(n *State, e *Entry) { e.Asked, n.Asked = "", Team }, true},
		"ready":                                   {func(n *State, _ *Entry) { n.Draft = false }, true},
		"mine now":                                {func(n *State, _ *Entry) { n.Owed = true }, true},
		"mine all along":                          {func(n *State, e *Entry) { n.Owed, e.Owed = true, true }, false},
		"snoozed":                                 {func(_ *State, e *Entry) { e.Until = at.Add(2 * time.Hour) }, false},
		"snoozed, mine now":                       {func(n *State, e *Entry) { n.Owed, e.Until = true, at.Add(2*time.Hour) }, true},
		"snoozed, said since":                     {func(n *State, e *Entry) { n.Said, e.Until = at.Unix()+1, at.Add(2*time.Hour) }, true},
		"its time":                                {func(_ *State, e *Entry) { e.Until = at.Add(time.Hour) }, true},
	} {
		now, e := was, Entry{At: at, State: was}
		c.change(&now, &e)
		if got := e.Back(now, at.Add(time.Hour)); got != c.back {
			t.Errorf("%s: back %v", name, got)
		}
	}
}

func TestMorning(t *testing.T) {
	day := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.Local) }
	for now, want := range map[time.Time]time.Time{
		day(29, 15, 4): day(30, 6, 0), day(30, 1, 0): day(30, 6, 0), day(30, 6, 0): day(31, 6, 0), day(31, 23, 0): day(32, 6, 0),
	} {
		if got := Morning(now); !got.Equal(want) {
			t.Errorf("%v: %v", now, got)
		}
	}
}

func TestKept(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	all := map[string]Entry{
		PR("o/r#1"):     {At: time.Unix(10, 0), Until: time.Unix(20, 0), With: PR("o/r#1"), State: State{Said: -1, Mention: "c", Asked: Me, AskedAt: 5, Draft: true, Owed: true}},
		Ticket("INV-1"): {At: time.Unix(10, 0), With: PR("o/r#1"), State: State{Over: true}},
	}
	if err := Save(all); err != nil {
		t.Fatal(err)
	}
	if got := Load(); !maps.Equal(got, all) {
		t.Errorf("%+v", got)
	}
	if err := Save(nil); err != nil || len(Load()) != 0 {
		t.Errorf("none left: %v, %v", err, Load())
	}
}

// What acknowledging took off the lists stays away; what it left there does too
func TestDismissed(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	for file, text := range map[string]string{
		"github/acknowledged":        "o/r#1\ta\no/r#1\tb\no/r#2\tc\n",
		"github/reviews/queue.tsv":   "#at\trepo\tnumber\n1\to/r\t2\n",
		"linear/issues/acknowledged": "INV-1\tc1\nINV-2\tc2\n",
		"linear/issues/issues.tsv":   "#updated\tid\n1\tINV-2\n",
	} {
		path := filepath.Join(state, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := Load()
	if len(got) != 2 || got[PR("o/r#1")].Over || !got[Ticket("INV-1")].Over || got[Ticket("INV-1")].Said == 0 {
		t.Fatalf("%+v", got)
	}
	_ = os.WriteFile(filepath.Join(state, "linear/issues/acknowledged"), []byte("INV-3\tc3\n"), 0o600)
	if again := Load(); !maps.Equal(again, got) {
		t.Errorf("done twice: %+v", again)
	}
}

// Two decks, each with all of it in memory: neither writes over the other's
func TestOpenTwice(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	put := func(n int64) Entry { return Entry{At: time.Unix(n, 5)} } // its part of a second isn't kept
	if err := Save(map[string]Entry{"old": put(1), "both": put(1)}); err != nil {
		t.Fatal(err)
	}
	a, saveA := Open()
	b, saveB := Open()
	want := func(when string, all map[string]Entry, keys ...string) {
		t.Helper()
		if got := slices.Sorted(maps.Keys(all)); !slices.Equal(got, keys) {
			t.Errorf("%s: %q, want %q", when, got, keys)
		}
	}
	a["a"] = put(2)
	delete(a, "old")
	_ = saveA(a)
	b["b"] = put(3)
	_ = saveB(b)
	want("the second", b, "a", "b", "both")
	want("on disk", Load(), "a", "b", "both")
	_ = saveA(a)
	want("the first", a, "a", "b", "both")
	delete(a, "b")
	_ = saveA(a)
	_ = saveB(b)
	want("taken out by the other", b, "a", "both")
	if err := os.Remove(File()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(File(), 0o755); err != nil {
		t.Fatal(err)
	}
	if saveB(b) == nil {
		t.Error("not read, no error")
	}
}
