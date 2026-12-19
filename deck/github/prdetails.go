package github

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"deck/settings"
	"deck/source"
)

// A pull request's details, for deck's tabs (github_pr_details), its
// JSON the shell's (field for field, checked live before it went): its checks (each workflow's latest run), those
// of its merge group's commit (queue given), its threads, reviews and
// comments, its reviewers, the approvals its base branch requires and
// those given, the memberships of the teams asked

// DetailsEnv: what the details are told by: deck's settings, the comments
// acknowledged, where the teams' memberships are kept
type DetailsEnv struct {
	IgnoredChecks, ReviewWorkflows, Bots, Muted []string
	Acked                                       map[string]bool // the ids acknowledged (see github_acknowledge)
	MembershipsDir                              string
}

// Env: the DetailsEnv as deck's settings and state have it now
func Env() DetailsEnv {
	s := settings.Load()
	env := DetailsEnv{IgnoredChecks: s.GitHub.IgnoredChecks, ReviewWorkflows: s.GitHub.ReviewWorkflows, Bots: s.GitHub.Bots,
		Muted: s.GitHub.Muted, Acked: map[string]bool{}, MembershipsDir: filepath.Join(source.StateHome(), "github", "memberships")}
	data, _ := os.ReadFile(AckedFile())
	for _, line := range strings.Split(string(data), "\n") {
		if _, id, ok := strings.Cut(line, "\t"); ok && id != "" {
			id, _, _ = strings.Cut(id, "\t")
			env.Acked[id] = true
		}
	}
	return env
}

// The GraphQL asked: the checks aside (the slowest to answer), at the same
// time as the rest
const checkNodes = `nodes {
            ... on CheckRun { id name status conclusion startedAt completedAt detailsUrl
                              checkSuite { workflowRun { createdAt workflow { databaseId name } } } }
            ... on StatusContext { id context state createdAt targetUrl }
          }`

const rollupFields = `statusCheckRollup {
          head: contexts(first: 100) { ` + checkNodes + ` }
          tail: contexts(last: 100) { ` + checkNodes + ` }
        }`

const detailsQuery = `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        reviewThreads(first: 100) { nodes { id isResolved isOutdated path line originalLine startLine originalStartLine diffSide subjectType
          comments(first: 50) { totalCount nodes { id author { __typename login } viewerDidAuthor body isMinimized createdAt url diffHunk state
            pullRequestReview { id } reactionGroups { content viewerHasReacted reactors { totalCount } } } } } }
        allReviews: reviews(first: 100) { nodes { id author { __typename login } viewerDidAuthor state body isMinimized minimizedReason submittedAt url reactionGroups { content viewerHasReacted reactors { totalCount } } } }
        comments(first: 100) { nodes { id author { __typename login } viewerDidAuthor body isMinimized minimizedReason createdAt url reactionGroups { content viewerHasReacted reactors { totalCount } } } }
        headRefOid reviewDecision body
        reviewRequests(first: 50) { nodes { asCodeOwner
          requestedReviewer { __typename ... on User { login } ... on Bot { login } ... on Team { slug name } } } }
        baseRef { rules(first: 50) { nodes { type parameters {
          ... on PullRequestParameters { requiredApprovingReviewCount dismissStaleReviewsOnPush requireCodeOwnerReview } } } } }
        latestOpinionatedReviews(first: 50) { nodes { state commit { oid } } }
        latestReviews(first: 50) { nodes { state author { __typename login } commit { oid }
          onBehalfOf(first: 10) { nodes { slug name } } } }
        requested: timelineItems(last: 100, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes {
          ... on ReviewRequestedEvent { createdAt
            requestedReviewer { ... on User { login } ... on Bot { login } ... on Team { slug } } } } }
        history: timelineItems(last: 100, itemTypes: [PULL_REQUEST_COMMIT, HEAD_REF_FORCE_PUSHED_EVENT]) { nodes { __typename
          ... on PullRequestCommit { url commit { abbreviatedOid messageHeadline committedDate author { name user { login } } } }
          ... on HeadRefForcePushedEvent { createdAt actor { login } beforeCommit { abbreviatedOid } afterCommit { abbreviatedOid } } } }
      } }
    }`

