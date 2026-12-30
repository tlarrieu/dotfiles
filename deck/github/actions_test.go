package github

import (
	"context"
	"deck/jq"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// sent: a request the fake GitHub took, by op (GraphQL: a name its query
// contains; REST: method and path), with its variables.
type sent struct {
	Op   string
	Vars map[string]any
}

// recorder: a fake GitHub answering by op, keeping the calls.
func recorder(t *testing.T, answers map[string]string) (*Client, *[]sent) {
	t.Helper()
	var calls []sent
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" {
			body, _ := io.ReadAll(r.Body)
			var vars map[string]any
			_ = json.Unmarshal(body, &vars)
			op := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/")
			calls = append(calls, sent{op, vars})
			fmt.Fprint(w, answers[op])
			return
		}
		var q struct {
			Query     string
			Variables map[string]any
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		var op string
		for _, name := range []string{"dequeuePullRequest", "enqueuePullRequest", "convertPullRequestToDraft", "markPullRequestReadyForReview",
			"addPullRequestReviewThreadReply", "addPullRequestReviewThread(", "addComment", "updateIssueComment", "updatePullRequestReviewComment", "updatePullRequestReview",
			"submitPullRequestReview", "addPullRequestReview", "deletePullRequestReviewComment", "deletePullRequestReview",
			"PullRequestReviewComment { state }", "node(id", "reviews(states: PENDING", "id isDraft state", "id body",
			"reopenPullRequest", "closePullRequest", "unresolveReviewThread", "resolveReviewThread", "unminimizeComment", "minimizeComment", "addReaction", "removeReaction", "updatePullRequest("} {
			if strings.Contains(q.Query, name) {
				op = name
				break
			}
		}
		calls = append(calls, sent{op, q.Variables})
		fmt.Fprintf(w, `{"data": %s}`, answers[op])
	})
	return c, &calls
}

func ops(calls []sent) []string {
	var out []string
	for _, c := range calls {
		out = append(out, c.Op)
	}
	return out
}

const openPR = `{"repository": {"pullRequest": {"id": "PR1", "isDraft": false, "state": "OPEN"}}}`

func TestToggleQueue(t *testing.T) {
	ctx := context.Background()
	c, calls := recorder(t, map[string]string{"id isDraft state": openPR,
		"enqueuePullRequest": `{"enqueuePullRequest": {"mergeQueueEntry": {"position": 3, "state": "AWAITING_CHECKS"}}}`,
		"dequeuePullRequest": `{"dequeuePullRequest": {}}`})
	if out, err := c.ToggleQueue(ctx, "o/r", 7, false); err != nil || out != "In the merge queue, position 3 (awaiting checks)" {
		t.Errorf("%q %v", out, err)
	}
	if out, err := c.ToggleQueue(ctx, "o/r", 7, true); err != nil || out != "" {
		t.Errorf("%q %v", out, err)
	}
	want := []sent{{"id isDraft state", map[string]any{"owner": "o", "name": "r", "number": float64(7)}},
		{"enqueuePullRequest", map[string]any{"id": "PR1"}},
		{"id isDraft state", map[string]any{"owner": "o", "name": "r", "number": float64(7)}},
		{"dequeuePullRequest", map[string]any{"id": "PR1"}}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("%v", *calls)
	}
}

// Ready: one already ready is left as it is; a closed one is refused.
func TestReady(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		pr   string
		undo bool
		ops  []string
		err  string
	}{
		{`{"repository": {"pullRequest": {"id": "PR1", "isDraft": true, "state": "OPEN"}}}`, false,
			[]string{"id isDraft state", "markPullRequestReadyForReview"}, ""},
		{openPR, false, []string{"id isDraft state"}, ""},
		{openPR, true, []string{"id isDraft state", "convertPullRequestToDraft"}, ""},
		{`{"repository": {"pullRequest": {"id": "PR1", "isDraft": true, "state": "OPEN"}}}`, true, []string{"id isDraft state"}, ""},
		{`{"repository": {"pullRequest": {"id": "PR1", "isDraft": true, "state": "MERGED"}}}`, false, []string{"id isDraft state"}, "is closed"},
		{`{"repository": {"pullRequest": null}}`, false, []string{"id isDraft state"}, "no pull request o/r#7"},
	} {
		cl, calls := recorder(t, map[string]string{"id isDraft state": c.pr, "markPullRequestReadyForReview": `{}`, "convertPullRequestToDraft": `{}`})
		err := cl.Ready(ctx, "o/r", 7, c.undo)
		if fmt.Sprint(err) != "<nil>" && (c.err == "" || !strings.Contains(err.Error(), c.err)) || err == nil && c.err != "" {
			t.Errorf("%s undo %v: %v", c.pr, c.undo, err)
		}
		if !reflect.DeepEqual(ops(*calls), c.ops) {
			t.Errorf("%s undo %v: %v", c.pr, c.undo, ops(*calls))
		}
	}
}

