// Package pullrequest: a pull request as GitHub tells it: its checks, reviewers,
// threads and comments, and why a check failed. Nothing drawn here
package pullrequest

import (
	"cmp"
	"deck/clean"
	"slices"
	"strings"
	"time"
)

// Details: what GitHub tells of a pull request, as the details pane wants it
type Details struct {
	Checks    []Check
	Reviewers []Reviewer
	// Approvals its base branch requires (0: none), and given.
	// OwnersMissing: code owners still asked.
	ApprovalsRequired, Approvals, OwnersMissing int
	Threads                                     []Thread
	Reviews                                     []Review
	Comments                                    []Comment
	// Reviews and comments hidden on GitHub (comments: State ""). Folded in
	// the Activity tab alone, not counted as waiting or answered.
	Hidden      []Review
	Description string   // its body, markdown
	History     []Pushed // commits and force-pushes, oldest first
}

type Check struct {
	Name, State  string // State: SUCCESS, FAILURE, CANCELLED, PENDING, SKIPPED
	Took         time.Duration
	Running      bool // Took: so far
	Ignored      bool // left out of the CI's state
	Queue        bool // its merge group's checks, not the pull request's
	URL          string
	Workflow     string // empty: another app's check
	Log          []LogLine
	Done, Shards int // several told as one: how many finished (passed, once all did), of how many
}

// State: REQUESTED, APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED.
type Reviewer struct {
	Name      string
	Team, Bot bool
	CodeOwner bool   // a team still asked: GitHub tells no more
	State     string // a team's review state; REQUESTED while asked
	Stale     bool
	Again     bool
	Members   []Reviewer // a team's: those auto-assigned, those who reviewed for it
}

// rawRequest, rawReview: the reviewers as github_pr_details gives them.
type rawRequest struct {
	Team, Name, Login string
	Bot               bool
	CodeOwner         bool `json:"code_owner"`
	At                string
}

// teamAsk: a team asked for a review, and when; those no more asked too.
type teamAsk struct{ Slug, At string }

// assignedBy: the team that auto-assigned q, as GitHub tells it, which isn't
// quite: a team asked up to 15s before q, with q as member. "": none.
func assignedBy(q rawRequest, asks []teamAsk, members map[string][]string, assigned map[string]bool) string {
	at, err := time.Parse(time.RFC3339, q.At)
	if err != nil {
		return ""
	}
	var first string
	for _, a := range asks {
		t, err := time.Parse(time.RFC3339, a.At)
		if d := at.Sub(t); err != nil || d < 0 || d > 15*time.Second || !slices.Contains(members[q.Login], a.Slug) {
			continue
		}
		if !assigned[a.Slug] {
			assigned[a.Slug] = true
			return a.Slug
		}
		first = cmp.Or(first, a.Slug)
	}
	return first
}

type rawReview struct {
	Login, State string
	Bot, Stale   bool
	Teams        []struct{ Slug, Name string }
}

