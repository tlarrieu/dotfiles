package github

import (
	"context"
	"fmt"
)

// Viewed: a pull request's files as I marked them on GitHub (its Viewed
// boxes): its node id (to mark them by), each file's state by its path
// (VIEWED, UNVIEWED; DISMISSED: viewed, changed since)
type Viewed struct {
	ID    string            `json:"id"`
	Files map[string]string `json:"files"`
}

// viewedPages: how many pages of files are read, 100 each, at most
const viewedPages = 30

// PRViewed: repo#number's files, as I marked them: github_viewed
func (c *Client) PRViewed(ctx context.Context, repo string, number int) (Viewed, error) {
	out := Viewed{Files: map[string]string{}}
	vars := prVars(repo, number)
	for range viewedPages {
		var a struct {
			Repository struct {
				PullRequest *struct {
					ID    string
					Files struct {
						Nodes    []struct{ Path, ViewerViewedState string }
						PageInfo struct {
							HasNextPage bool
							EndCursor   string
						}
					}
				}
			}
		}
		if err := c.Query(ctx, `query($owner: String!, $name: String!, $number: Int!, $after: String) {
      repository(owner: $owner, name: $name) { pullRequest(number: $number) {
        id files(first: 100, after: $after) { nodes { path viewerViewedState } pageInfo { hasNextPage endCursor } } } }
    }`, vars, &a); err != nil {
			return out, err
		}
		p := a.Repository.PullRequest
		if p == nil {
			return out, fmt.Errorf("no pull request %s#%d", repo, number)
		}
		out.ID = p.ID
		for _, f := range p.Files.Nodes {
			out.Files[f.Path] = f.ViewerViewedState
		}
		if !p.Files.PageInfo.HasNextPage {
			break
		}
		vars["after"] = p.Files.PageInfo.EndCursor
	}
	return out, nil
}

// MarkViewed: a pull request's file (pr: its node id) marked viewed on
// GitHub, or no more (on: false): github_mark_viewed
func (c *Client) MarkViewed(ctx context.Context, pr, path string, on bool) error {
	mutation := "markFileAsViewed"
	if !on {
		mutation = "unmarkFileAsViewed"
	}
	return c.Query(ctx, `mutation($pr: ID!, $path: String!) { `+mutation+`(input: {pullRequestId: $pr, path: $path}) { clientMutationId } }`,
		map[string]any{"pr": pr, "path": path}, &struct{}{})
}
