package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"deck/source"
)

// What deck asks of GitHub besides a pull request's details: the helpers
// deck calls (their names, in each comment, as native.go calls them)

// PRDiff: repo#number's diff, as GitHub has it (unified, no color):
// github_pr_diff, deck's Diff tab
func (c *Client) PRDiff(ctx context.Context, repo string, number int) (string, error) {
	return text(c.diff.RequestWithContext(ctx, http.MethodGet, fmt.Sprintf("repos/%s/pulls/%d", repo, number), nil))
}

// PRHeadOid: repo#number's head commit (fetched before its diff, see
// PRDiff: pushed to between, the commit's the older, a draft on the diff
// refused, see DraftComment): github_pr_head_oid
func (c *Client) PRHeadOid(ctx context.Context, repo string, number int) (string, error) {
	owner, name, _ := strings.Cut(repo, "/")
	var a struct {
		Repository struct{ PullRequest *struct{ HeadRefOid string } }
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { headRefOid } } }`,
		map[string]any{"owner": owner, "name": name, "number": number}, &a); err != nil {
		return "", err
	}
	if a.Repository.PullRequest == nil {
		return "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	return a.Repository.PullRequest.HeadRefOid, nil
}

// PRHead: repo#number as deck heads it (a link to it, peeked at): its
// title, author, state, draft or not, size, page, as gh pr view --json
// prints them: github_pr_head
func (c *Client) PRHead(ctx context.Context, repo string, number int) (map[string]any, error) {
	var a struct {
		Repository struct {
			PullRequest *struct {
				Title, State, URL    string
				IsDraft              bool
				Additions, Deletions int
				Author               *struct {
					Typename string `json:"__typename"`
					Login    string
					ID       string
					Name     *string
				}
			}
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        title state url isDraft additions deletions
        author { __typename login ... on User { id name } ... on Bot { id } } } }
    }`, prVars(repo, number), &a); err != nil {
		return nil, err
	}
	pr := a.Repository.PullRequest
	if pr == nil {
		return nil, fmt.Errorf("no pull request %s#%d", repo, number)
	}
	head := map[string]any{"title": pr.Title, "state": pr.State, "url": pr.URL, "isDraft": pr.IsDraft,
		"additions": pr.Additions, "deletions": pr.Deletions, "author": map[string]any{}}
	if a := pr.Author; a != nil { // (as gh has it: a bot's, app/<login>, no id)
		author := map[string]any{"login": "app/" + a.Login, "is_bot": true}
		if a.Typename != "Bot" {
			author = map[string]any{"id": a.ID, "login": a.Login, "name": deref(a.Name), "is_bot": false}
		}
		head["author"] = author
	}
	return head, nil
}

func prVars(repo string, number int) map[string]any {
	owner, name, _ := strings.Cut(repo, "/")
	return map[string]any{"owner": owner, "name": name, "number": number}
}

