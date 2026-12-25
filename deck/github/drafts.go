package github

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// My pending review, its drafts: for line mode, comment mode (see
// deck/lines.go, deck/talk.go)

// Draft: a thread I started in my pending review (id and body: its
// comment's; start nil on a single line; side LEFT on the old code, RIGHT
// on the new; file: on the whole file, line nil then)
type Draft struct {
	ID    string  `json:"id"`
	Body  string  `json:"body"`
	Path  string  `json:"path"`
	Line  *int    `json:"line"`
	Start *int    `json:"start"`
	Side  *string `json:"side"`
	File  bool    `json:"file"`
}

// Pending: repo#number's node id and head commit; my pending review's node
// id and the commit it's on (nil: none started), how many comments it
// holds (threads it starts, replies to others'), its drafts
type Pending struct {
	PR     string  `json:"pr"`
	Head   string  `json:"head"`
	Review *string `json:"review"`
	Commit *string `json:"commit"`
	Count  int     `json:"count"`
	Drafts []Draft `json:"drafts"`
}

// PendingReview: my pending review on repo#number (only I see it, until
// I submit it): github_pending_review
func (c *Client) PendingReview(ctx context.Context, repo string, number int) (*Pending, error) {
	var a struct {
		Viewer     struct{ Login string }
		Repository struct {
			PullRequest *struct {
				ID, HeadRefOid string
				Reviews        struct {
					Nodes []struct {
						ID       string
						Author   *struct{ Login string }
						Commit   *struct{ OID string }
						Comments struct{ TotalCount int }
					}
				}
				ReviewThreads struct {
					Nodes []struct {
						Path, SubjectType string
						Line, StartLine   *int
						DiffSide          *string
						Comments          struct {
							Nodes []struct {
								ID, Body, State   string
								PullRequestReview *struct{ ID string }
							}
						}
					}
				}
			}
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      viewer { login }
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        id headRefOid
        reviews(states: PENDING, first: 10) { nodes { id author { login } commit { oid } comments { totalCount } } }
        reviewThreads(first: 100) { nodes { path line startLine diffSide subjectType
          comments(first: 1) { nodes { id body state pullRequestReview { id } } } } }
      } }
    }`, prVars(repo, number), &a); err != nil {
		return nil, err
	}
	pr := a.Repository.PullRequest
	if pr == nil {
		return nil, fmt.Errorf("no pull request %s#%d", repo, number)
	}
	p := &Pending{PR: pr.ID, Head: pr.HeadRefOid, Drafts: []Draft{}}
	for _, r := range pr.Reviews.Nodes {
		if r.Author != nil && r.Author.Login == a.Viewer.Login {
			p.Review, p.Count = &r.ID, r.Comments.TotalCount
			if r.Commit != nil {
				p.Commit = &r.Commit.OID
			}
			break
		}
	}
	for _, t := range pr.ReviewThreads.Nodes {
		if t.SubjectType != "FILE" && t.Line == nil || len(t.Comments.Nodes) == 0 {
			continue
		}
		first := t.Comments.Nodes[0]
		if first.State != "PENDING" || first.PullRequestReview == nil || p.Review == nil || first.PullRequestReview.ID != *p.Review {
			continue
		}
		p.Drafts = append(p.Drafts, Draft{ID: first.ID, Body: first.Body, Path: t.Path, Line: t.Line, Start: t.StartLine,
			Side: t.DiffSide, File: t.SubjectType == "FILE"})
	}
	return p, nil
}

// startReview: my pending review started on pull request pr (its node id),
// on commit ("": its head): its id
func (c *Client) startReview(ctx context.Context, pr, commit string) (string, error) {
	decl, on, vars := "", "", map[string]any{"pr": pr}
	if commit != "" {
		decl, on, vars["commit"] = ", $commit: GitObjectID!", ", commitOID: $commit", commit
	}
	var a struct {
		AddPullRequestReview struct{ PullRequestReview struct{ ID string } }
	}
	err := c.Query(ctx, `mutation($pr: ID!`+decl+`) {
        addPullRequestReview(input: {pullRequestId: $pr`+on+`}) { pullRequestReview { id } } }`, vars, &a)
	return a.AddPullRequestReview.PullRequestReview.ID, err
}

// discardReview: a review started for a comment GitHub then refused ("":
// none was)
func (c *Client) discardReview(ctx context.Context, id string) {
	if id != "" {
		_ = c.deleteReview(ctx, id)
	}
}

func (c *Client) deleteReview(ctx context.Context, id string) error {
	return c.Query(ctx, `mutation($review: ID!) { deletePullRequestReview(input: {pullRequestReviewId: $review}) { clientMutationId } }`,
		map[string]any{"review": id}, &struct{}{})
}

// DraftComment: a comment on repo#number's code, in my pending review
// (started on commit when there's none yet), not posted until I submit
// it: on path's lines start to line (start "": line alone), on its old
// code (side LEFT) or its new (RIGHT), a range across both told
// "<start's side>:<line's side>" (LEFT:RIGHT, say); line "": on the whole file. Refused
// when commit, the diff it was written on, isn't the pull request's head
// (pushed since) or my pending review's (one started on an older one). The
// new comment's id: github_draft_comment
func (c *Client) DraftComment(ctx context.Context, repo string, number int, commit, path, side, start, line, body string) (string, error) {
	p, err := c.PendingReview(ctx, repo, number)
	if err != nil {
		return "", err
	}
	short := func(s string) string { return s[:min(7, len(s))] }
	if p.Head != commit {
		return "", fmt.Errorf("Pushed to since (now on %s, the diff is of %s): reopen it to comment", short(p.Head), short(commit))
	}
	review, created := "", ""
	if p.Review != nil {
		review = *p.Review
		if p.Commit == nil || *p.Commit != commit {
			on := ""
			if p.Commit != nil {
				on = *p.Commit
			}
			return "", fmt.Errorf("My pending review is on an older commit (%s): submit it, or discard it, first", short(on))
		}
	} else {
		if review, err = c.startReview(ctx, p.PR, commit); err != nil {
			return "", err
		}
		created = review
	}
	// GitHub answers no thread, no error, for lines out of the diff. A
	// thread failing, the review started for it is discarded
	vars := map[string]any{"review": review, "path": path, "body": body, "subject": "FILE",
		"line": nil, "side": nil, "start": nil, "start_side": nil}
	startSide, side, _ := strings.Cut(side, ":")
	if side == "" {
		side = startSide
	}
	if line != "" {
		n, err := strconv.Atoi(line)
		if err != nil {
			return "", errors.New("not a line: " + line)
		}
		vars["subject"], vars["line"], vars["side"] = "LINE", n, side
		if start != "" {
			s, err := strconv.Atoi(start)
			if err != nil {
				return "", errors.New("not a line: " + start)
			}
			vars["start"], vars["start_side"] = s, startSide
		}
	}
	var a struct {
		AddPullRequestReviewThread struct {
			Thread *struct {
				Comments struct{ Nodes []struct{ ID string } }
			}
		}
	}
	err = c.Query(ctx, `mutation($review: ID!, $path: String!, $subject: PullRequestReviewThreadSubjectType!, $line: Int, $side: DiffSide,
               $start: Int, $start_side: DiffSide, $body: String!) {
        addPullRequestReviewThread(input: {pullRequestReviewId: $review, path: $path, body: $body, subjectType: $subject,
          line: $line, side: $side, startLine: $start, startSide: $start_side}) {
          thread { comments(first: 1) { nodes { id } } } } }`, vars, &a)
	thread := ""
	if t := a.AddPullRequestReviewThread.Thread; t != nil && len(t.Comments.Nodes) > 0 {
		thread = t.Comments.Nodes[0].ID
	}
	if err != nil || thread == "" {
		c.discardReview(ctx, created)
		if err != nil {
			return "", err
		}
		return "", errors.New("GitHub took no comment there: lines in the diff alone, or near its changes")
	}
	return thread, nil
}

// EditDraft: a comment of my pending review written anew (body "":
// deleted). Refused once it's no longer a draft: github_edit_draft
func (c *Client) EditDraft(ctx context.Context, id, body string) error {
	var a struct{ Node *struct{ State string } }
	if err := c.Query(ctx, `query($id: ID!) { node(id: $id) { ... on PullRequestReviewComment { state } } }`,
		map[string]any{"id": id}, &a); err != nil {
		return err
	}
	if a.Node == nil || a.Node.State != "PENDING" {
		return errors.New("No longer a draft (my review submitted since): left as it is")
	}
	if body == "" {
		return c.Query(ctx, `mutation($id: ID!) { deletePullRequestReviewComment(input: {id: $id}) { clientMutationId } }`,
			map[string]any{"id": id}, &struct{}{})
	}
	return c.Query(ctx, `mutation($id: ID!, $body: String!) {
      updatePullRequestReviewComment(input: {pullRequestReviewCommentId: $id, body: $body}) { pullRequestReviewComment { id } } }`,
		map[string]any{"id": id, "body": body}, &struct{}{})
}

// DraftReply: a reply in repo#number's review thread thread (its node
// id), in my pending review (started when there's none yet, on the head),
// not posted until I submit it. The reply's id: github_draft_reply
func (c *Client) DraftReply(ctx context.Context, repo string, number int, thread, body string) (string, error) {
	pr, review, err := c.pendingReview(ctx, repo, number)
	if err != nil {
		return "", err
	}
	created := ""
	if review == "" {
		if review, err = c.startReview(ctx, pr, ""); err != nil {
			return "", err
		}
		created = review
	}
	var a struct {
		AddPullRequestReviewThreadReply struct{ Comment *struct{ ID string } }
	}
	err = c.Query(ctx, `mutation($review: ID!, $thread: ID!, $body: String!) {
      addPullRequestReviewThreadReply(input: {pullRequestReviewId: $review, pullRequestReviewThreadId: $thread, body: $body}) {
        comment { id } } }`, map[string]any{"review": review, "thread": thread, "body": body}, &a)
	id := ""
	if c := a.AddPullRequestReviewThreadReply.Comment; c != nil {
		id = c.ID
	}
	if err != nil || id == "" {
		c.discardReview(ctx, created)
		if err != nil {
			return "", err
		}
		return "", errors.New("GitHub took no reply in that thread")
	}
	return id, nil
}