func checksQuery(queue bool) string {
	vars, field := "", ""
	if queue {
		vars, field = ", $commit: GitObjectID!", "queue: object(oid: $commit) { ... on Commit { "+rollupFields+" } }"
	}
	return `query($owner: String!, $name: String!, $number: Int!` + vars + `) {
      repository(owner: $owner, name: $name) { ` + field + ` pullRequest(number: $number) {
        commits(last: 1) { nodes { commit { ` + rollupFields + ` } } } } }
    }`
}

// What GitHub answers (null kept apart from empty, as jq tells them)

type checkNode struct {
	ID, Name, Status, Conclusion, StartedAt, CompletedAt, DetailsURL *string
	Context, State, CreatedAt, TargetURL                             *string
	CheckSuite                                                       *struct {
		WorkflowRun *struct {
			CreatedAt *string
			Workflow  *struct {
				DatabaseID *int64 `json:"databaseId"`
				Name       *string
			}
		}
	}
}

type rollup struct {
	StatusCheckRollup *struct {
		Head, Tail struct{ Nodes []checkNode }
	}
}

type author struct {
	Typename string `json:"__typename"`
	Login    *string
}

type said struct {
	ID                                    *string
	Author                                *author
	ViewerDidAuthor                       bool
	Body, MinimizedReason                 *string
	IsMinimized                           bool
	CreatedAt, SubmittedAt, URL, DiffHunk *string
	State                                 *string
	PullRequestReview                     *struct{ ID *string }
	ReactionGroups                        []struct {
		Content          string
		ViewerHasReacted bool
		Reactors         struct{ TotalCount int }
	}
}

// Reaction: one of GitHub's (its content: THUMBS_UP, HEART…) on a
// comment: how many gave it, whether I did
type Reaction struct {
	Content string `json:"content"`
	Count   int    `json:"count"`
	Mine    bool   `json:"mine"`
}

// reactions: what was said's, those given only
func reactions(s *said) []Reaction {
	var out []Reaction
	for _, g := range s.ReactionGroups {
		if g.Reactors.TotalCount > 0 {
			out = append(out, Reaction{g.Content, g.Reactors.TotalCount, g.ViewerHasReacted})
		}
	}
	return out
}

type reviewer struct {
	Typename          *string `json:"__typename"`
	Login, Slug, Name *string
}

type detailsAnswer struct {
	Repository struct {
		PullRequest struct {
			ReviewThreads struct {
				Nodes []struct {
					ID                                               *string
					IsResolved, IsOutdated                           bool
					Path, DiffSide, SubjectType                      *string
					Line, OriginalLine, StartLine, OriginalStartLine *int
					Comments                                         struct {
						TotalCount int
						Nodes      []said
					}
				}
			}
			AllReviews, Comments struct{ Nodes []said }
			HeadRefOid           string
			ReviewDecision       *string
			Body                 *string
			ReviewRequests       struct {
				Nodes []struct {
					AsCodeOwner       bool
					RequestedReviewer *reviewer
				}
			}
			BaseRef *struct {
				Rules struct {
					Nodes []struct {
						Type       string
						Parameters *struct {
							RequiredApprovingReviewCount *int
							DismissStaleReviewsOnPush    bool
							RequireCodeOwnerReview       bool
						}
					}
				}
			}
			LatestOpinionatedReviews struct {
				Nodes []struct {
					State  string
					Commit *struct{ OID string }
				}
			}
			LatestReviews struct {
				Nodes []struct {
					State      *string
					Author     *author
					Commit     *struct{ OID string }
					OnBehalfOf struct {
						Nodes []struct{ Slug, Name *string }
					}
				}
			}
			Requested struct {
				Nodes []struct {
					CreatedAt         *string
					RequestedReviewer *reviewer
				}
			}
			History struct {
				Nodes []struct {
					Typename string `json:"__typename"`
					URL      *string
					Commit   *struct {
						AbbreviatedOid, MessageHeadline string
						CommittedDate                   *string
						Author                          *struct {
							Name *string
							User *struct{ Login string }
						}
					}
					CreatedAt                 *string
					Actor                     *struct{ Login string }
					BeforeCommit, AfterCommit *struct{ AbbreviatedOid string }
				}
			}
		}
	}
}