// pr: repo#number's node id, whether a draft, its state
func (c *Client) pr(ctx context.Context, repo string, number int) (id string, draft bool, state string, err error) {
	var a struct {
		Repository struct {
			PullRequest *struct {
				ID, State string
				IsDraft   bool
			}
		}
	}
	err = c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { id isDraft state } } }`, prVars(repo, number), &a)
	if err == nil && a.Repository.PullRequest == nil {
		err = fmt.Errorf("no pull request %s#%d", repo, number)
	}
	if err != nil {
		return "", false, "", err
	}
	pr := a.Repository.PullRequest
	return pr.ID, pr.IsDraft, pr.State, nil
}

// ToggleQueue: repo#number added to the merge queue (GitHub's "Merge when
// ready", in false), saying where it stands, or removed from it (in):
// toggle_queue
func (c *Client) ToggleQueue(ctx context.Context, repo string, number int, in bool) (string, error) {
	id, _, _, err := c.pr(ctx, repo, number)
	if err != nil {
		return "", err
	}
	if in {
		return "", c.Query(ctx, `mutation($id: ID!) { dequeuePullRequest(input: {id: $id}) { clientMutationId } }`,
			map[string]any{"id": id}, &struct{}{})
	}
	var a struct {
		EnqueuePullRequest struct {
			MergeQueueEntry struct {
				Position int
				State    string
			}
		}
	}
	if err := c.Query(ctx, `mutation($id: ID!) {
      enqueuePullRequest(input: {pullRequestId: $id}) { mergeQueueEntry { position state } } }`, map[string]any{"id": id}, &a); err != nil {
		return "", err
	}
	e := a.EnqueuePullRequest.MergeQueueEntry
	return fmt.Sprintf("In the merge queue, position %d (%s)", e.Position, strings.ReplaceAll(strings.ToLower(e.State), "_", " ")), nil
}

// Ready: repo#number marked ready for review, or (undo) back to a draft,
// as gh pr ready does (one already so: left as it is): github_ready
func (c *Client) Ready(ctx context.Context, repo string, number int, undo bool) error {
	id, draft, state, err := c.pr(ctx, repo, number)
	switch {
	case err != nil:
		return err
	case state != "OPEN":
		return fmt.Errorf("Pull request %s#%d is closed. Only draft pull requests can be marked as \"ready for review\"", repo, number)
	case undo && !draft:
		return c.Query(ctx, `mutation($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { clientMutationId } }`,
			map[string]any{"id": id}, &struct{}{})
	case !undo && draft:
		return c.Query(ctx, `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { clientMutationId } }`,
			map[string]any{"id": id}, &struct{}{})
	}
	return nil
}

// Close: repo#number closed, or (reopen) opened again (one already so:
// left as it is): github_close
func (c *Client) Close(ctx context.Context, repo string, number int, reopen bool) error {
	id, _, state, err := c.pr(ctx, repo, number)
	switch {
	case err != nil:
		return err
	case state == "MERGED":
		return fmt.Errorf("Pull request %s#%d is merged already", repo, number)
	case reopen && state == "CLOSED":
		return c.Query(ctx, `mutation($id: ID!) { reopenPullRequest(input: {pullRequestId: $id}) { clientMutationId } }`,
			map[string]any{"id": id}, &struct{}{})
	case !reopen && state == "OPEN":
		return c.Query(ctx, `mutation($id: ID!) { closePullRequest(input: {pullRequestId: $id}) { clientMutationId } }`,
			map[string]any{"id": id}, &struct{}{})
	}
	return nil
}

// EditPR: repo#number's title and description (body: markdown) written
// anew: github_edit_pr
func (c *Client) EditPR(ctx context.Context, repo string, number int, title, body string) error {
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("No title: %s#%d left as it was", repo, number)
	}
	id, _, _, err := c.pr(ctx, repo, number)
	if err != nil {
		return err
	}
	return c.Query(ctx, `mutation($id: ID!, $title: String!, $body: String!) {
      updatePullRequest(input: {pullRequestId: $id, title: $title, body: $body}) { clientMutationId } }`,
		map[string]any{"id": id, "title": title, "body": body}, &struct{}{})
}

// Comment: a comment on repo#number (body: markdown), as a reply in its
// review thread thread (its node id) when given, else on its
// conversation; printing the reply's id, the comment's page:
// github_comment
func (c *Client) Comment(ctx context.Context, repo string, number int, body, thread string) (string, error) {
	if thread != "" {
		var a struct {
			AddPullRequestReviewThreadReply struct{ Comment struct{ ID string } }
		}
		err := c.Query(ctx, `mutation($thread: ID!, $body: String!) {
        addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $thread, body: $body}) { comment { id } } }`,
			map[string]any{"thread": thread, "body": body}, &a)
		return a.AddPullRequestReviewThreadReply.Comment.ID, err
	}
	id, _, _, err := c.pr(ctx, repo, number)
	if err != nil {
		return "", err
	}
	var a struct {
		AddComment struct {
			CommentEdge struct{ Node struct{ URL string } }
		}
	}
	err = c.Query(ctx, `mutation($id: ID!, $body: String!) {
      addComment(input: {subjectId: $id, body: $body}) { commentEdge { node { url } } } }`, map[string]any{"id": id, "body": body}, &a)
	return a.AddComment.CommentEdge.Node.URL, err
}

// Resolve: the review thread id resolved (resolved false: unresolved)
func (c *Client) Resolve(ctx context.Context, id string, resolved bool) error {
	op := "resolveReviewThread"
	if !resolved {
		op = "unresolveReviewThread"
	}
	return c.Query(ctx, `mutation($id: ID!) { `+op+`(input: {threadId: $id}) { thread { isResolved } } }`, map[string]any{"id": id}, &struct{}{})
}

// Hidings: the reasons a comment is hidden for (minimizeComment's
// classifier), in the picker's order
var Hidings = []string{"OUTDATED", "RESOLVED", "DUPLICATE", "OFF_TOPIC", "SPAM", "ABUSE", "LOW_QUALITY"}

// Hide: the comment id hidden, for reason (one of Hidings; "": shown again)
func (c *Client) Hide(ctx context.Context, id, reason string) error {
	if reason == "" {
		return c.Query(ctx, `mutation($id: ID!) { unminimizeComment(input: {subjectId: $id}) { unminimizedComment { isMinimized } } }`,
			map[string]any{"id": id}, &struct{}{})
	}
	if !slices.Contains(Hidings, reason) {
		return fmt.Errorf("Not a reason to hide a comment for: %s", reason)
	}
	return c.Query(ctx, `mutation($id: ID!, $why: ReportedContentClassifiers!) { minimizeComment(input: {subjectId: $id, classifier: $why}) { minimizedComment { isMinimized } } }`,
		map[string]any{"id": id, "why": reason}, &struct{}{})
}

// Reactions: GitHub's (ReactionContent), in its picker's order
var Reactions = []string{"THUMBS_UP", "THUMBS_DOWN", "LAUGH", "HOORAY", "CONFUSED", "HEART", "ROCKET", "EYES"}

// React: my reaction content (one of Reactions) on id (a comment, a
// review), added (add false: removed)
func (c *Client) React(ctx context.Context, id, content string, add bool) error {
	if !slices.Contains(Reactions, content) {
		return fmt.Errorf("Not one of GitHub's reactions: %s", content)
	}
	op := "addReaction"
	if !add {
		op = "removeReaction"
	}
	return c.Query(ctx, `mutation($id: ID!, $content: ReactionContent!) { `+op+`(input: {subjectId: $id, content: $content}) { reaction { content } } }`,
		map[string]any{"id": id, "content": content}, &struct{}{})
}

// EditComment: a comment of mine (its node id: on a conversation, in a
// review thread, a review's summary) written anew
func (c *Client) EditComment(ctx context.Context, id, body string) error {
	var a struct {
		Node *struct {
			Typename string `json:"__typename"`
		}
	}
	if err := c.Query(ctx, `query($id: ID!) { node(id: $id) { __typename } }`, map[string]any{"id": id}, &a); err != nil {
		return err
	}
	kind := ""
	if a.Node != nil {
		kind = a.Node.Typename
	}
	var mutation string
	switch kind {
	case "IssueComment":
		mutation = `updateIssueComment(input: {id: $id, body: $body}) { clientMutationId }`
	case "PullRequestReviewComment":
		mutation = `updatePullRequestReviewComment(input: {pullRequestReviewCommentId: $id, body: $body}) { clientMutationId }`
	case "PullRequestReview":
		mutation = `updatePullRequestReview(input: {pullRequestReviewId: $id, body: $body}) { clientMutationId }`
	default:
		return fmt.Errorf("Not a comment I can edit (%s)", cmp.Or(kind, "not found"))
	}
	return c.Query(ctx, `mutation($id: ID!, $body: String!) { `+mutation+` }`, map[string]any{"id": id, "body": body}, &struct{}{})
}

// DeleteComment: a comment of mine (its node id: on a conversation, in a
// review thread) deleted for good; a review's summary can't be (GitHub
// keeps the review): github_delete_comment
func (c *Client) DeleteComment(ctx context.Context, id string) error {
	var a struct {
		Node *struct {
			Typename string `json:"__typename"`
		}
	}
	if err := c.Query(ctx, `query($id: ID!) { node(id: $id) { __typename } }`, map[string]any{"id": id}, &a); err != nil {
		return err
	}
	kind := ""
	if a.Node != nil {
		kind = a.Node.Typename
	}
	var mutation string
	switch kind {
	case "IssueComment":
		mutation = `deleteIssueComment(input: {id: $id}) { clientMutationId }`
	case "PullRequestReviewComment":
		mutation = `deletePullRequestReviewComment(input: {id: $id}) { clientMutationId }`
	case "PullRequestReview":
		return errors.New("A review's summary can't be deleted: c to edit it")
	default:
		return fmt.Errorf("Not a comment I can delete (%s)", cmp.Or(kind, "not found"))
	}
	return c.Query(ctx, `mutation($id: ID!) { `+mutation+` }`, map[string]any{"id": id}, &struct{}{})
}

// pendingReview: repo#number's node id, my pending review's ("": none)
// (PendingReview's pr and review)
func (c *Client) pendingReview(ctx context.Context, repo string, number int) (pr, review string, err error) {
	var a struct {
		Viewer     struct{ Login string }
		Repository struct {
			PullRequest *struct {
				ID      string
				Reviews struct {
					Nodes []struct {
						ID     string
						Author *struct{ Login string }
					}
				}
			}
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      viewer { login }
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        id reviews(states: PENDING, first: 10) { nodes { id author { login } } } } }
    }`, prVars(repo, number), &a); err != nil {
		return "", "", err
	}
	p := a.Repository.PullRequest
	if p == nil {
		return "", "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	for _, r := range p.Reviews.Nodes {
		if r.Author != nil && r.Author.Login == a.Viewer.Login {
			return p.ID, r.ID, nil
		}
	}
	return p.ID, "", nil
}

