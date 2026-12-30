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

	"deck/clean"
	"deck/files"
	"deck/jq"
	"deck/source"
)

func (c *Client) PRDiff(ctx context.Context, repo string, number int) (string, error) {
	return text(c.diff.RequestWithContext(ctx, http.MethodGet, fmt.Sprintf("repos/%s/pulls/%d", repo, number), nil))
}

// PRHeadOid: fetched before the diff: pushed to between, the commit's the
// older, and a draft on the diff is refused
func (c *Client) PRHeadOid(ctx context.Context, repo string, number int) (string, error) {
	var a struct {
		Repository struct{ PullRequest *struct{ HeadRefOid string } }
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { headRefOid } } }`,
		prVars(repo, number), &a); err != nil {
		return "", err
	}
	if a.Repository.PullRequest == nil {
		return "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	return a.Repository.PullRequest.HeadRefOid, nil
}

// PRHead: for a link to it, peeked at
func (c *Client) PRHead(ctx context.Context, repo string, number int) (map[string]any, error) {
	var a struct {
		Repository struct {
			PullRequest *struct {
				Title, State, URL    string
				IsDraft              bool
				ViewerDidAuthor      bool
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
        title state url isDraft viewerDidAuthor additions deletions
        author { __typename login ... on User { id name } ... on Bot { id } } } }
    }`, prVars(repo, number), &a); err != nil {
		return nil, err
	}
	pr := a.Repository.PullRequest
	if pr == nil {
		return nil, fmt.Errorf("no pull request %s#%d", repo, number)
	}
	head := map[string]any{"title": pr.Title, "state": pr.State, "url": pr.URL, "isDraft": pr.IsDraft, "mine": pr.ViewerDidAuthor,
		"additions": pr.Additions, "deletions": pr.Deletions, "author": map[string]any{}}
	if a := pr.Author; a != nil { // as gh has it: a bot's, app/<login>, no id
		author := map[string]any{"login": "app/" + a.Login, "is_bot": true}
		if a.Typename != "Bot" {
			author = map[string]any{"id": a.ID, "login": a.Login, "name": Deref(a.Name), "is_bot": false}
		}
		head["author"] = author
	}
	return head, nil
}

func prVars(repo string, number int) map[string]any {
	owner, name, _ := strings.Cut(repo, "/")
	return map[string]any{"owner": owner, "name": name, "number": number}
}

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

// ToggleQueue: GitHub's "Merge when ready"; in: queued already, to remove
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