type checksAnswer struct {
	Repository struct {
		Queue       *rollup
		PullRequest struct {
			Commits struct {
				Nodes []struct{ Commit rollup }
			}
		}
	}
}

// What deck reads (see parseDetails), as github_pr_details prints it

type Check struct {
	Name      *string `json:"name"`
	URL       *string `json:"url"`
	Started   *string `json:"started"`
	Completed *string `json:"completed"`
	Ignored   bool    `json:"ignored"`
	State     string  `json:"state"`
}

type Comment struct {
	ID        *string    `json:"id"`
	Author    *string    `json:"author"`
	Bot       bool       `json:"bot"`
	Body      *string    `json:"body"`
	At        *string    `json:"at"`
	Draft     bool       `json:"draft"`
	Mine      bool       `json:"mine"`
	URL       *string    `json:"url"`
	Reactions []Reaction `json:"reactions,omitempty"`
}

type Thread struct {
	ID        *string   `json:"id"`
	Path      *string   `json:"path"`
	Line      *int      `json:"line"`
	Resolved  bool      `json:"resolved"`
	Outdated  bool      `json:"outdated"`
	Start     *int      `json:"start"`
	Side      *string   `json:"side"`
	Author    *string   `json:"author"`
	Body      *string   `json:"body"`
	At        *string   `json:"at"`
	URL       *string   `json:"url"`
	CommentID *string   `json:"comment_id"`
	Review    *string   `json:"review"`
	Draft     bool      `json:"draft"`
	Mine      bool      `json:"mine"`
	Acked     bool      `json:"acked"`
	Replies   int       `json:"replies"`
	Comments  []Comment `json:"comments"`
	Hunk      []string  `json:"hunk"`
	HunkOld   int       `json:"hunk_old"`
	HunkNew   int       `json:"hunk_new"`
	// its first comment's
	Reactions []Reaction `json:"reactions,omitempty"`
}

type Review struct {
	ID        *string    `json:"id"`
	Author    *string    `json:"author"`
	Bot       bool       `json:"bot"`
	State     *string    `json:"state"`
	Body      *string    `json:"body"`
	At        *string    `json:"at"`
	URL       *string    `json:"url"`
	Mine      bool       `json:"mine"`
	Acked     bool       `json:"acked"`
	Hidden    *string    `json:"hidden"`
	Reactions []Reaction `json:"reactions,omitempty"`
}

type Said struct {
	ID        *string    `json:"id"`
	Author    *string    `json:"author"`
	Bot       bool       `json:"bot"`
	Body      *string    `json:"body"`
	At        *string    `json:"at"`
	URL       *string    `json:"url"`
	Acked     bool       `json:"acked"`
	Mine      bool       `json:"mine"`
	Hidden    *string    `json:"hidden"`
	Reactions []Reaction `json:"reactions,omitempty"`
}

type TeamRequest struct {
	Slug string  `json:"slug"`
	At   *string `json:"at"`
}

type Request struct {
	Team      *string `json:"team"`
	Name      *string `json:"name"`
	Login     *string `json:"login"`
	Bot       bool    `json:"bot"`
	CodeOwner bool    `json:"code_owner"`
	At        *string `json:"at"`
}

type Team struct {
	Slug *string `json:"slug"`
	Name *string `json:"name"`
}

type LatestReview struct {
	Login *string `json:"login"`
	Bot   bool    `json:"bot"`
	State *string `json:"state"`
	Stale bool    `json:"stale"`
	Teams []Team  `json:"teams"`
}

type Details struct {
	Checks            []Check             `json:"checks"`
	Description       *string             `json:"description"`
	QueueChecks       []Check             `json:"queue_checks"`
	Threads           []Thread            `json:"threads"`
	DiscussionReviews []Review            `json:"discussion_reviews"`
	Conversation      []Said              `json:"conversation"`
	TeamRequests      []TeamRequest       `json:"team_requests"`
	Requests          []Request           `json:"requests"`
	Reviews           []LatestReview      `json:"reviews"`
	ApprovalsRequired int                 `json:"approvals_required"`
	OwnersMissing     int                 `json:"owners_missing"`
	Approvals         int                 `json:"approvals"`
	Memberships       map[string][]string `json:"memberships"`
	History           []Pushed            `json:"history"`
}