// reviewers: in the order of GitHub's sidebar.
func reviewers(requests []rawRequest, reviews []rawReview, asks []teamAsk, members map[string][]string) []Reviewer {
	var teams []*Reviewer
	bySlug := map[string]*Reviewer{}
	team := func(slug, name string) *Reviewer {
		if t := bySlug[slug]; t != nil {
			return t
		}
		t := &Reviewer{Name: cmp.Or(name, slug), Team: true}
		bySlug[slug] = t
		teams = append(teams, t)
		return t
	}
	for _, q := range requests {
		if q.Team != "" {
			t := team(q.Team, q.Name)
			t.State, t.CodeOwner = "REQUESTED", q.CodeOwner
		}
	}
	asked, reviewed := map[string]bool{}, map[string]bool{}
	for _, q := range requests {
		if q.Team == "" {
			asked[q.Login] = true
		}
	}
	var people []Reviewer
	for _, v := range reviews {
		if v.State == "PENDING" {
			continue
		}
		reviewed[v.Login] = true
		p := Reviewer{Name: v.Login, Bot: v.Bot, State: v.State, Stale: v.Stale, Again: asked[v.Login]}
		if len(v.Teams) == 0 {
			people = append(people, p)
		}
		for _, on := range v.Teams {
			t := team(on.Slug, on.Name)
			if t.State == "" {
				t.State = v.State
			}
			t.Members = append(t.Members, p)
		}
	}
	assigned := map[string]bool{}
	slices.SortStableFunc(requests, func(a, b rawRequest) int { return strings.Compare(a.At, b.At) }) // RFC 3339, so strings compare in time order
	for _, q := range requests {
		if q.Team != "" || reviewed[q.Login] {
			continue
		}
		p := Reviewer{Name: q.Name, Bot: q.Bot, State: "REQUESTED", CodeOwner: q.CodeOwner}
		if t := bySlug[assignedBy(q, asks, members, assigned)]; t != nil {
			t.Members = append(t.Members, p)
			continue
		}
		people = append(people, p)
	}
	done := func(r Reviewer) int { // those still asked first
		if r.State == "REQUESTED" {
			return 0
		}
		return 1
	}
	for _, t := range teams {
		slices.SortStableFunc(t.Members, func(a, b Reviewer) int { return cmp.Compare(done(a), done(b)) })
	}
	var out []Reviewer
	for _, owner := range []bool{true, false} {
		for _, t := range teams {
			if t.CodeOwner == owner {
				out = append(out, *t)
			}
		}
	}
	for _, bot := range []bool{false, true} {
		for _, p := range people {
			if p.Bot == bot {
				out = append(out, p)
			}
		}
	}
	return out
}

// Thread: a review thread. Side: LEFT, on the old file. Hunk: the diff's
// last lines, first line numbers old and new (0: not known). Comments: those
// told.
type Thread struct {
	ID        string // GitHub's. A reply's comes from github_draft_reply.
	Path      string
	Line      int
	Start     int
	Side      string
	Author    string
	Body      string
	At        time.Time
	Replies   int
	Resolved  bool
	Outdated  bool
	Hunk      []string
	HunkOld   int
	HunkNew   int
	Comments  []Comment
	Review    string
	Draft     bool // in my pending review: only I see it until I submit
	Mine      bool
	Comment   string
	Acked     bool // open, latest comment acknowledged: not counted till a reply
	URL       string
	Reactions []Reaction
	Sending   bool // edited here, not yet taken by GitHub
}

// Reaction: on a comment. Content: THUMBS_UP, HEART…
type Reaction struct {
	Content string
	Count   int
	Mine    bool
}

type Comment struct {
	ID        string
	Author    string
	Bot       bool
	Body      string
	At        time.Time
	Acked     bool // shown, not counted
	Draft     bool
	Mine      bool
	Hidden    string // why, as GitHub's minimizedReason: outdated, resolved, off-topic…
	Quiet     bool   // by one muted, or a bot with nothing to say: folded, as a hidden one
	URL       string
	Reactions []Reaction
	Sending   bool
}

// Pushed: a commit ("commit", Oid), or a force-push ("force": Oid after it,
// Before the one before). GitHub tells only the commits' times.
type Pushed struct {
	Kind, Oid, Before, Headline, Author string
	At                                  time.Time
}

// Review: a submitted review. Body: its summary, "": none.
type Review struct {
	ID, Author, State, Body string
	Bot                     bool
	At                      time.Time
	Acked                   bool
	Mine                    bool
	Hidden                  string
	Quiet                   bool
	URL                     string
	Reactions               []Reaction
}

// CI: the CI as its tracker tells it.
func CI(checks []Check) (string, bool) {
	failed, pending := 0, 0
	for _, c := range checks {
		if c.Queue || c.Ignored {
			continue
		}
		switch c.State {
		case "FAILURE", "CANCELLED":
			failed++
		case "PENDING":
			pending++
		}
	}
	switch {
	case failed > 0:
		return "FAILURE", pending > 0
	case pending > 0:
		return "PENDING", true
	}
	return "SUCCESS", false
}

