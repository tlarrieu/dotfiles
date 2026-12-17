package github

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// What the trackers read of a pull request, for their rows (merge-queue's,
// review-queue's): lib/github.sh's github_*_query selections, and their
// jq (github_ci_jq, github_threads_jq, github_comments_jq,
// github_stack_jq), the same

// CIChecks: a commit's checks, as the CI reads them (github_ci_checks)
const CIChecks = `nodes {
            ... on CheckRun { id name status conclusion checkSuite { workflowRun { createdAt workflow { databaseId name } } } }
            ... on StatusContext { id state }
          }`

// CIRollup: a Commit's checks (github_ci_rollup)
const CIRollup = `statusCheckRollup {
          head: contexts(first: 100) { ` + CIChecks + ` }
          tail: contexts(last: 100) { ` + CIChecks + ` }
        }`

// CIQuery: a PullRequest's last commit's checks (github_ci_query)
const CIQuery = "commits(last: 1) { nodes { commit { " + CIRollup + " } } }"

// CommentsQuery: a PullRequest's reviews and comments, the last 50 of
// each, for its open comments (github_comments_query)
const CommentsQuery = openCommentsQuery

// ThreadsQuery: a PullRequest's review threads, my pending review's
// comments (github_threads_query)
const ThreadsQuery = threadsQuery + `
drafts: reviews(states: PENDING, first: 1) { nodes { comments { totalCount } } }`

// StackQuery: a PullRequest's stack (github_stack_query)
const StackQuery = "stackEntry { position stack { size } }"

// Rollup: a commit's checks, as asked (see CIRollup)
type Rollup = rollup

// ReviewerNode: a review requested from (a User's login, a Team's slug)
type ReviewerNode struct {
	Typename                  string `json:"__typename"`
	Login, Slug, CombinedSlug *string
}

// PR: a pull request, as the trackers' selections have it (each reading
// its own fields)
type PR struct {
	ID, State, Title, URL                string
	Number, Additions, Deletions         int
	BaseRefName, HeadRefName, HeadRefOid string
	IsDraft                              bool
	UpdatedAt, CreatedAt                 string
	ReviewDecision                       *string
	Mergeable                            string
	Body                                 *string
	Author                               *author
	Repository                           struct{ NameWithOwner string }
	AutoMergeRequest                     *struct{ EnabledAt string }
	MergeQueueEntry                      *struct {
		Position             int
		State                string
		EstimatedTimeToMerge *int
		EnqueuedAt           string
		HeadCommit           *struct {
			OID string `json:"oid"`
			Rollup
		}
	}
	Commits    struct{ Nodes []struct{ Commit Rollup } }
	StackEntry *struct {
		Position int
		Stack    struct{ Size int }
	}
	ReviewThreads struct {
		Nodes []struct {
			IsResolved bool
			Comments   struct {
				Nodes []struct {
					State  *string
					Author *struct{ Login *string }
				}
			}
			Latest struct{ Nodes []struct{ ID *string } }
		}
	}
	Drafts struct {
		Nodes []struct{ Comments struct{ TotalCount int } }
	}
	Reviews, Conversation struct{ Nodes []said }
	ReviewRequests        struct {
		Nodes []struct{ RequestedReviewer *ReviewerNode }
	}
	LatestOpinionatedReviews struct{ Nodes []Opinion }
	LatestReviews            struct{ Nodes []ReviewOf }
	History                  struct {
		Nodes []struct {
			Commit struct {
				OID           string `json:"oid"`
				CommittedDate string
				Parents       struct{ TotalCount int }
			}
		}
	}
	TimelineItems struct {
		Nodes []struct {
			Typename          string `json:"__typename"`
			CreatedAt         string
			RequestedReviewer *ReviewerNode
		}
	}
	Returned bool `json:"-"` // (review-queue's: back as changed since my review)
}

// Opinion: a latest opinionated review
type Opinion struct {
	Author *struct{ Login string }
	State  string
}

// ReviewOf: a reviewer's latest review (the trackers')
type ReviewOf struct {
	State       string
	Author      *author
	SubmittedAt string
	Commit      *struct{ OID string }
	OnBehalfOf  struct {
		Nodes []struct{ CombinedSlug *string }
	}
}