// Pushed: a commit on the pull request (kind "commit": oid, its subject,
// when committed, by whom; GitHub tells no push's time), a force-push
// ("force": oid the head after it, before the one before; when, by whom),
// oldest first, the last 100
type Pushed struct {
	Kind     string  `json:"kind"`
	Oid      string  `json:"oid"`
	Before   string  `json:"before,omitempty"`
	Headline string  `json:"headline,omitempty"`
	Author   *string `json:"author"`
	At       *string `json:"at"`
	URL      *string `json:"url,omitempty"`
}

// PRDetails: repo#number's details (queue: its merge group's commit, ""
// none), as github_pr_details prints them
func (c *Client) PRDetails(ctx context.Context, env DetailsEnv, repo string, number int, queue string) (*Details, error) {
	owner, name, _ := strings.Cut(repo, "/")
	vars := map[string]any{"owner": owner, "name": name, "number": number}
	checkVars := map[string]any{"owner": owner, "name": name, "number": number}
	if queue != "" {
		checkVars["commit"] = queue
	}
	ctx30, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var checks checksAnswer
	checksErr := make(chan error, 1)
	go func() { checksErr <- c.Query(ctx30, checksQuery(queue != ""), checkVars, &checks) }()
	var a detailsAnswer
	err := c.Query(ctx30, detailsQuery, vars, &a)
	if cerr := <-checksErr; err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	d := details(env, &a, &checks)
	d.Memberships = c.memberships(ctx, env, owner, d)
	return d, nil
}