// Parse: data: as github_pr_details prints it. now: how long what runs took
// so far
func Parse(data []byte, now time.Time) (*Details, error) {
	type rawCheck struct {
		Name, URL, State, Workflow string
		Started                    *time.Time
		Completed                  *time.Time
		Ignored                    bool
	}
	var raw struct {
		Checks      []rawCheck
		QueueChecks []rawCheck `json:"queue_checks"`
		Threads     []struct {
			ID, Path, Author, Body string
			Line, Start            int
			Side                   string
			HunkOld                int `json:"hunk_old"`
			HunkNew                int `json:"hunk_new"`
			Resolved, Outdated     bool
			Replies                int
			At                     time.Time
			Review                 string
			CommentID              string `json:"comment_id"`
			Draft, Mine, Acked     bool
			Hunk                   []string
			Comments               []Comment
			URL                    string
			Reactions              []Reaction
		}
		Description       string
		DiscussionReviews []Review `json:"discussion_reviews"`
		Conversation      []Comment
		History           []Pushed
		Requests          []rawRequest
		Reviews           []rawReview
		TeamRequests      []teamAsk           `json:"team_requests"`
		Memberships       map[string][]string // people asked, with the teams asked just before

		ApprovalsRequired int `json:"approvals_required"`
		Approvals         int
		OwnersMissing     int `json:"owners_missing"`
	}
	if err := clean.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	d := &Details{Description: raw.Description, Reviewers: reviewers(raw.Requests, raw.Reviews, raw.TeamRequests, raw.Memberships),
		ApprovalsRequired: raw.ApprovalsRequired, Approvals: raw.Approvals, OwnersMissing: raw.OwnersMissing}
	for _, r := range raw.DiscussionReviews {
		if r.Hidden != "" || r.Quiet {
			d.Hidden = append(d.Hidden, r)
		} else {
			d.Reviews = append(d.Reviews, r)
		}
	}
	for _, c := range raw.Conversation {
		if c.Hidden != "" || c.Quiet {
			d.Hidden = append(d.Hidden, Review{ID: c.ID, Author: c.Author, Bot: c.Bot, Body: c.Body, At: c.At, Mine: c.Mine, Hidden: c.Hidden, Quiet: c.Quiet, URL: c.URL,
				Reactions: c.Reactions})
		} else {
			d.Comments = append(d.Comments, c)
		}
	}
	d.History = raw.History
	queue := len(raw.QueueChecks)
	for i, c := range append(raw.QueueChecks, raw.Checks...) {
		ch := Check{Name: c.Name, State: c.State, Ignored: c.Ignored, URL: c.URL, Queue: i < queue, Workflow: c.Workflow}
		switch {
		case c.Started != nil && c.Completed != nil:
			ch.Took = max(c.Completed.Sub(*c.Started), 0)
		case c.Started != nil && c.State == "PENDING":
			ch.Took, ch.Running = max(now.Sub(*c.Started), 0), true
		}
		d.Checks = append(d.Checks, ch)
	}
	for _, t := range raw.Threads {
		d.Threads = append(d.Threads, Thread{ID: t.ID, Path: t.Path, Line: t.Line, Start: t.Start, Side: t.Side, Author: t.Author, Body: t.Body, At: t.At,
			Replies: max(t.Replies, 0), Resolved: t.Resolved, Outdated: t.Outdated, Hunk: t.Hunk, HunkOld: t.HunkOld, HunkNew: t.HunkNew, Comments: t.Comments,
			Review: t.Review, Draft: t.Draft, Mine: t.Mine, Comment: t.CommentID, Acked: t.Acked, URL: t.URL, Reactions: t.Reactions})
	}
	return d, nil
}