// EditPR: title "", or body as was: left alone. Refused when its description
// is no longer was: someone's edit would be lost
func (c *Client) EditPR(ctx context.Context, repo string, number int, title, body, was string) error {
	var a struct {
		Repository struct {
			PullRequest *struct{ ID, Body string }
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { id body } } }`, prVars(repo, number), &a); err != nil {
		return err
	}
	pr := a.Repository.PullRequest
	if pr == nil {
		return fmt.Errorf("no pull request %s#%d", repo, number)
	}
	decl, set, vars := "", "", map[string]any{"id": pr.ID}
	if title = strings.TrimSpace(title); title != "" {
		decl, set, vars["title"] = ", $title: String!", ", title: $title", title
	}
	if !sameText(body, was) {
		if !sameText(pr.Body, was) {
			return errors.New("its description changed since")
		}
		decl, set, vars["body"] = decl+", $body: String!", set+", body: $body", body
	}
	if set == "" {
		return nil
	}
	return c.Query(ctx, `mutation($id: ID!`+decl+`) {
      updatePullRequest(input: {pullRequestId: $id`+set+`}) { clientMutationId } }`, vars, &struct{}{})
}

// sameText: as deck has them: cleaned (GitHub's page writes CRLFs), trimmed
func sameText(a, b string) bool {
	return strings.TrimSpace(clean.String(a)) == strings.TrimSpace(clean.String(b))
}

func short(oid string) string { return oid[:min(7, len(oid))] }

func (c *Client) Comment(ctx context.Context, repo string, number int, body string) (string, error) {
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

func (c *Client) Resolve(ctx context.Context, id string, resolved bool) error {
	op := "resolveReviewThread"
	if !resolved {
		op = "unresolveReviewThread"
	}
	return c.Query(ctx, `mutation($id: ID!) { `+op+`(input: {threadId: $id}) { thread { isResolved } } }`, map[string]any{"id": id}, &struct{}{})
}

// Hidings: the reasons a comment is hidden for, in the picker's order.
var Hidings = []string{"OUTDATED", "RESOLVED", "DUPLICATE", "OFF_TOPIC", "SPAM", "ABUSE", "LOW_QUALITY"}

// Hide: reason: one of Hidings; "": shown again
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

func (c *Client) nodeKind(ctx context.Context, id string) (string, error) {
	var a struct {
		Node *struct {
			Typename string `json:"__typename"`
		}
	}
	if err := c.Query(ctx, `query($id: ID!) { node(id: $id) { __typename } }`, map[string]any{"id": id}, &a); err != nil {
		return "", err
	}
	if a.Node == nil {
		return "", nil
	}
	return a.Node.Typename, nil
}

func (c *Client) EditComment(ctx context.Context, id, body string) error {
	kind, err := c.nodeKind(ctx, id)
	if err != nil {
		return err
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

// DeleteComment: a review's summary can't be: GitHub keeps the review
func (c *Client) DeleteComment(ctx context.Context, id string) error {
	kind, err := c.nodeKind(ctx, id)
	if err != nil {
		return err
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

func (c *Client) pendingReview(ctx context.Context, repo string, number int) (pr, review, head string, err error) {
	var a struct {
		Viewer     struct{ Login string }
		Repository struct {
			PullRequest *struct {
				ID, HeadRefOid string
				Reviews        struct {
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
        id headRefOid reviews(states: PENDING, first: 10) { nodes { id author { login } } } } }
    }`, prVars(repo, number), &a); err != nil {
		return "", "", "", err
	}
	p := a.Repository.PullRequest
	if p == nil {
		return "", "", "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	for _, r := range p.Reviews.Nodes {
		if r.Author != nil && r.Author.Login == a.Viewer.Login {
			return p.ID, r.ID, p.HeadRefOid, nil
		}
	}
	return p.ID, "", p.HeadRefOid, nil
}

// SubmitReview: event: APPROVE, REQUEST_CHANGES or COMMENT. My pending
// review's drafts go with it; none pending: a review of its own. read: the
// commit I read ("": not known): a verdict is refused once pushed to since, a
// comment never
func (c *Client) SubmitReview(ctx context.Context, repo string, number int, event, body, read string) (string, error) {
	pr, review, head, err := c.pendingReview(ctx, repo, number)
	if err != nil {
		return "", err
	}
	if event == "COMMENT" {
		read = ""
	}
	if read != "" && head != read {
		return "", fmt.Errorf("Pushed to since (now on %s, you read %s): read what's new, then v again", short(head), short(read))
	}
	var a struct {
		SubmitPullRequestReview, AddPullRequestReview struct{ PullRequestReview struct{ URL string } }
	}
	if review != "" {
		err = c.Query(ctx, `mutation($review: ID!, $event: PullRequestReviewEvent!, $body: String) {
        submitPullRequestReview(input: {pullRequestReviewId: $review, event: $event, body: $body}) { pullRequestReview { url } } }`,
			map[string]any{"review": review, "event": event, "body": body}, &a)
	} else {
		decl, on, vars := "", "", map[string]any{"pr": pr, "event": event, "body": body}
		if read != "" { // pushed to between the check and this: not on what I haven't read
			decl, on, vars["commit"] = ", $commit: GitObjectID!", ", commitOID: $commit", read
		}
		err = c.Query(ctx, `mutation($pr: ID!, $event: PullRequestReviewEvent!, $body: String`+decl+`) {
        addPullRequestReview(input: {pullRequestId: $pr, event: $event, body: $body`+on+`}) { pullRequestReview { url } } }`, vars, &a)
	}
	url := cmp.Or(a.SubmitPullRequestReview.PullRequestReview.URL, a.AddPullRequestReview.PullRequestReview.URL)
	if err == nil && url == "" {
		err = errors.New("GitHub took no review")
	}
	return url, err
}

