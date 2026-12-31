package github

import (
	"context"
	"fmt"
)

// LastReviewed: the commit my last review of a pull request was on, submitted
// from anywhere; "": none. Not a mere answer in a thread: a review too for
// GitHub, on the last commit, read or not.
func (c *Client) LastReviewed(ctx context.Context, repo string, number int) (string, error) {
	var a struct {
		Repository struct {
			PullRequest *struct {
				Reviews struct {
					Nodes []struct {
						ViewerDidAuthor bool
						State, Body     string
						Commit          *struct{ OID string }
						Comments        struct {
							Nodes []struct{ ReplyTo *struct{ ID string } }
						}
					}
				}
			}
		}
	}
	if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        reviews(last: 100) { nodes { viewerDidAuthor state body commit { oid } comments(first: 20) { nodes { replyTo { id } } } } } } }
    }`, prVars(repo, number), &a); err != nil {
		return "", err
	}
	pr := a.Repository.PullRequest
	if pr == nil {
		return "", fmt.Errorf("no pull request %s#%d", repo, number)
	}
	last := ""
	for _, r := range pr.Reviews.Nodes { // oldest first
		if !r.ViewerDidAuthor || r.State == "PENDING" || r.Commit == nil {
			continue
		}
		answers := r.State == "COMMENTED" && r.Body == "" && len(r.Comments.Nodes) > 0
		for _, said := range r.Comments.Nodes {
			answers = answers && said.ReplyTo != nil
		}
		if !answers {
			last = r.Commit.OID
		}
	}
	return last, nil
}