// details: the answers made into what deck reads
func details(env DetailsEnv, a *detailsAnswer, ch *checksAnswer) *Details {
	pr := &a.Repository.PullRequest
	d := &Details{Description: pr.Body, Checks: []Check{}, QueueChecks: []Check{}, Threads: []Thread{},
		DiscussionReviews: []Review{}, Conversation: []Said{}, TeamRequests: []TeamRequest{}, Requests: []Request{}, Reviews: []LatestReview{},
		History: []Pushed{}}
	if nodes := ch.Repository.PullRequest.Commits.Nodes; len(nodes) > 0 {
		d.Checks = shownChecks(env, &nodes[0].Commit)
	}
	if q := ch.Repository.Queue; q != nil {
		d.QueueChecks = shownChecks(env, q)
	}
	for _, t := range pr.ReviewThreads.Nodes {
		nodes := t.Comments.Nodes
		var first *said
		if len(nodes) > 0 {
			first = &nodes[0]
		}
		if first == nil || !env.heard(first) { // (none: its last one deleted, GitHub not done with it yet)
			continue
		}
		th := Thread{ID: t.ID, Path: t.Path, Line: cmp.Or(t.Line, t.OriginalLine), Resolved: t.IsResolved, Outdated: t.IsOutdated,
			Start: t.OriginalStartLine, Side: t.DiffSide, Replies: t.Comments.TotalCount - 1, Comments: []Comment{}}
		if t.Line != nil {
			th.Start = t.StartLine
		}
		if deref(t.SubjectType) == "FILE" { // (on the whole file: no line, GitHub telling its first all the same)
			th.Line, th.Start, th.Side = nil, nil, nil
		}
		var hunk *string
		if first != nil {
			th.Author, th.Body, th.At, th.URL, th.CommentID = login(first.Author), first.Body, first.CreatedAt, first.URL, first.ID
			if first.PullRequestReview != nil {
				th.Review = first.PullRequestReview.ID
			}
			th.Draft, th.Mine, hunk = deref(first.State) == "PENDING", first.ViewerDidAuthor, first.DiffHunk
			th.Acked = env.Acked[deref(nodes[len(nodes)-1].ID)]
			th.Reactions = reactions(first)
		}
		for i := 1; i < len(nodes); i++ {
			c := &nodes[i]
			if !env.heard(c) {
				th.Replies--
				continue
			}
			th.Comments = append(th.Comments, Comment{ID: c.ID, Author: login(c.Author), Bot: isBot(c.Author), Body: c.Body,
				At: c.CreatedAt, Draft: deref(c.State) == "PENDING", Mine: c.ViewerDidAuthor, URL: c.URL, Reactions: reactions(c)})
		}
		th.Hunk, th.HunkOld, th.HunkNew = hunkOf(deref(hunk), 40)
		d.Threads = append(d.Threads, th)
	}
	for i := range pr.AllReviews.Nodes {
		r := &pr.AllReviews.Nodes[i]
		if deref(r.State) == "PENDING" || !env.kept(r) {
			continue
		}
		d.DiscussionReviews = append(d.DiscussionReviews, Review{ID: r.ID, Author: login(r.Author), Bot: isBot(r.Author), State: r.State,
			Body: r.Body, At: r.SubmittedAt, URL: r.URL, Mine: r.ViewerDidAuthor, Acked: env.Acked[deref(r.ID)], Hidden: hidden(r), Reactions: reactions(r)})
	}
	for i := range pr.Comments.Nodes {
		c := &pr.Comments.Nodes[i]
		if !env.kept(c) {
			continue
		}
		d.Conversation = append(d.Conversation, Said{ID: c.ID, Author: login(c.Author), Bot: isBot(c.Author), Body: c.Body,
			At: c.CreatedAt, URL: c.URL, Acked: env.Acked[deref(c.ID)], Mine: c.ViewerDidAuthor, Hidden: hidden(c), Reactions: reactions(c)})
	}
	for _, h := range pr.History.Nodes {
		switch {
		case h.Typename == "PullRequestCommit" && h.Commit != nil:
			c := h.Commit
			var by *string
			if a := c.Author; a != nil {
				by = a.Name
				if a.User != nil {
					by = &a.User.Login
				}
			}
			d.History = append(d.History, Pushed{Kind: "commit", Oid: c.AbbreviatedOid, Headline: c.MessageHeadline, Author: by,
				At: c.CommittedDate, URL: h.URL})
		case h.Typename == "HeadRefForcePushedEvent":
			p := Pushed{Kind: "force", At: h.CreatedAt}
			if h.Actor != nil {
				p.Author = &h.Actor.Login
			}
			if h.AfterCommit != nil {
				p.Oid = h.AfterCommit.AbbreviatedOid
			}
			if h.BeforeCommit != nil {
				p.Before = h.BeforeCommit.AbbreviatedOid
			}
			d.History = append(d.History, p)
		}
	}
	// Its reviewers: those asked, when last; when each team was; the
	// reviews, on its head commit or an older one
	asked := map[string]*string{}
	for _, e := range pr.Requested.Nodes {
		r := e.RequestedReviewer
		if r != nil && r.Slug != nil {
			d.TeamRequests = append(d.TeamRequests, TeamRequest{Slug: *r.Slug, At: e.CreatedAt})
		}
		key := ""
		if r != nil {
			key = deref(cmp.Or(r.Slug, r.Login))
		}
		asked[key] = e.CreatedAt
	}
	for _, n := range pr.ReviewRequests.Nodes {
		r := n.RequestedReviewer
		if r == nil || r.Typename == nil {
			continue
		}
		d.Requests = append(d.Requests, Request{Team: r.Slug, Name: cmp.Or(r.Name, r.Login), Login: r.Login,
			Bot: *r.Typename == "Bot", CodeOwner: n.AsCodeOwner, At: asked[deref(cmp.Or(r.Slug, r.Login))]})
	}
	for _, r := range pr.LatestReviews.Nodes {
		if r.Author == nil || slices.Contains(env.Muted, deref(r.Author.Login)) {
			continue
		}
		lr := LatestReview{Login: r.Author.Login, Bot: r.Author.Typename == "Bot", State: r.State,
			Stale: r.Commit == nil || r.Commit.OID != pr.HeadRefOid, Teams: []Team{}}
		for _, t := range r.OnBehalfOf.Nodes {
			lr.Teams = append(lr.Teams, Team{t.Slug, t.Name})
		}
		d.Reviews = append(d.Reviews, lr)
	}
	// The approvals its base branch requires (its strictest rule), those
	// given (those on an older commit too, unless pushes dismiss them); the
	// code owners still asked, when a rule requires their review, and
	// GitHub doesn't tell it approved (an owner of the same files, of
	// another team, approving: theirs given, the others still asked)
	dismiss, owners := false, false
	if pr.BaseRef != nil {
		for _, r := range pr.BaseRef.Rules.Nodes {
			if r.Type != "PULL_REQUEST" || r.Parameters == nil {
				continue
			}
			d.ApprovalsRequired = max(d.ApprovalsRequired, deref(r.Parameters.RequiredApprovingReviewCount))
			dismiss = dismiss || r.Parameters.DismissStaleReviewsOnPush
			owners = owners || r.Parameters.RequireCodeOwnerReview
		}
	}
	if owners && deref(pr.ReviewDecision) != "APPROVED" {
		for _, n := range pr.ReviewRequests.Nodes {
			if n.AsCodeOwner {
				d.OwnersMissing++
			}
		}
	}
	for _, r := range pr.LatestOpinionatedReviews.Nodes {
		if r.State == "APPROVED" && (!dismiss || r.Commit != nil && r.Commit.OID == pr.HeadRefOid) {
			d.Approvals++
		}
	}
	return d
}

