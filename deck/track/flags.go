package track

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"deck/github"
	"deck/notes"
	"deck/settings"
	"deck/source"
)

// The feature flags my pull requests add, noted once merged on their ticket
// (none: on themselves), to enable once deployed. deck reads them there.

// addedFlags: those declared as of its merge commit, not as of the one
// before
func addedFlags(ctx context.Context, c *github.Client, in settings.FlagsIn, mr merged) ([]notes.Flag, error) {
	flag, err := regexp.Compile("(?m)" + in.Flag)
	if err != nil || flag.NumSubexp() < 1 {
		return nil, fmt.Errorf("github.flags: %s: not a regexp with a group for the name: %s", mr.repo, in.Flag)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	type blob struct {
		Text        string
		IsTruncated bool
	}
	var a struct {
		Repository struct{ Before, After *blob }
	}
	owner, name, _ := strings.Cut(mr.repo, "/")
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $before: String!, $after: String!) {
  repository(owner: $owner, name: $name) {
    before: object(expression: $before) { ... on Blob { text isTruncated } }
    after: object(expression: $after) { ... on Blob { text isTruncated } }
  }
}`, map[string]any{"owner": owner, "name": name, "before": mr.commit + "^:" + in.File, "after": mr.commit + ":" + in.File}, &a); err != nil {
		return nil, err
	}
	before, after := a.Repository.Before, a.Repository.After
	if after == nil {
		return nil, nil
	}
	if before == nil {
		before = &blob{}
	}
	if before.IsTruncated || after.IsTruncated {
		return nil, errors.New("github.flags: " + in.File + ": too long for GitHub to tell whole")
	}
	was := map[string]bool{}
	for _, m := range flag.FindAllStringSubmatch(before.Text, -1) {
		was[m[1]] = true
	}
	var out []notes.Flag
	at := map[string]int{}
	for _, m := range flag.FindAllStringSubmatch(after.Text, -1) {
		if was[m[1]] {
			continue
		}
		i, ok := at[m[1]]
		if !ok { // declared in more than one place, described in one
			i = len(out)
			at[m[1]], out = i, append(out, notes.Flag{Name: m[1]})
		}
		if len(m) > 2 && m[2] != "" {
			out[i].Description = breaks.Replace(m[2])
		}
	}
	return out, nil
}

// noteFlags: flags: by pull request, those asked about
func (m *mergeState) noteFlags(all []merged, flags map[string][]notes.Flag) {
	for _, mr := range all {
		pr := mr.repo + "#" + mr.number
		added, asked := flags[pr]
		if !asked {
			m.keepSeen(func(s string) bool { return s == pr+":flags" })
			continue
		}
		if len(added) > 0 {
			if err := notes.Update(notes.Dir(), flagsRow(mr), func(note string) string {
				return notes.AddFlags(note, added, mr.number, mr.url)
			}); err != nil {
				m.t.Complain(err) // asked again next time
				continue
			}
		}
		m.keys = append(m.keys, pr+":flags")
		markSeen(m.seenFile, &m.seen, pr+":flags")
	}
}

// deployedFlags: at: when, by pull request, those deployed lately
func (m *mergeState) deployedFlags(all []merged, at []string) {
	since := map[string]time.Time{}
	for _, l := range at {
		if pr, n, ok := strings.Cut(l, "\t"); ok {
			if n, err := strconv.ParseInt(n, 10, 64); err == nil {
				since[pr] = time.Unix(n, 0)
			}
		}
	}
	for key := range notes.AllPending(notes.Dir()) {
		if err := notes.Update(notes.Dir(), key, func(note string) string {
			for _, mr := range all {
				if pr := mr.repo + "#" + mr.number; m.has(pr + ":deployed") {
					note = notes.Deployed(note, mr.url, since[pr])
				}
			}
			return note
		}); err != nil {
			m.t.Complain(err)
		}
	}
}

// flagsRow: the note's key: the ticket Linear links it to. Unknown to Linear:
// the one its branch, else its title names, of a team Linear's trackers know (utf-8: none), as it may be closed, so
// listed no more. Else the pull request
func flagsRow(mr merged) string {
	pr := mr.repo + "#" + mr.number
	if ids, told := source.Links()[pr]; told {
		if len(ids) > 0 {
			return "linear:" + ids[0]
		}
		return "pr:" + pr
	}
	teams := map[string]bool{}
	for _, cache := range [][2]string{{"issues", "issues.tsv"}, {"projects", "projects.tsv"}} {
		for _, rec := range source.Parse([]byte(joinLines(Lines(filepath.Join(source.StateHome(), "linear", cache[0], cache[1]))))) {
			if team, _, ok := strings.Cut(rec.Get("id"), "-"); ok && (cache[0] == "issues" || rec.Get("kind") == "ticket") {
				teams[strings.ToUpper(team)] = true
			}
		}
	}
	for _, id := range ticketMention.FindAllString(mr.branch+" "+mr.title, -1) {
		id = strings.ToUpper(id)
		if team, _, _ := strings.Cut(id, "-"); teams[team] {
			return "linear:" + id
		}
	}
	return "pr:" + pr
}