// An open one is closed, a closed one reopened; one already so is left as it
// is, a merged one told so.
func TestClose(t *testing.T) {
	ctx := context.Background()
	closed := `{"repository": {"pullRequest": {"id": "PR1", "isDraft": false, "state": "CLOSED"}}}`
	for _, c := range []struct {
		pr     string
		reopen bool
		ops    []string
		err    string
	}{
		{openPR, false, []string{"id isDraft state", "closePullRequest"}, ""},
		{closed, false, []string{"id isDraft state"}, ""},
		{closed, true, []string{"id isDraft state", "reopenPullRequest"}, ""},
		{openPR, true, []string{"id isDraft state"}, ""},
		{`{"repository": {"pullRequest": {"id": "PR1", "isDraft": false, "state": "MERGED"}}}`, false, []string{"id isDraft state"}, "merged already"},
	} {
		cl, calls := recorder(t, map[string]string{"id isDraft state": c.pr, "closePullRequest": `{}`, "reopenPullRequest": `{}`})
		err := cl.Close(ctx, "o/r", 7, c.reopen)
		if fmt.Sprint(err) != "<nil>" && (c.err == "" || !strings.Contains(err.Error(), c.err)) || err == nil && c.err != "" {
			t.Errorf("%s reopen %v: %v", c.pr, c.reopen, err)
		}
		if !reflect.DeepEqual(ops(*calls), c.ops) {
			t.Errorf("%s reopen %v: %v", c.pr, c.reopen, ops(*calls))
		}
	}
}

func TestComment(t *testing.T) {
	ctx := context.Background()
	c, calls := recorder(t, map[string]string{"id isDraft state": openPR,
		"addComment": `{"addComment": {"commentEdge": {"node": {"url": "https://github.com/o/r/pull/7#issuecomment-1"}}}}`})
	if out, err := c.Comment(ctx, "o/r", 7, "Merging it"); err != nil || out != "https://github.com/o/r/pull/7#issuecomment-1" {
		t.Errorf("%q %v", out, err)
	}
	want := []sent{{"id isDraft state", map[string]any{"owner": "o", "name": "r", "number": float64(7)}},
		{"addComment", map[string]any{"id": "PR1", "body": "Merging it"}}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("%v", *calls)
	}
}

func TestEditComment(t *testing.T) {
	for kind, mutation := range map[string]string{"IssueComment": "updateIssueComment",
		"PullRequestReviewComment": "updatePullRequestReviewComment", "PullRequestReview": "updatePullRequestReview", "Commit": ""} {
		c, calls := recorder(t, map[string]string{"node(id": `{"node": {"__typename": "` + kind + `"}}`, mutation: `{}`})
		err := c.EditComment(context.Background(), "N1", "Reworded")
		if mutation == "" {
			if err == nil || err.Error() != "Not a comment I can edit (Commit)" || len(*calls) != 1 {
				t.Errorf("%s: %v %v", kind, err, *calls)
			}
			continue
		}
		want := []sent{{"node(id", map[string]any{"id": "N1"}}, {mutation, map[string]any{"id": "N1", "body": "Reworded"}}}
		if err != nil || !reflect.DeepEqual(*calls, want) {
			t.Errorf("%s: %v %v", kind, err, *calls)
		}
	}
	c, _ := recorder(t, map[string]string{"node(id": `{"node": null}`})
	if err := c.EditComment(context.Background(), "N1", "x"); err == nil || err.Error() != "Not a comment I can edit (not found)" {
		t.Errorf("%v", err)
	}
}

// pending: a pull request, my pending review on it (or someone else's
// alone: none of mine)
func pending(author string) string {
	return `{"viewer": {"login": "me"}, "repository": {"pullRequest": {"id": "PR1", "reviews": {"nodes": [
	  {"id": "R0", "author": {"login": "someone"}}` + map[bool]string{true: `, {"id": "R1", "author": {"login": "` + author + `"}}`}[author != ""] + `]}}}}`
}