// Login: its author's ("": none, a ghost)
func (p *PR) Login() string { return deref(login(p.Author)) }

// latest: a check counted: its node, its status (COMPLETED once it has a
// conclusion), whether a review workflow's
type latest struct {
	node   *checkNode
	status string
	review bool
}

// latestChecks: a commit's checks, each workflow's latest run alone, and
// its statuses (latest_checks)
func latestChecks(env DetailsEnv, r *rollup) (checks []latest, statuses []*checkNode) {
	if r == nil || r.StatusCheckRollup == nil {
		return nil, nil
	}
	all := append(slices.Clone(r.StatusCheckRollup.Head.Nodes), r.StatusCheckRollup.Tail.Nodes...)
	slices.SortStableFunc(all, func(a, b checkNode) int { return cmpNil(a.ID, b.ID) }) // (unique_by(.id): sorted)
	all = slices.CompactFunc(all, func(a, b checkNode) bool { return cmpNil(a.ID, b.ID) == 0 })
	runKey := func(c *checkNode) (key string, at *string, ok bool) {
		if c.CheckSuite == nil || c.CheckSuite.WorkflowRun == nil {
			return "", nil, false
		}
		run := c.CheckSuite.WorkflowRun
		key = "null"
		if run.Workflow != nil && run.Workflow.DatabaseID != nil {
			key = strconv.FormatInt(*run.Workflow.DatabaseID, 10)
		}
		return key, run.CreatedAt, true
	}
	newest := map[string]*string{}
	for i := range all {
		if all[i].Status == nil {
			continue
		}
		if key, at, ok := runKey(&all[i]); ok {
			if cur, seen := newest[key]; !seen || cmpNil(at, cur) > 0 {
				newest[key] = at
			}
		}
	}
	for i := range all {
		c := &all[i]
		if c.State != nil {
			statuses = append(statuses, c)
		}
		if c.Status == nil {
			continue
		}
		review := false
		if key, at, ok := runKey(c); ok {
			if cmpNil(at, newest[key]) != 0 {
				continue
			}
			if wf := c.CheckSuite.WorkflowRun.Workflow; wf != nil && wf.Name != nil {
				review = slices.ContainsFunc(env.ReviewWorkflows, func(p string) bool { return strings.HasPrefix(*wf.Name, p) })
			}
		}
		status := *c.Status
		if c.Conclusion != nil {
			status = "COMPLETED"
		}
		checks = append(checks, latest{c, status, review})
	}
	return checks, statuses
}

// ignoredCheck: whether the CI leaves a check out (github.ignored_checks)
func ignoredCheck(env DetailsEnv, c *checkNode) bool {
	return c.Name != nil && slices.Contains(env.IgnoredChecks, *c.Name)
}

// CICounts: a commit's checks failing, running (ci_counts: those counted,
// neither ignored nor a review workflow's; its statuses)
func CICounts(env DetailsEnv, r *Rollup) (failed, pending int) {
	checks, statuses := latestChecks(env, r)
	for _, l := range checks {
		if l.review || ignoredCheck(env, l.node) {
			continue
		}
		if l.status != "COMPLETED" {
			pending++
		} else if slices.Contains(failing, deref(l.node.Conclusion)) {
			failed++
		}
	}
	for _, s := range statuses {
		switch *s.State {
		case "FAILURE", "ERROR":
			failed++
		case "PENDING", "EXPECTED":
			pending++
		}
	}
	return failed, pending
}

// CI: FAILURE, PENDING or SUCCESS (ci)
func CI(env DetailsEnv, r *Rollup) string {
	switch failed, pending := CICounts(env, r); {
	case failed > 0:
		return "FAILURE"
	case pending > 0:
		return "PENDING"
	}
	return "SUCCESS"
}

// CIRunning: yes while checks still run (ci_running)
func CIRunning(env DetailsEnv, r *Rollup) string {
	if _, pending := CICounts(env, r); pending > 0 {
		return "yes"
	}
	return "no"
}

// BotReviewing: whether a review workflow's check runs (bot_reviewing)
func BotReviewing(env DetailsEnv, r *Rollup) bool {
	checks, _ := latestChecks(env, r)
	return slices.ContainsFunc(checks, func(l latest) bool { return !ignoredCheck(env, l.node) && l.review && l.status != "COMPLETED" })
}