func (c *Client) DiscardReview(ctx context.Context, repo string, number int) error {
	_, review, _, err := c.pendingReview(ctx, repo, number)
	if err != nil {
		return err
	}
	if review == "" {
		return errors.New("no pending review of mine there")
	}
	return c.deleteReview(ctx, review)
}

// ReviewRequests: those not reviewed yet, user:<login>, team:<slug>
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

// RequestReviews: user:<login>, team:<slug>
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

// JobLog: each line after a timestamp
func (c *Client) JobLog(ctx context.Context, repo, job string) (string, error) {
	return c.Text(ctx, fmt.Sprintf("repos/%s/actions/jobs/%s/logs", repo, job))
}

// Open comments: a pull request's reviews' bodies and conversation comments,
// the last 50 of each.

const CommentsQuery = `reviews(last: 50) { nodes { id author { __typename login } state body isMinimized viewerDidAuthor createdAt submittedAt } }
conversation: comments(last: 50) { nodes { id author { __typename login } body isMinimized viewerDidAuthor createdAt } }`

const threadsQuery = `reviewThreads(first: 100) { nodes { isResolved comments(first: 1) { nodes { state author { login } } }
  latest: comments(last: 1) { nodes { id viewerDidAuthor createdAt pullRequestReview { submittedAt } } } } }`

type openThreads struct {
	ReviewThreads struct {
		Nodes []openThread
	}
}

type openThread struct {
	IsResolved bool
	Comments   struct {
		Nodes []struct {
			State  *string
			Author *struct{ Login *string }
		}
	}
	Latest struct {
		Nodes []struct {
			ID                *string
			ViewerDidAuthor   bool
			CreatedAt         *string
			PullRequestReview *struct{ SubmittedAt *string }
		}
	}
}

// unresolved: my pending review's left out
func (o *openThreads) unresolved() []openThread {
	var out []openThread
	for _, t := range o.ReviewThreads.Nodes {
		if !t.IsResolved && (len(t.Comments.Nodes) == 0 || Deref(t.Comments.Nodes[0].State) != "PENDING") {
			out = append(out, t)
		}
	}
	return out
}

type openComments struct {
	Reviews, Conversation struct{ Nodes []said }
}

// saidNodes: the comments said to me, not acknowledged, oldest first
func (env DetailsEnv) saidNodes(p *openComments) []said {
	var out []said
	for _, s := range p.Reviews.Nodes {
		if st := Deref(s.State); st != "DISMISSED" && st != "PENDING" {
			out = append(out, s)
		}
	}
	out = append(out, p.Conversation.Nodes...)
	out = slices.DeleteFunc(out, func(s said) bool {
		return !notBlank.MatchString(Deref(s.Body)) || !env.heard(&s) || s.ViewerDidAuthor || env.Acked[Deref(s.ID)]
	})
	slices.SortStableFunc(out, func(a, b said) int { return cmpNil(a.CreatedAt, b.CreatedAt) })
	return out
}

var notBlank = regexp.MustCompile(`\S`)

type Excerpt struct {
	Author string  `json:"author"`
	Bot    bool    `json:"bot"`
	State  *string `json:"state"`
	Body   *string `json:"body"`
	At     *string `json:"at"`
}