func TestSubmitReview(t *testing.T) {
	ctx := context.Background()
	answers := map[string]string{"submitPullRequestReview": `{"submitPullRequestReview": {"pullRequestReview": {"url": "u/submitted"}}}`,
		"addPullRequestReview": `{"addPullRequestReview": {"pullRequestReview": {"url": "u/added"}}}`}
	answers["reviews(states: PENDING"] = pending("me")
	c, calls := recorder(t, answers)
	if out, err := c.SubmitReview(ctx, "o/r", 7, "APPROVE", "Neat", ""); err != nil || out != "u/submitted" ||
		!reflect.DeepEqual((*calls)[1], sent{"submitPullRequestReview", map[string]any{"review": "R1", "event": "APPROVE", "body": "Neat"}}) {
		t.Errorf("%q %v %v", out, err, *calls)
	}
	answers["reviews(states: PENDING"] = pending("")
	c, calls = recorder(t, answers)
	if out, err := c.SubmitReview(ctx, "o/r", 7, "COMMENT", "", ""); err != nil || out != "u/added" ||
		!reflect.DeepEqual((*calls)[1], sent{"addPullRequestReview", map[string]any{"pr": "PR1", "event": "COMMENT", "body": ""}}) {
		t.Errorf("%q %v %v", out, err, *calls)
	}
	answers["addPullRequestReview"] = `{"addPullRequestReview": null}`
	c, _ = recorder(t, answers)
	if _, err := c.SubmitReview(ctx, "o/r", 7, "COMMENT", "", ""); err == nil {
		t.Error("no review taken, no error")
	}
}

func TestDiscardReview(t *testing.T) {
	ctx := context.Background()
	c, calls := recorder(t, map[string]string{"reviews(states: PENDING": pending("me"), "deletePullRequestReview": `{}`})
	if err := c.DiscardReview(ctx, "o/r", 7); err != nil ||
		!reflect.DeepEqual((*calls)[1], sent{"deletePullRequestReview", map[string]any{"review": "R1"}}) {
		t.Errorf("%v %v", err, *calls)
	}
	c, calls = recorder(t, map[string]string{"reviews(states: PENDING": pending("")})
	if err := c.DiscardReview(ctx, "o/r", 7); err == nil || err.Error() != "no pending review of mine there" || len(*calls) != 1 {
		t.Errorf("%v %v", err, *calls)
	}
}

func TestReviewers(t *testing.T) {
	ctx := context.Background()
	path := "repos/o/r/pulls/7/requested_reviewers"
	c, calls := recorder(t, map[string]string{"GET " + path: `{"users": [{"login": "ada"}], "teams": [{"slug": "core"}, {"slug": "web"}]}`,
		"POST " + path: `{}`, "DELETE " + path: `{}`})
	if l, err := c.ReviewRequests(ctx, "o/r", 7); err != nil || !reflect.DeepEqual(l, []string{"user:ada", "team:core", "team:web"}) {
		t.Errorf("%q %v", l, err)
	}
	if err := c.RequestReviews(ctx, "o/r", 7, []string{"user:bea", "team:core"}, []string{"user:ada"}); err != nil {
		t.Error(err)
	}
	if err := c.RequestReviews(ctx, "o/r", 7, nil, []string{"team:web"}); err != nil {
		t.Error(err)
	}
	want := []sent{{"GET " + path, nil},
		{"POST " + path, map[string]any{"reviewers": []any{"bea"}, "team_reviewers": []any{"core"}}},
		{"DELETE " + path, map[string]any{"reviewers": []any{"ada"}}},
		{"DELETE " + path, map[string]any{"team_reviewers": []any{"web"}}}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("%v", *calls)
	}
}

func TestTSV(t *testing.T) {
	if got := jq.TSV("user", `a\b`, "Ada\tL", "line\nbreak"); got != `user	a\\b	Ada\tL	line\nbreak` {
		t.Errorf("%q", got)
	}
}

func TestResolve(t *testing.T) {
	c, calls := recorder(t, map[string]string{"resolveReviewThread": `{}`, "unresolveReviewThread": `{}`})
	if err := c.Resolve(context.Background(), "T1", true); err != nil {
		t.Fatal(err)
	}
	if err := c.Resolve(context.Background(), "T1", false); err != nil {
		t.Fatal(err)
	}
	if got := ops(*calls); !reflect.DeepEqual(got, []string{"resolveReviewThread", "unresolveReviewThread"}) {
		t.Errorf("%v", got)
	}
}

