package board

import (
	"cmp"
	"path/filepath"
	"strings"
	"time"

	"deck/source"
)

// Issue: a Sentry issue, as sentry-issues lists it (its fields there):
// what the row and its Issue tab tell
type Issue struct {
	ID, Short        string // Short: as Sentry names it (PROJECT-1A2B)
	Level, Substatus string // error, warning…; new, ongoing, regressed, escalating
	Priority         string
	Type, Message    string // the exception (Type: its class, in full)
	Culprit          string // where Sentry says it happens (a job, an action)
	File, Func       string // where it was raised, in my code ("": unknown)
	Assignee         string // me, a team's name ("": no one)
	Project          string
	Events, Day      int // in the view's period; the last 24 hours
	Users            int
	First            time.Time // first seen
	Unhandled        bool
	PRs              []string // the pull requests linking it (owner/repo#number)
}

// IssueKey: what an agent on Sentry issue id works on, as a pull
// request's agent its owner/repo#number (AGENT_PR, see agent-spawn)
func IssueKey(id string) string { return "sentry:" + id }

// The substatuses calling for a look: new to the view, back after a
// resolve, or growing
var hot = map[string]bool{"new": true, "regressed": true, "escalating": true}

// linkIssues: each Sentry issue under the first pull request linking it
// (see sentry-issues' prs) among those listed; else under a pull request of
// mine naming it (its id or short id, see merge-queue's sentry): one just
// opened, before GitHub's search tells sentry-issues; else in the inbox
// (Errors)
func (b *builder) linkIssues() {
	listed := b.listed
	b.linked = map[string][]source.Record{}
	naming := map[string]string{} // an issue's id or short id: the first pull request of mine naming it
	for _, r := range b.in.Mine {
		pr := prKey(r.Get("repo"), r.Get("number"))
		for _, id := range strings.Split(dash(r.Get("sentry")), ",") {
			if id != "" && naming[id] == "" {
				naming[id] = pr
			}
		}
	}
	for _, rec := range b.in.Issues {
		pr := ""
		for _, p := range strings.Split(dash(rec.Get("prs")), ",") {
			if listed[p] {
				pr = p
				break
			}
		}
		if pr == "" {
			pr = cmp.Or(naming[rec.Get("id")], naming[rec.Get("short")])
		}
		if pr == "" {
			b.unlinked = append(b.unlinked, rec)
		} else {
			b.linked[pr] = append(b.linked[pr], rec)
		}
	}
}

// addIssues: the issues the pull request (its row, its key) links, under it
func (b *builder) addIssues(parent *Row, pr string) {
	for _, rec := range b.linked[pr] {
		b.issue(rec, parent)
	}
}

// issue: a Sentry issue's row, in the inbox (Errors) (under parent: the pull request
// linking it, in its section), its short id where a pull
// request's author shows (after its title, as room allows). Its faces: its level, its
// substatus. Needing me: hot, mine or no one's (my teams' ones are theirs
// too: faded, as team reviews), or its agent needing me. An agent on it
// starts in its project's clone (my main checkout's, when that's its
// repository), in a worktree of its own: on the row, as a review's (others,
// under it)
func (b *builder) issue(rec source.Record, parent *Row) {
	is := &Issue{ID: rec.Get("id"), Short: rec.Get("short"), Level: rec.Get("level"), Substatus: dash(rec.Get("substatus")),
		Priority: dash(rec.Get("priority")), Type: dash(rec.Get("title")), Message: dash(rec.Get("message")),
		Culprit: dash(rec.Get("culprit")), File: dash(rec.Get("file")), Func: dash(rec.Get("func")),
		Assignee: dash(rec.Get("assignee")), Project: rec.Get("project"),
		Events: num(rec.Get("events")), Day: num(rec.Get("day")), Users: num(rec.Get("users")),
		First: epoch(rec.Get("first")), Unhandled: rec.Get("unhandled") == "yes"}
	if prs := dash(rec.Get("prs")); prs != "" {
		is.PRs = strings.Split(prs, ",")
	}
	key := IssueKey(is.ID)
	r := &Row{Key: key, Group: Errors, Stage: StIssue, Project: is.Short, Title: IssueTitle(is), Author: is.Short,
		CI: strings.ToUpper(is.Level), Review: strings.ToUpper(cmp.Or(is.Substatus, "ongoing")),
		Since: epoch(rec.Get("last")), URL: rec.Get("url"), Issue: is}
	if b.in.MainCheckout != "" && strings.EqualFold(filepath.Base(b.in.MainRepo), is.Project) {
		r.Home = b.in.MainCheckout
	}
	places := b.places[key]
	places, _ = b.fold(r, places)
	r.SetLevel(level(b.best[key], b.stuckPR[key], ifs(hot[is.Substatus] && (is.Assignee == "me" || is.Assignee == ""), "hot")))
	// Under a pull request needing nothing of me (on its way, a team's):
	// as faded as it, but for its agent needing me
	label := ""
	if parent != nil {
		r.Child, r.Parent, r.Group, r.Stage, label = true, parent, parent.Group, parent.Stage, parent.Label()
		if parent.Faded {
			r.SetLevel(level(b.best[key], b.stuckPR[key]))
		}
	}
	// (where it was raised, its culprit, its file: not on its row, not
	// matched, or the filter would keep it with nothing to tell why)
	Tag(r, ":sentry", ":"+is.Level, ifs(is.Substatus != "", ":"+is.Substatus), ifs(r.Session != "", ":agent"), label)
	b.add(r, parent)
	if len(places) > 0 {
		b.places[key] = places
		b.addPlaces(r, key)
	}
}

// IssueTitle: its exception's class (its last name), its message (but the
// class Rails repeats after it, in parentheses)
func IssueTitle(is *Issue) string {
	name, msg := LastName(is.Type), is.Said()
	switch {
	case msg == "":
		return name
	case name == "":
		return msg
	}
	return name + ": " + msg
}

// Said: its message, but the class Rails repeats after it, in parentheses
func (is *Issue) Said() string {
	return strings.TrimSpace(strings.TrimSuffix(is.Message, "("+is.Type+")"))
}

// LastName: a Ruby constant's last name: Foo::Bar::Baz → Baz
func LastName(s string) string {
	if i := strings.LastIndex(s, "::"); i >= 0 {
		return s[i+2:]
	}
	return s
}