func (c *Client) excerpts(ctx context.Context, env DetailsEnv, repo string, number int) []Excerpt {
	var a struct {
		Repository struct{ PullRequest *openComments }
	}
	if c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { `+CommentsQuery+` } } }`,
		prVars(repo, number), &a) != nil || a.Repository.PullRequest == nil {
		return nil
	}
	var out []Excerpt
	for _, s := range env.saidNodes(a.Repository.PullRequest) {
		who := "ghost"
		if l := login(s.Author); l != nil {
			who = *l
		}
		out = append(out, Excerpt{Author: strings.TrimSuffix(who, "[bot]"), Bot: isBot(s.Author), State: s.State, Body: s.Body, At: s.CreatedAt})
	}
	return out
}

// QueueConcerns: args: <CI> <review> <state> <unresolved threads> <open
// comments> <owner/repo> <number> <teams>. A line each (none: go ahead),
// then its open comments, each as JSON, an Excerpt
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
			out = append(out, jq.Lit(e))
		}
		if len(ex) == 0 {
			out = append(out, fmt.Sprintf("%d comment%s not hidden", n, plural(n)))
		}
	}
	return out
}

// Acknowledge: its open comments and unresolved threads (by their latest
// comment) still shown, no longer counted. None open, some acknowledged:
// those forgotten. Says acknowledged <comments> <threads>, unacknowledged
// <n>, or nothing. until (unix; 0: none): those said by then alone, none
// forgotten
func (c *Client) Acknowledge(ctx context.Context, env DetailsEnv, repo string, number int, until int64) (string, error) {
	var a struct {
		Repository struct {
			PullRequest *struct {
				openComments
				openThreads
			}
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) { `+CommentsQuery+` `+threadsQuery+` } } }`,
		prVars(repo, number), &a); err != nil {
		return "", err
	}
	p := a.Repository.PullRequest
	if p == nil {
		return "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	late := func(at ...*string) bool {
		for _, a := range at { // the first told
			if t, ok := parseAt(a); ok {
				return until != 0 && t.Unix() > until
			}
		}
		return false
	}
	var ids, threads []string
	for _, s := range env.saidNodes(&p.openComments) {
		if id := Deref(s.ID); id != "" && !late(s.SubmittedAt, s.CreatedAt) {
			ids = append(ids, id)
		}
	}
	for _, t := range p.unresolved() {
		if len(t.Latest.Nodes) > 0 {
			last := t.Latest.Nodes[0]
			var sent *string // dated as drafted, else
			if r := last.PullRequestReview; r != nil {
				sent = r.SubmittedAt
			}
			if id := Deref(last.ID); id != "" && !env.Acked[id] && (last.ViewerDidAuthor || !late(sent, last.CreatedAt)) {
				threads = append(threads, id)
			}
		}
	}
	if until != 0 && len(ids)+len(threads) == 0 {
		return "", nil
	}
	file := AckedFile()
	var said string
	err := files.Locked(file+".lock", func() (err error) {
		said, err = toggleAcked(file, fmt.Sprintf("%s#%d\t", repo, number), ids, threads)
		return err
	})
	return said, err
}

// Unacknowledge: those acknowledged forgotten, GitHub not asked: says
// unacknowledged <n>, or nothing
func Unacknowledge(repo string, number int) (said string, err error) {
	file := AckedFile()
	err = files.Locked(file+".lock", func() (err error) {
		said, err = toggleAcked(file, fmt.Sprintf("%s#%d\t", repo, number), nil, nil)
		return err
	})
	return said, err
}

// ackedKept: the latest ones, a pull request listed or not
const ackedKept = 2000

func toggleAcked(file, pr string, ids, threads []string) (string, error) {
	if all := slices.Concat(ids, threads); len(all) > 0 {
		old, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		lines := slices.DeleteFunc(strings.Split(string(old), "\n"), func(l string) bool { return l == "" })
		for _, id := range all {
			lines = append(lines, pr+id)
		}
		lines = lines[max(len(lines)-ackedKept, 0):]
		if err := files.Write(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			return "", err
		}
		return fmt.Sprintf("acknowledged %d %d", len(ids), len(threads)), nil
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
	if err := files.Write(file, []byte(rest.String()), 0o600); err != nil {
		return "", err
	}
	return fmt.Sprintf("unacknowledged %d", kept), nil
}

// AckedFile: where the comments acknowledged are kept, a line each: <owner/repo>#<number>, a tab, its GraphQL id
func AckedFile() string { return filepath.Join(source.StateHome(), "github", "acknowledged") }
