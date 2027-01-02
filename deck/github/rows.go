package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const CIChecks = `nodes {
            ... on CheckRun { id name status conclusion checkSuite { workflowRun { createdAt workflow { databaseId name } } } }
            ... on StatusContext { id state }
          }`

const CIRollup = `statusCheckRollup { id
          head: contexts(first: 100) { totalCount pageInfo { endCursor } ` + CIChecks + ` }
          tail: contexts(last: 100) { ` + CIChecks + ` }
        }`

const CIQuery = "commits(last: 1) { nodes { commit { " + CIRollup + " } } }"

const ThreadsQuery = threadsQuery + `
drafts: reviews(states: PENDING, first: 1) { nodes { comments { totalCount } } }`

const StackQuery = "stackEntry { position stack { size } }"

type Rollup = rollup

type ReviewerNode struct {
	Typename                  string `json:"__typename"`
	Login, Slug, CombinedSlug *string
}

// QueueEntry: a pull request in the merge queue
type QueueEntry struct {
	Position             int
	State                string
	EstimatedTimeToMerge *int
	EnqueuedAt           string
	HeadCommit           *struct {
		OID string `json:"oid"`
		Rollup
	}
}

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
	Repository                           struct {
		NameWithOwner    string
		DefaultBranchRef *struct{ Name string }
	}
	IsCrossRepository bool
	AutoMergeRequest  *struct{ EnabledAt string }
	MergeQueueEntry   *QueueEntry
	Commits           struct{ Nodes []struct{ Commit Rollup } }
	StackEntry        *struct {
		Position int
		Stack    struct{ Size int }
	}
	openThreads
	Drafts struct {
		Nodes []struct{ Comments struct{ TotalCount int } }
	}
	Reviews, Conversation struct{ Nodes []said }
	Said                  struct {
		Nodes []struct{ Comments struct{ Nodes []said } }
	}
	ReviewRequests struct {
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
	Returned bool `json:"-"` // review-queue's: back as changed since my review
}

type Opinion struct {
	Author *struct{ Login string }
	State  string
}

type ReviewOf struct {
	State       string
	Author      *author
	SubmittedAt string
	Commit      *struct{ OID string }
	OnBehalfOf  struct {
		Nodes []struct{ CombinedSlug *string }
	}
}

func (p *PR) Login() string { return Deref(login(p.Author)) }

// latest: a check counted: its node, its status (COMPLETED once it has a
// conclusion), whether a review workflow's
type latest struct {
	node   *checkNode
	status string
	review bool
}

// allChecks: the checks between the first 100 and the last 100 fetched too,
// their fields as nodes selects them. Failing: an error, as a check not seen
// may be the one failing
func (c *Client) allChecks(ctx context.Context, nodes string, rollups ...*rollup) error {
	for _, r := range rollups {
		if r == nil || r.StatusCheckRollup == nil {
			continue
		}
		s := r.StatusCheckRollup
		if s.Head.TotalCount <= len(s.Head.Nodes)+len(s.Tail.Nodes) {
			continue
		}
		for after, more := s.Head.PageInfo.EndCursor, true; more; {
			var a struct {
				Node *struct {
					Contexts struct {
						PageInfo struct {
							HasNextPage bool
							EndCursor   string
						}
						Nodes []checkNode
					}
				}
			}
			if err := c.Query(ctx, `query($id: ID!, $after: String) { node(id: $id) { ... on StatusCheckRollup {
      contexts(first: 100, after: $after) { pageInfo { hasNextPage endCursor } `+nodes+` } } } }`,
				map[string]any{"id": s.ID, "after": after}, &a); err != nil {
				return err
			}
			if a.Node == nil {
				return errors.New("its checks not all told")
			}
			s.Rest = append(s.Rest, a.Node.Contexts.Nodes...)
			after, more = a.Node.Contexts.PageInfo.EndCursor, a.Node.Contexts.PageInfo.HasNextPage
		}
	}
	return nil
}

