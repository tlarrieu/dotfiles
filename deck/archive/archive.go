// Package archive: the rows put away (e in deck), till something happens on
// them. Written by deck, read by the trackers too
package archive

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/files"
	"deck/source"
)

// State: what's told of a pull request or a ticket, that brings it back once
// changed
type State struct {
	Said    int64  // when someone else, no bot, last spoke (unix). -1: never, 0: not told
	Mention string // the latest of me, its id
	Asked   string // my review: Me, Team, "" not asked
	AskedAt int64
	Draft   bool
	Over    bool // merged, closed, done
	Owed    bool // mine, or a review I owe
}

const (
	Me   = "me"
	Team = "team"
)

type Entry struct {
	At    time.Time
	Until time.Time // snoozed: back then at the latest. Zero: archived
	With  string    // the key of the one it was archived with: back together
	State           // as shown then: the time alone would miss what was posted before, not fetched yet
}

// Back: whether what's told now brings it back
func (e Entry) Back(now State, at time.Time) bool {
	said := e.Said
	if said == 0 {
		said = e.At.Unix()
	}
	asked := now.Asked == Me && e.Asked != Me || now.Asked == Team && e.Asked == "" ||
		now.Asked != "" && now.Asked == e.Asked && now.AskedAt > e.AskedAt
	return e.Due(at) || now.Said > said || now.Mention != "" && now.Mention != e.Mention || asked ||
		e.Draft && !now.Draft || now.Owed && !e.Owed
}

func (e Entry) Due(at time.Time) bool { return !e.Until.IsZero() && !at.Before(e.Until) }

// morning: the hour rows snoozed till a day are back at
const morning = 6

// Morning: the next one, today's before it
func Morning(now time.Time) time.Time {
	at := MorningOf(now)
	if !now.Before(at) {
		at = MorningOf(now.AddDate(0, 0, 1))
	}
	return at
}

func MorningOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), morning, 0, 0, 0, day.Location())
}

func PR(name string) string   { return "pr:" + name } // name: owner/repo#number
func Ticket(id string) string { return "linear:" + id }

func File() string { return filepath.Join(source.StateHome(), "deck", "archived") }

// dated: Owed
const header = "#key\tat\tuntil\twith\tsaid\tmention\tasked\tasked_at\tdraft\tover\tdated"

// Load: by key, a board row's
func Load() map[string]Entry {
	file := File()
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		_ = files.Locked(file+".lock", func() error {
			if data, err = os.ReadFile(file); os.IsNotExist(err) {
				data = format(dismissed(time.Now()))
				return files.Write(file, data, 0o600)
			}
			return err
		})
	}
	return parse(data)
}

func parse(data []byte) map[string]Entry {
	out := map[string]Entry{}
	for _, r := range source.Parse(data) {
		out[r.Get("key")] = Entry{At: when(r.Get("at")), Until: when(r.Get("until")), With: r["with"],
			State: State{Said: num(r.Get("said")), Mention: r["mention"], Asked: r["asked"], AskedAt: num(r.Get("asked_at")),
				Draft: r.Get("draft") == "yes", Over: r.Get("over") == "yes", Owed: r.Get("dated") == "yes"}}
	}
	return out
}

// Open: Load's, and what saves them: another deck's changes since are taken into
// all, not written over
func Open() (all map[string]Entry, save func(all map[string]Entry) error) {
	all = Load()
	kept := files.Keep(all)
	return all, func(all map[string]Entry) error {
		return files.Locked(File()+".lock", func() error {
			data, err := os.ReadFile(File())
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			if err == nil {
				kept.Merge(all, parse(data))
			}
			if err := Save(all); err != nil {
				return err
			}
			kept.Wrote(all, parse(format(all)))
			return nil
		})
	}
}

func Save(all map[string]Entry) error {
	if err := os.MkdirAll(filepath.Dir(File()), 0o700); err != nil {
		return err
	}
	return files.Write(File(), format(all), 0o600)
}

func format(all map[string]Entry) []byte {
	lines := []string{header}
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	unix := func(t time.Time) string {
		if t.IsZero() {
			return "0"
		}
		return strconv.FormatInt(t.Unix(), 10)
	}
	for _, key := range slices.Sorted(maps.Keys(all)) {
		e := all[key]
		lines = append(lines, strings.Join([]string{key, unix(e.At), unix(e.Until), e.With, strconv.FormatInt(e.Said, 10), e.Mention, e.Asked,
			strconv.FormatInt(e.AskedAt, 10), yes(e.Draft), yes(e.Over), yes(e.Owed)}, "\t"))
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

func num(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func when(s string) time.Time {
	if n := num(s); n != 0 {
		return time.Unix(n, 0)
	}
	return time.Time{}
}

// dismissed: before there was an archive, acknowledging a done ticket, or a
// pull request I approved, took it off the lists: those stay away
func dismissed(now time.Time) map[string]Entry {
	state, out := source.StateHome(), map[string]Entry{}
	add := func(file, cache string, key func(source.Record) string, id func(string) string, over bool) {
		listed := map[string]bool{}
		data, _ := os.ReadFile(filepath.Join(state, cache))
		for _, r := range source.Parse(data) {
			listed[key(r)] = true
		}
		data, _ = os.ReadFile(filepath.Join(state, file))
		for _, l := range strings.Split(string(data), "\n") {
			name, _, ok := strings.Cut(l, "\t")
			if key := id(name); ok && !listed[key] {
				out[key] = Entry{At: now, With: key, State: State{Said: now.Unix(), Over: over}}
			}
		}
	}
	add("github/acknowledged", "github/reviews/queue.tsv", func(r source.Record) string { return PR(r.Get("repo") + "#" + r.Get("number")) }, PR, false)
	add("linear/issues/acknowledged", "linear/issues/issues.tsv", func(r source.Record) string { return Ticket(r.Get("id")) }, Ticket, true)
	return out
}
