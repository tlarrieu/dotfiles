package notes

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Flag: a feature flag a pull request added, to enable once it's deployed. The
// note alone tells where it stands, so that editing it by hand counts:
//
//	## Feature flags
//
//	- [ ] `name`
//	  Its description
//	  [#12](its pull request) · to enable once deployed
type Flag struct {
	Name, Description string
	Live              bool // its pull request deployed
}

const (
	flagsHead = "## Feature flags"
	awaiting  = "to enable once deployed"
	live      = "deployed"
)

var (
	flagItem  = regexp.MustCompile("^[-*] \\[([ xX])\\] `([^`]+)`")
	flagState = regexp.MustCompile(`^\s+\[#\d+\]\([^)]+\) · (` + awaiting + `|` + live + `\b.*)$`)
)

// AddFlags: those it has already left as they are
func AddFlags(note string, flags []Flag, number, url string) string {
	var items []string
	for _, f := range flags {
		if strings.Contains(note, "] `"+f.Name+"`") {
			continue
		}
		item := "- [ ] `" + f.Name + "`\n"
		if f.Description != "" {
			item += "  " + f.Description + "\n"
		}
		items = append(items, item+"  [#"+number+"]("+url+") · "+awaiting)
	}
	return addItems(note, items)
}

func addItems(note string, items []string) string {
	if len(items) == 0 {
		return note
	}
	added := strings.Join(items, "\n")
	lines := strings.Split(note, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != flagsHead {
			continue
		}
		end := i + 1 // the section's: the next heading
		for end < len(lines) && !strings.HasPrefix(lines[end], "#") {
			end++
		}
		before := strings.TrimRight(strings.Join(lines[:end], "\n"), "\n")
		gap := "\n"
		if before == strings.Join(lines[:i+1], "\n") { // no item left in it
			gap = "\n\n"
		}
		out := before + gap + added
		if end < len(lines) {
			out += "\n\n" + strings.Join(lines[end:], "\n")
		}
		return out
	}
	if note != "" {
		note += "\n\n"
	}
	return note + flagsHead + "\n\n" + added
}

// Deployed: the flags of the pull request at url can be enabled, since at
// (zero: not known)
func Deployed(note, url string, at time.Time) string {
	since := live
	if !at.IsZero() {
		since += at.Local().Format(" Mon 2 Jan 15:04")
	}
	return strings.ReplaceAll(note, "]("+url+") · "+awaiting, "]("+url+") · "+since)
}

// flagsSince: mine, with the flags now has and was hadn't, those deployed or
// ticked off since
func flagsSince(was, mine, now string) string {
	before := flagItems(was)
	var items []string
	for name, item := range flagItems(now) {
		old, known := before[name]
		if !known {
			if !strings.Contains(mine, "] `"+name+"`") {
				items = append(items, item)
			}
			continue
		}
		if item[:len("- [x]")] != old[:len("- [x]")] && !strings.HasPrefix(item, "- [ ]") {
			mine = Tick(mine, name)
		}
	}
	slices.Sort(items)
	for l := range strings.SplitSeq(now, "\n") {
		link, state, ok := strings.Cut(strings.TrimSpace(l), " · ")
		if ok && flagState.MatchString(l) && !strings.HasPrefix(state, awaiting) {
			mine = strings.ReplaceAll(mine, link+" · "+awaiting, link+" · "+state)
		}
	}
	return addItems(mine, items)
}

// flagItems: each flag's lines, by its name
func flagItems(note string) map[string]string {
	out := map[string]string{}
	name := ""
	for l := range strings.SplitSeq(note, "\n") {
		if m := flagItem.FindStringSubmatch(l); m != nil {
			name = m[2]
			out[name] = l
		} else if name != "" && strings.TrimSpace(l) != "" && strings.HasPrefix(l, " ") {
			out[name] += "\n" + l
		} else {
			name = ""
		}
	}
	return out
}

// Pending: the flags not ticked off
func Pending(note string) []Flag {
	var out []Flag
	open := false // in an item, unticked
	var f Flag
	for _, l := range strings.Split(note, "\n") {
		if m := flagItem.FindStringSubmatch(l); m != nil {
			open, f = m[1] == " ", Flag{Name: m[2]}
			continue
		}
		if m := flagState.FindStringSubmatch(strings.TrimRight(l, " \\")); m != nil && open {
			f.Live = m[1] != awaiting
			out = append(out, f)
			open = false
		} else if strings.TrimSpace(l) == "" {
			open = false
		} else if open {
			f.Description = strings.TrimRight(strings.TrimSpace(l), "\\")
		}
	}
	return out
}

func Tick(note, name string) string {
	lines := strings.Split(note, "\n")
	for i, l := range lines {
		if m := flagItem.FindStringSubmatch(l); m != nil && m[1] == " " && m[2] == name {
			lines[i] = strings.Replace(l, "[ ]", "[x]", 1)
		}
	}
	return strings.Join(lines, "\n")
}

// AllPending: by the note's key
func AllPending(dir string) map[string][]Flag {
	out := map[string][]Flag{}
	for key, note := range Load(dir) {
		if flags := Pending(note); len(flags) > 0 {
			out[key] = flags
		}
	}
	return out
}