func TestHide(t *testing.T) {
	c, calls := recorder(t, map[string]string{"minimizeComment": `{}`, "unminimizeComment": `{}`})
	if err := c.Hide(context.Background(), "C1", "OUTDATED"); err != nil {
		t.Fatal(err)
	}
	if err := c.Hide(context.Background(), "C1", ""); err != nil {
		t.Fatal(err)
	}
	want := []sent{{"minimizeComment", map[string]any{"id": "C1", "why": "OUTDATED"}}, {"unminimizeComment", map[string]any{"id": "C1"}}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("%v", *calls)
	}
	if err := c.Hide(context.Background(), "C1", "BORING"); err == nil || len(*calls) != 2 {
		t.Errorf("a reason GitHub has not: %v %v", err, *calls)
	}
}

func TestReact(t *testing.T) {
	c, calls := recorder(t, map[string]string{"addReaction": `{}`, "removeReaction": `{}`})
	if err := c.React(context.Background(), "C1", "HEART", true); err != nil {
		t.Fatal(err)
	}
	if err := c.React(context.Background(), "C1", "HEART", false); err != nil {
		t.Fatal(err)
	}
	want := []sent{{"addReaction", map[string]any{"id": "C1", "content": "HEART"}}, {"removeReaction", map[string]any{"id": "C1", "content": "HEART"}}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("%v", *calls)
	}
	if err := c.React(context.Background(), "C1", "SHRUG", true); err == nil || len(*calls) != 2 {
		t.Errorf("not GitHub's: %v", err)
	}
}

func TestEditPR(t *testing.T) {
	ctx := context.Background()
	on := func(body string) (*Client, *[]sent) {
		return recorder(t, map[string]string{"updatePullRequest(": `{}`,
			"id body": `{"repository": {"pullRequest": {"id": "PR1", "body": "` + body + `"}}}`})
	}
	c, calls := on(`Old\r\nwords\n`) // as GitHub's page writes them
	if err := c.EditPR(ctx, "o/r", 7, "Round half to even", "## Why", "Old\nwords"); err != nil {
		t.Fatal(err)
	}
	if want := (sent{"updatePullRequest(", map[string]any{"id": "PR1", "title": "Round half to even", "body": "## Why"}}); !reflect.DeepEqual((*calls)[1], want) {
		t.Errorf("%v", *calls)
	}
	c, calls = on("Someone else's")
	if err := c.EditPR(ctx, "o/r", 7, "Title", "## Why", "Old"); err == nil || err.Error() != "its description changed since" || len(*calls) != 1 {
		t.Errorf("changed since: %v %v", err, *calls)
	}
	// its title alone: whatever its description is by now
	if err := c.EditPR(ctx, "o/r", 7, "Title", "Old", "Old"); err != nil || !reflect.DeepEqual((*calls)[2].Vars, map[string]any{"id": "PR1", "title": "Title"}) {
		t.Errorf("title alone: %v %v", err, *calls)
	}
}

// A verdict goes on the commit read, or not at all; a comment, whatever was
// pushed since
func TestSubmitReviewPushed(t *testing.T) {
	ctx := context.Background()
	answers := map[string]string{"reviews(states: PENDING": pendingWith("", ""),
		"addPullRequestReview": `{"addPullRequestReview": {"pullRequestReview": {"url": "u/added"}}}`}
	c, calls := recorder(t, answers)
	if _, err := c.SubmitReview(ctx, "o/r", 7, "APPROVE", "", "head1234567"); err != nil || (*calls)[1].Vars["commit"] != "head1234567" {
		t.Errorf("read: %v %v", err, *calls)
	}
	c, calls = recorder(t, answers)
	_, err := c.SubmitReview(ctx, "o/r", 7, "APPROVE", "", "old7654321")
	if err == nil || err.Error() != "Pushed to since (now on head123, you read old7654): read what's new, then v again" || len(*calls) != 1 {
		t.Errorf("pushed since: %v %v", err, *calls)
	}
	if _, err := c.SubmitReview(ctx, "o/r", 7, "COMMENT", "Hm", "old7654321"); err != nil {
		t.Errorf("a comment: %v", err)
	}
}

// Names as people typed them: the spaces around them dropped
func TestPeopleNames(t *testing.T) {
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" {
			fmt.Fprint(w, `{"login": "me1", "name": "Me"}`)
			return
		}
		fmt.Fprint(w, `{"data": {"organization": {"teams": {"nodes": [{"slug": "core", "name": "Core", "members": {"totalCount": 2,
			"nodes": [{"login": "ada", "name": "Ada Far "}, {"login": "bea", "name": " "}]}}]}}}}`)
	})
	got, err := c.People(context.Background(), "o", true, nil)
	want := []string{"team\tcore\tCore\tmine\t-", "user\tme1\tMe\tme\t-", "user\tada\tAda Far\tteammate\t-", "user\tbea\tbea\tteammate\t-"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%q %v", got, err)
	}
}