// SubmitReview: my review of repo#number submitted: event (APPROVE,
// REQUEST_CHANGES or COMMENT), body its summary ("": none). My pending
// review's drafts go with it; none pending, a review of its own, on the
// head. Prints its page: github_submit_review
func (c *Client) SubmitReview(ctx context.Context, repo string, number int, event, body string) (string, error) {
	pr, review, err := c.pendingReview(ctx, repo, number)
	if err != nil {
		return "", err
	}
	var a struct {
		SubmitPullRequestReview, AddPullRequestReview struct{ PullRequestReview struct{ URL string } }
	}
	if review != "" {
		err = c.Query(ctx, `mutation($review: ID!, $event: PullRequestReviewEvent!, $body: String) {
        submitPullRequestReview(input: {pullRequestReviewId: $review, event: $event, body: $body}) { pullRequestReview { url } } }`,
			map[string]any{"review": review, "event": event, "body": body}, &a)
	} else {
		err = c.Query(ctx, `mutation($pr: ID!, $event: PullRequestReviewEvent!, $body: String) {
        addPullRequestReview(input: {pullRequestId: $pr, event: $event, body: $body}) { pullRequestReview { url } } }`,
			map[string]any{"pr": pr, "event": event, "body": body}, &a)
	}
	url := cmp.Or(a.SubmitPullRequestReview.PullRequestReview.URL, a.AddPullRequestReview.PullRequestReview.URL)
	if err == nil && url == "" {
		err = errors.New("GitHub took no review")
	}
	return url, err
}