// BotReviewFailed: whether one failed, none running (bot_review_failed)
func BotReviewFailed(env DetailsEnv, r *Rollup) bool {
	checks, _ := latestChecks(env, r)
	checks = slices.DeleteFunc(checks, func(l latest) bool { return ignoredCheck(env, l.node) })
	return !slices.ContainsFunc(checks, func(l latest) bool { return l.review && l.status != "COMPLETED" }) &&
		slices.ContainsFunc(checks, func(l latest) bool {
			return l.review && l.status == "COMPLETED" && slices.Contains(failing, deref(l.node.Conclusion))
		})
}

// Head: its last commit's checks
func (p *PR) Head() *Rollup {
	if len(p.Commits.Nodes) == 0 {
		return nil
	}
	return &p.Commits.Nodes[0].Commit
}

// UnresolvedThreads: its unresolved review threads, my drafts' aside
// (unresolved_thread_nodes), the indexes of
func (p *PR) unresolved() []int {
	var out []int
	for i, t := range p.ReviewThreads.Nodes {
		if t.IsResolved || len(t.Comments.Nodes) > 0 && deref(t.Comments.Nodes[0].State) == "PENDING" {
			continue
		}
		out = append(out, i)
	}
	return out
}

// Threads: how many unresolved threads count: not those whose latest
// comment I acknowledged (unresolved_threads)
func (p *PR) Threads(env DetailsEnv) int {
	n := 0
	for _, i := range p.unresolved() {
		latest := p.ReviewThreads.Nodes[i].Latest.Nodes
		if len(latest) == 0 || !env.Acked[deref(latest[0].ID)] {
			n++
		}
	}
	return n
}

// BotThreads: the unresolved threads a bot started (bot_unaddressed's)
func (p *PR) BotThreads(env DetailsEnv) int {
	n := 0
	for _, i := range p.unresolved() {
		c := p.ReviewThreads.Nodes[i].Comments.Nodes
		if len(c) > 0 && c[0].Author != nil && slices.Contains(env.Bots, deref(c[0].Author.Login)) {
			n++
		}
	}
	return n
}

// DraftCount: the comments my pending review holds (drafts)
func (p *PR) DraftCount() int {
	n := 0
	for _, d := range p.Drafts.Nodes {
		n += d.Comments.TotalCount
	}
	return n
}

// Stack: its place in its stack, <position>/<size>, - in none (stack)
func (p *PR) Stack() string {
	if p.StackEntry == nil {
		return "-"
	}
	return fmt.Sprintf("%d/%d", p.StackEntry.Position, p.StackEntry.Stack.Size)
}

// OpenComments: its open comments, oldest first (open_comment_nodes)
func (p *PR) OpenComments(env DetailsEnv) []said {
	return env.saidNodes(&openComments{Reviews: p.Reviews, Conversation: p.Conversation}, true)
}

// sentryIDs: the Sentry issues a body names (github_sentry_ids_jq)
var sentryURL = regexp.MustCompile(`sentry\.io/(?:organizations/[^/]+/)?issues/([A-Za-z0-9-]+)`)
var sentryFixes = regexp.MustCompile(`(?i)\b(?:fix(?:es|ed)?|resolve[sd]?)\s+([A-Z][A-Z0-9_]*-[0-9A-Z]+)`)