// failing: the conclusions failing a check
var failing = []string{"FAILURE", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE"}

// shownChecks: a commit's checks as deck shows them (see latestChecks: each
// workflow's latest run alone; a review workflow's, ignored)
func shownChecks(env DetailsEnv, r *rollup) []Check {
	out := []Check{}
	checks, statuses := latestChecks(env, r)
	for _, l := range checks {
		c := l.node
		state := "SKIPPED"
		switch conclusion := deref(c.Conclusion); {
		case l.status != "COMPLETED":
			state = "PENDING"
		case conclusion == "CANCELLED":
			state = "CANCELLED"
		case slices.Contains(failing, conclusion):
			state = "FAILURE"
		case conclusion == "SUCCESS":
			state = "SUCCESS"
		}
		out = append(out, Check{Name: c.Name, URL: c.DetailsURL, Started: c.StartedAt, Completed: c.CompletedAt,
			Ignored: l.review || ignoredCheck(env, c), State: state})
	}
	for _, c := range statuses {
		state := "SUCCESS"
		switch *c.State {
		case "FAILURE", "ERROR":
			state = "FAILURE"
		case "PENDING", "EXPECTED":
			state = "PENDING"
		}
		out = append(out, Check{Name: c.Context, URL: c.TargetURL, Started: c.CreatedAt, State: state})
	}
	return out
}

// noIssues: a bot's review saying it found nothing
var noIssues = regexp.MustCompile(`(?i)^\W*No issues found`)

// kept: whether a review or a comment is worth telling: not by one muted, not a bot's "No issues found"
func (env DetailsEnv) kept(s *said) bool {
	if s == nil {
		return true
	}
	who := deref(login(s.Author))
	return !slices.Contains(env.Muted, who) && !(slices.Contains(env.Bots, who) && noIssues.MatchString(deref(s.Body)))
}

// heard: kept, not hidden on GitHub
func (env DetailsEnv) heard(s *said) bool { return env.kept(s) && (s == nil || !s.IsMinimized) }

// hidden: why GitHub hides it (its minimizedReason, lowercase, - for _),
// nil when it doesn't
func hidden(s *said) *string {
	if !s.IsMinimized {
		return nil
	}
	why := strings.ReplaceAll(strings.ToLower(cmp.Or(deref(s.MinimizedReason), "hidden")), "_", "-")
	return &why
}

// hunkHead: a diff hunk's header, the first lines' numbers
var hunkHead = regexp.MustCompile(`^@@ -([0-9]+)(,[0-9]+)? \+([0-9]+)`)

// hunkOf: the code a thread is on: the last n lines of its diff hunk (its
// header left out), the numbers of the first of them in the old file and
// the new (0: no header)
func hunkOf(diff string, n int) (lines []string, old, new int) {
	l := []string{} // ("" | split("\n"): none)
	if diff != "" {
		l = strings.Split(diff, "\n")
	}
	first := ""
	if len(l) > 0 {
		first = l[0]
	}
	h := hunkHead.FindStringSubmatch(first)
	b := l
	if h != nil {
		b = l[1:]
	}
	k := max(len(b)-n, 0)
	count := func(sign string) int {
		c := 0
		for _, line := range b[:k] {
			if !strings.HasPrefix(line, sign) && !strings.HasPrefix(line, `\`) {
				c++
			}
		}
		return c
	}
	if h != nil {
		o, _ := strconv.Atoi(h[1])
		nw, _ := strconv.Atoi(h[3])
		old, new = o+count("+"), nw+count("-")
	}
	return append([]string{}, b[k:]...), old, new
}

// memberships: whether each person asked is a member of the teams asked
// up to 15 seconds before them (a team's auto-assignment), by login: their
// teams' slugs. Asked of GitHub at once, kept a day (by what's asked);
// unknown: none
func (c *Client) memberships(ctx context.Context, env DetailsEnv, org string, d *Details) map[string][]string {
	out := map[string][]string{}
	type pair struct{ login, slug string }
	var pairs []pair
	for _, r := range d.Requests {
		at, ok := parseAt(r.At)
		if r.Login == nil || !ok {
			continue
		}
		for _, t := range d.TeamRequests {
			if tat, ok := parseAt(t.At); ok {
				if gap := at.Sub(tat); gap >= 0 && gap <= 15*time.Second {
					pairs = append(pairs, pair{*r.Login, t.Slug})
				}
			}
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int { return cmp.Or(cmp.Compare(a.login, b.login), cmp.Compare(a.slug, b.slug)) })
	pairs = slices.Compact(pairs)
	if len(pairs) == 0 {
		return out
	}
	var teams []string
	for i, p := range pairs {
		teams = append(teams, fmt.Sprintf("p%d: team(slug: %s) { slug members(query: %s, first: 10) { nodes { login } } }", i, jsonString(p.slug), jsonString(p.login)))
	}
	query := "query($org: String!) { organization(login: $org) { " + strings.Join(teams, " ") + " } }"
	sum := md5.Sum([]byte(org + " " + query))
	kept := filepath.Join(env.MembershipsDir, hex.EncodeToString(sum[:])+".json")
	if info, err := os.Stat(kept); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		if data, err := os.ReadFile(kept); err == nil && json.Unmarshal(data, &out) == nil && out != nil {
			return out
		}
		out = map[string][]string{}
	}
	ctx30, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var a struct {
		Organization map[string]*struct {
			Slug    string
			Members struct {
				Nodes []struct{ Login string }
			}
		}
	}
	if c.Query(ctx30, query, map[string]any{"org": org}, &a) != nil {
		return map[string][]string{} // (unknown: none nested)
	}
	for i := range pairs { // (in the order asked, as jq's reduce)
		t := a.Organization[fmt.Sprintf("p%d", i)]
		if t == nil {
			continue
		}
		for _, m := range t.Members.Nodes {
			out[m.Login] = append(out[m.Login], t.Slug)
		}
	}
	if data, err := json.Marshal(out); err == nil && os.MkdirAll(env.MembershipsDir, 0o755) == nil {
		tmp := fmt.Sprintf("%s.%d", kept, os.Getpid())
		if os.WriteFile(tmp, append(data, '\n'), 0o644) == nil {
			_ = os.Rename(tmp, kept)
		}
		if entries, err := os.ReadDir(env.MembershipsDir); err == nil {
			for _, e := range entries {
				if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".json") && time.Since(info.ModTime()) > 24*time.Hour {
					_ = os.Remove(filepath.Join(env.MembershipsDir, e.Name()))
				}
			}
		}
	}
	return out
}

// Little helpers

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func login(a *author) *string {
	if a == nil {
		return nil
	}
	return a.Login
}

func isBot(a *author) bool { return a != nil && a.Typename == "Bot" }

// cmpNil: two strings maybe null, as jq orders them (null first)
func cmpNil(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return strings.Compare(*a, *b)
}

func parseAt(s *string) (time.Time, bool) {
	if s == nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, *s)
	return t, err == nil
}

// jsonString: v as JSON, on a line (jq's @json, tojson: no HTML escapes)
func jsonString(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}