// DiscardReview: my pending review of repo#number discarded, its drafts
// all with it: github_discard_review
func (c *Client) DiscardReview(ctx context.Context, repo string, number int) error {
	_, review, err := c.pendingReview(ctx, repo, number)
	if err != nil {
		return err
	}
	if review == "" {
		return errors.New("no pending review of mine there")
	}
	return c.Query(ctx, `mutation($review: ID!) { deletePullRequestReview(input: {pullRequestReviewId: $review}) { clientMutationId } }`,
		map[string]any{"review": review}, &struct{}{})
}

// ReviewRequests: repo#number's review requests (those not reviewed yet),
// user:<login>, team:<slug>: github_review_requests
func (c *Client) ReviewRequests(ctx context.Context, repo string, number int) ([]string, error) {
	var a struct {
		Users []struct{ Login string }
		Teams []struct{ Slug string }
	}
	if err := c.REST(ctx, http.MethodGet, fmt.Sprintf("repos/%s/pulls/%d/requested_reviewers", repo, number), nil, &a); err != nil {
		return nil, err
	}
	var out []string
	for _, u := range a.Users {
		out = append(out, "user:"+u.Login)
	}
	for _, t := range a.Teams {
		out = append(out, "team:"+t.Slug)
	}
	return out, nil
}