// SentryIDs: the Sentry issues a body names, by their page's URL (short
// id or id), or as Sentry's "Fixes <short id>", unique, sorted
// (sentry_ids)
func SentryIDs(body string) []string {
	var out []string
	for _, re := range []*regexp.Regexp{sentryURL, sentryFixes} {
		for _, m := range re.FindAllStringSubmatch(body, -1) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// SearchBatch: the pull requests fetched in one go (a heavy selection runs
// into GitHub's resource limits past 15 or so: github_search_batch)
const SearchBatch = 10

// SearchPRs: pull requests searched for (query: as in GitHub's search box,
// its advanced search), selection fetched for each, SearchBatch at a time:
// the viewer's login, the first 100, in the search's order, each once
// (github_search_prs)
func (c *Client) SearchPRs(ctx context.Context, query, selection string) (string, []PR, error) {
	var first struct {
		Viewer struct{ Login string }
		Search struct {
			IssueCount int
			Nodes      []json.RawMessage
		}
	}
	if err := c.Query(ctx, `query($q: String!) {
    viewer { login }
    search(type: ISSUE_ADVANCED, first: `+strconv.Itoa(SearchBatch)+`, query: $q) {
      issueCount
      nodes { ... on PullRequest { id `+selection+` } }
    }
  }`, map[string]any{"q": query}, &first); err != nil {
		return "", nil, err
	}
	raw := first.Search.Nodes
	if first.Search.IssueCount > SearchBatch {
		var found struct {
			Search struct{ Nodes []struct{ ID string } }
		}
		if err := c.Query(ctx, `query($q: String!) {
      search(type: ISSUE_ADVANCED, first: 100, query: $q) { nodes { ... on PullRequest { id } } }
    }`, map[string]any{"q": query}, &found); err != nil {
			return "", nil, err
		}
		var ids []string
		for i, n := range found.Search.Nodes {
			if i >= SearchBatch && n.ID != "" {
				ids = append(ids, n.ID)
			}
		}
		for i := 0; i < len(ids); i += SearchBatch {
			batch := ids[i:min(i+SearchBatch, len(ids))]
			var a struct{ Nodes []json.RawMessage }
			if err := c.Query(ctx, `query { nodes(ids: [`+quoted(batch)+`]) { ... on PullRequest { id `+selection+` } } }`, nil, &a); err != nil {
				return "", nil, err
			}
			raw = append(raw, a.Nodes...)
		}
	}
	var prs []PR
	seen := map[string]bool{}
	for _, r := range raw {
		var p PR
		if err := json.Unmarshal(r, &p); err != nil {
			return "", nil, err
		}
		if seen[p.ID] { // (each once, should the search have changed in between)
			continue
		}
		seen[p.ID] = true
		prs = append(prs, p)
	}
	return first.Viewer.Login, prs, nil
}

func quoted(ids []string) string {
	var q []string
	for _, id := range ids {
		q = append(q, strconv.Quote(id))
	}
	return strings.Join(q, ", ")
}

// OpenCount: how many open comments it has (open_comments)
func (p *PR) OpenCount(env DetailsEnv) int { return len(p.OpenComments(env)) }

// BotUnaddressed: a review bot's comments not settled yet: its unresolved
// threads, its open comments (review-queue's bot_unaddressed)
func (p *PR) BotUnaddressed(env DetailsEnv) int {
	n := p.BotThreads(env)
	for _, s := range p.OpenComments(env) {
		if slices.Contains(env.Bots, deref(login(s.Author))) {
			n++
		}
	}
	return n
}

// Teams: the slugs of my teams (user/teams, every page)
func (c *Client) Teams(ctx context.Context) ([]string, error) {
	slugs := []string{}
	for page := 1; ; page++ {
		var teams []struct{ Slug string }
		if err := c.REST(ctx, "GET", "user/teams?per_page=100&page="+strconv.Itoa(page), nil, &teams); err != nil {
			return nil, err
		}
		for _, t := range teams {
			slugs = append(slugs, t.Slug)
		}
		if len(teams) < 100 {
			return slugs, nil
		}
	}
}

// PRsByAlias: pull requests asked for by alias, p0 to p<n-1> (each a
// repository's pullRequest, selected as aliases says): the viewer's login,
// those found, in the aliases' order
func (c *Client) PRsByAlias(ctx context.Context, aliases string, n int) (string, []PR, error) {
	var a map[string]json.RawMessage
	if err := c.Query(ctx, "query { viewer { login } "+aliases+" }", nil, &a); err != nil {
		return "", nil, err
	}
	var viewer struct{ Login string }
	_ = json.Unmarshal(a["viewer"], &viewer)
	var prs []PR
	for i := range n {
		var r *struct{ PullRequest *PR }
		if raw, ok := a["p"+strconv.Itoa(i)]; ok {
			if err := json.Unmarshal(raw, &r); err != nil {
				return "", nil, err
			}
		}
		if r != nil && r.PullRequest != nil {
			prs = append(prs, *r.PullRequest)
		}
	}
	return viewer.Login, prs, nil
}