// allCI: allChecks, of pull requests as CIQuery and CIRollup select them
func (c *Client) allCI(ctx context.Context, prs []PR) error {
	var rollups []*rollup
	for i := range prs {
		rollups = append(rollups, prs[i].Head())
		if e := prs[i].MergeQueueEntry; e != nil && e.HeadCommit != nil {
			rollups = append(rollups, &e.HeadCommit.Rollup)
		}
	}
	return c.allChecks(ctx, CIChecks, rollups...)
}

// latestChecks: each workflow's latest run alone, and its statuses.
func latestChecks(env DetailsEnv, r *rollup) (checks []latest, statuses []*checkNode) {
	if r == nil || r.StatusCheckRollup == nil {
		return nil, nil
	}
	all := slices.Concat(r.StatusCheckRollup.Head.Nodes, r.StatusCheckRollup.Rest, r.StatusCheckRollup.Tail.Nodes)
	slices.SortStableFunc(all, func(a, b checkNode) int { return cmpNil(a.ID, b.ID) })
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

func ignoredCheck(env DetailsEnv, c *checkNode) bool {
	return c.Name != nil && slices.Contains(env.IgnoredChecks, *c.Name)
}

// CICounts: failing and running checks (those counted: neither ignored nor a
// review workflow's; its statuses).
func CICounts(env DetailsEnv, r *Rollup) (failed, pending int) {
	checks, statuses := latestChecks(env, r)
	for _, l := range checks {
		if l.review || ignoredCheck(env, l.node) {
			continue
		}
		if l.status != "COMPLETED" {
			pending++
		} else if slices.Contains(failing, Deref(l.node.Conclusion)) {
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

func CI(env DetailsEnv, r *Rollup) string {
	switch failed, pending := CICounts(env, r); {
	case failed > 0:
		return "FAILURE"
	case pending > 0:
		return "PENDING"
	}
	return "SUCCESS"
}

func CIRunning(env DetailsEnv, r *Rollup) string {
	if _, pending := CICounts(env, r); pending > 0 {
		return "yes"
	}
	return "no"
}

func BotReviewing(env DetailsEnv, r *Rollup) bool {
	checks, _ := latestChecks(env, r)
	return slices.ContainsFunc(checks, func(l latest) bool { return !ignoredCheck(env, l.node) && l.review && l.status != "COMPLETED" })
}

func BotReviewFailed(env DetailsEnv, r *Rollup) bool {
	checks, _ := latestChecks(env, r)
	checks = slices.DeleteFunc(checks, func(l latest) bool { return ignoredCheck(env, l.node) })
	return !slices.ContainsFunc(checks, func(l latest) bool { return l.review && l.status != "COMPLETED" }) &&
		slices.ContainsFunc(checks, func(l latest) bool {
			return l.review && l.status == "COMPLETED" && slices.Contains(failing, Deref(l.node.Conclusion))
		})
}

func (p *PR) Head() *Rollup {
	if len(p.Commits.Nodes) == 0 {
		return nil
	}
	return &p.Commits.Nodes[0].Commit
}

// Threads: not counting those whose latest comment I acknowledged
func (p *PR) Threads(env DetailsEnv) int {
	return len(slices.DeleteFunc(p.unresolved(), func(t openThread) bool {
		return len(t.Latest.Nodes) > 0 && env.Acked[Deref(t.Latest.Nodes[0].ID)]
	}))
}

// ThreadsBy: those unresolved login started, acknowledged or not
func (p *PR) ThreadsBy(login string) int {
	n := 0
	for _, t := range p.unresolved() {
		if c := t.Comments.Nodes; len(c) > 0 && c[0].Author != nil && Deref(c[0].Author.Login) == login {
			n++
		}
	}
	return n
}

func (p *PR) BotThreads(env DetailsEnv) int {
	n := 0
	for _, t := range p.unresolved() {
		c := t.Comments.Nodes
		if len(c) > 0 && c[0].Author != nil && slices.Contains(env.Bots, Deref(c[0].Author.Login)) {
			n++
		}
	}
	return n
}

// BotApproved: a bot of mine approved its latest commit, not one before
func (p *PR) BotApproved(env DetailsEnv) bool {
	return p.HeadRefOid != "" && slices.ContainsFunc(p.LatestReviews.Nodes, func(r ReviewOf) bool {
		return r.State == "APPROVED" && r.Author != nil && slices.Contains(env.Bots, Deref(r.Author.Login)) &&
			r.Commit != nil && r.Commit.OID == p.HeadRefOid
	})
}

func (p *PR) DraftCount() int {
	n := 0
	for _, d := range p.Drafts.Nodes {
		n += d.Comments.TotalCount
	}
	return n
}

const BaseQuery = "baseRefName headRefName isCrossRepository repository { nameWithOwner defaultBranchRef { name } }"

// Base: the branch it merges into, - for its repository's default one
func (p *PR) Base() string {
	if d := p.Repository.DefaultBranchRef; p.BaseRefName == "" || d == nil || d.Name == p.BaseRefName {
		return "-"
	}
	return p.BaseRefName
}

// Stack: <position>/<size>, - in none
func (p *PR) Stack() string {
	if p.StackEntry == nil {
		return "-"
	}
	return fmt.Sprintf("%d/%d", p.StackEntry.Position, p.StackEntry.Stack.Size)
}

func (p *PR) OpenComments(env DetailsEnv) []said {
	return env.saidNodes(&openComments{Reviews: p.Reviews, Conversation: p.Conversation})
}

var sentryURL = regexp.MustCompile(`sentry\.io/(?:organizations/[^/]+/)?issues/([A-Za-z0-9-]+)`)
var sentryFixes = regexp.MustCompile(`(?i)\b(?:fix(?:es|ed)?|resolve[sd]?)\s+([A-Z][A-Z0-9_]*-[0-9A-Z]+)`)

// SentryIDs: by their page's URL (short id or id), or as Sentry's "Fixes
// <short id>"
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
// into GitHub's resource limits past 15 or so)
const SearchBatch = 10

// SearchPRs: the first 100, in the search's order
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
		if seen[p.ID] { // each once, should the search have changed in between
			continue
		}
		seen[p.ID] = true
		prs = append(prs, p)
	}
	return first.Viewer.Login, prs, c.allCI(ctx, prs)
}

func quoted(ids []string) string {
	var q []string
	for _, id := range ids {
		q = append(q, strconv.Quote(id))
	}
	return strings.Join(q, ", ")
}

// SaidAt: when someone else last said something on it (unix; 0: never), a
// review by when it was submitted: its comments, a thread's replies too, are
// dated as drafted
func (p *PR) SaidAt(env DetailsEnv) int64 { return p.lastSaid(env, false) }

// SpokenAt: SaidAt, bots aside
func (p *PR) SpokenAt(env DetailsEnv) int64 { return p.lastSaid(env, true) }

func (p *PR) lastSaid(env DetailsEnv, people bool) int64 {
	last := int64(0)
	hear := func(s *said, at *string) {
		if people && (s.Author != nil && s.Author.Typename == "Bot" || slices.Contains(env.Bots, Deref(login(s.Author)))) {
			return
		}
		if t, ok := parseAt(at); ok && !s.ViewerDidAuthor && env.heard(s) {
			last = max(last, t.Unix())
		}
	}
	for i := range p.Reviews.Nodes {
		r := &p.Reviews.Nodes[i]
		if Deref(r.State) != "APPROVED" || notBlank.MatchString(Deref(r.Body)) {
			hear(r, r.SubmittedAt) // nil: pending
		}
	}
	for i := range p.Conversation.Nodes {
		hear(&p.Conversation.Nodes[i], p.Conversation.Nodes[i].CreatedAt)
	}
	return last
}

func (p *PR) OpenCount(env DetailsEnv) int { return len(p.OpenComments(env)) }

// PRsByAlias: aliases p0 to p<n-1>; those found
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
	return viewer.Login, prs, c.allCI(ctx, prs)
}