// RequestReviews: repo#number's review requests changed: those added,
// those removed (user:<login>, team:<slug>): github_request_reviews
func (c *Client) RequestReviews(ctx context.Context, repo string, number int, added, removed []string) error {
	for _, change := range []struct {
		method string
		ids    []string
	}{{http.MethodPost, added}, {http.MethodDelete, removed}} {
		if len(change.ids) == 0 {
			continue
		}
		body := map[string][]string{}
		for _, id := range change.ids {
			if login, ok := strings.CutPrefix(id, "user:"); ok {
				body["reviewers"] = append(body["reviewers"], login)
			} else if slug, ok := strings.CutPrefix(id, "team:"); ok {
				body["team_reviewers"] = append(body["team_reviewers"], slug)
			}
		}
		if err := c.REST(ctx, change.method, fmt.Sprintf("repos/%s/pulls/%d/requested_reviewers", repo, number), body, nil); err != nil {
			return err
		}
	}
	return nil
}

// JobLog: a GitHub Actions job's log (its steps' output, each line after
// a timestamp): github_job_log
func (c *Client) JobLog(ctx context.Context, repo, job string) (string, error) {
	return c.Text(ctx, fmt.Sprintf("repos/%s/actions/jobs/%s/logs", repo, job))
}

// Open comments (as the trackers' CommentsQuery, see OpenComments): a pull
// request's reviews' bodies and conversation comments, the last 50 of each

const openCommentsQuery = `reviews(last: 50) { nodes { id author { __typename login } state body isMinimized viewerDidAuthor createdAt } }
conversation: comments(last: 50) { nodes { id author { __typename login } body isMinimized viewerDidAuthor createdAt } }`

const threadsQuery = `reviewThreads(first: 100) { nodes { isResolved comments(first: 1) { nodes { state author { login } } }
  latest: comments(last: 1) { nodes { id } } } }`

type openComments struct {
	Reviews, Conversation struct{ Nodes []said }
}

// saidNodes: the comments said to me (see OpenComments): no dismissed or pending review, none empty, heard,
// none mine; oldest first. open: those not acknowledged too
func (env DetailsEnv) saidNodes(p *openComments, open bool) []said {
	var out []said
	for _, s := range p.Reviews.Nodes {
		if st := deref(s.State); st != "DISMISSED" && st != "PENDING" {
			out = append(out, s)
		}
	}
	out = append(out, p.Conversation.Nodes...)
	out = slices.DeleteFunc(out, func(s said) bool {
		return !notBlank.MatchString(deref(s.Body)) || !env.heard(&s) || s.ViewerDidAuthor || open && env.Acked[deref(s.ID)]
	})
	slices.SortStableFunc(out, func(a, b said) int { return cmpNil(a.CreatedAt, b.CreatedAt) })
	return out
}

var notBlank = regexp.MustCompile(`\S`)

// Excerpt: an open comment, as deck draws it
type Excerpt struct {
	Author string  `json:"author"`
	Bot    bool    `json:"bot"`
	State  *string `json:"state"`
	Body   *string `json:"body"`
	At     *string `json:"at"`
}

// excerpts: repo#number's open comments, oldest first (none when GitHub
// can't tell)
func (c *Client) excerpts(ctx context.Context, env DetailsEnv, repo string, number int) []Excerpt {
	var a struct {
		Repository struct{ PullRequest *openComments }
	}
	if c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { `+openCommentsQuery+` } } }`,
		prVars(repo, number), &a) != nil || a.Repository.PullRequest == nil {
		return nil
	}
	var out []Excerpt
	for _, s := range env.saidNodes(a.Repository.PullRequest, true) {
		who := "ghost"
		if l := login(s.Author); l != nil {
			who = *l
		}
		out = append(out, Excerpt{Author: strings.TrimSuffix(who, "[bot]"), Bot: isBot(s.Author), State: s.State, Body: s.Body, At: s.CreatedAt})
	}
	return out
}

// QueueConcerns: what to check before queueing one of my pull requests, a
// line each (none: go ahead), its open comments each an Excerpt as JSON:
// queue_concerns <CI> <review> <state> <unresolved threads> <open
// comments> <owner/repo> <number> <teams>
func (c *Client) QueueConcerns(ctx context.Context, env DetailsEnv, args []string) []string {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	var out []string
	if arg(0) == "FAILURE" {
		out = append(out, "Its CI fails")
	}
	if say, ok := map[string]string{"CONFLICT": "It conflicts with its base branch", "DRAFT": "It's a draft",
		"CHANGES_REQUESTED": "Changes were requested", "BOT_REVIEWING": "A bot is still reviewing it",
		"BOT_REVIEW_FAILED": "A bot's review failed", "REVIEW_REQUIRED": "It isn't approved yet",
		"NO_REVIEWER": "Only bots review it"}[arg(1)]; ok {
		out = append(out, say)
	}
	if arg(7) == "no" {
		out = append(out, "None of my teams was asked to review it")
	}
	if arg(2) == "UNKNOWN" {
		out = append(out, "GitHub can't tell whether it's mergeable")
	}
	plural := func(n int) string {
		if n > 1 {
			return "s"
		}
		return ""
	}
	if n, err := strconv.Atoi(cmp.Or(arg(3), "0")); err == nil && n > 0 {
		out = append(out, fmt.Sprintf("%d review thread%s unresolved", n, plural(n)))
	}
	if n, err := strconv.Atoi(cmp.Or(arg(4), "0")); err == nil && n > 0 {
		number, _ := strconv.Atoi(arg(6))
		ex := c.excerpts(ctx, env, arg(5), number)
		for _, e := range ex {
			out = append(out, jsonString(e))
		}
		if len(ex) == 0 {
			out = append(out, fmt.Sprintf("%d comment%s not hidden", n, plural(n)))
		}
	}
	return out
}

// Acknowledge: repo#number's open comments and unresolved threads (by
// their latest comment) acknowledged, kept in the acknowledged file: still
// shown, no longer counted. None open, some acknowledged: those
// forgotten. Says acknowledged <comments> <threads>, unacknowledged <n>,
// or nothing: github_acknowledge
func (c *Client) Acknowledge(ctx context.Context, env DetailsEnv, repo string, number int) (string, error) {
	var a struct {
		Repository struct {
			PullRequest *struct {
				openComments
				ReviewThreads struct {
					Nodes []struct {
						IsResolved bool
						Comments   struct{ Nodes []struct{ State *string } }
						Latest     struct{ Nodes []struct{ ID *string } }
					}
				}
			}
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { `+openCommentsQuery+` `+threadsQuery+` } } }`,
		prVars(repo, number), &a); err != nil {
		return "", err
	}
	p := a.Repository.PullRequest
	if p == nil {
		return "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	var ids, threads []string
	for _, s := range env.saidNodes(&p.openComments, true) {
		ids = append(ids, deref(s.ID))
	}
	for _, t := range p.ReviewThreads.Nodes {
		if t.IsResolved || len(t.Comments.Nodes) > 0 && deref(t.Comments.Nodes[0].State) == "PENDING" {
			continue
		}
		if len(t.Latest.Nodes) > 0 && t.Latest.Nodes[0].ID != nil && !env.Acked[*t.Latest.Nodes[0].ID] {
			threads = append(threads, *t.Latest.Nodes[0].ID)
		}
	}
	file := AckedFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	// Under its lock: deck rewrites it too (forgetting those no longer listed)
	lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", err
	}
	pr := fmt.Sprintf("%s#%d\t", repo, number)
	if all := slices.DeleteFunc(append(slices.Clone(ids), threads...), func(id string) bool { return id == "" }); len(all) > 0 {
		f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, id := range all {
			b.WriteString(pr + id + "\n")
		}
		_, err = f.WriteString(b.String())
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return "", err
		}
		count := func(l []string) int {
			return len(slices.DeleteFunc(slices.Clone(l), func(s string) bool { return s == "" }))
		}
		return fmt.Sprintf("acknowledged %d %d", count(ids), count(threads)), nil
	}
	data, _ := os.ReadFile(file)
	var kept int
	var rest strings.Builder
	for _, line := range strings.SplitAfter(string(data), "\n") {
		if strings.Contains(line, pr) {
			kept++
		} else {
			rest.WriteString(line)
		}
	}
	if kept == 0 {
		return "", nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*")
	if err != nil {
		return "", err
	}
	_, err = tmp.WriteString(rest.String())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return fmt.Sprintf("unacknowledged %d", kept), nil
}

// AckedFile: where the comments acknowledged are kept, a line each: <owner/repo>#<number>, a tab, its GraphQL id
func AckedFile() string { return filepath.Join(source.StateHome(), "github", "acknowledged") }
