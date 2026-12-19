package github

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestHunkOf(t *testing.T) {
	for _, c := range []struct {
		diff     string
		n        int
		lines    []string
		old, new int
	}{
		{"", 40, []string{}, 0, 0},
		{"@@ -10,4 +12,5 @@ func x()\n a\n-b\n+c\n+d\n e", 2, []string{"+d", " e"}, 12, 14},
		{"@@ -3 +3 @@\n a\n\\ No newline", 1, []string{`\ No newline`}, 4, 4},
		{" plain\n+line", 40, []string{" plain", "+line"}, 0, 0},
		{"@@ -1,1 +1,1 @@\n", 40, []string{""}, 1, 1}, // (a trailing line break: an empty line, as split)
	} {
		lines, old, new := hunkOf(c.diff, c.n)
		if !reflect.DeepEqual(lines, c.lines) || old != c.old || new != c.new {
			t.Errorf("%q: %q %d %d, want %q %d %d", c.diff, lines, old, new, c.lines, c.old, c.new)
		}
	}
}

// answers: GitHub's, made up (see TestPRDetailsLive for real ones)
const checksJSON = `{"repository": {"pullRequest": {"commits": {"nodes": [{"commit": {"statusCheckRollup": {
  "head": {"nodes": [
    {"id": "c2", "name": "lint", "status": "COMPLETED", "conclusion": "SUCCESS",
     "checkSuite": {"workflowRun": {"createdAt": "2026-01-02T00:00:00Z", "workflow": {"databaseId": 7, "name": "CI"}}}},
    {"id": "c1", "name": "lint", "status": "COMPLETED", "conclusion": "FAILURE",
     "checkSuite": {"workflowRun": {"createdAt": "2026-01-01T00:00:00Z", "workflow": {"databaseId": 7, "name": "CI"}}}},
    {"id": "c3", "name": "robot", "status": "IN_PROGRESS", "conclusion": null,
     "checkSuite": {"workflowRun": {"createdAt": "2026-01-01T00:00:00Z", "workflow": {"databaseId": 8, "name": "Robot review"}}}},
    {"id": "c4", "name": "flaky", "status": "QUEUED", "conclusion": "CANCELLED", "checkSuite": null},
    {"id": "s1", "context": "deploy", "state": "ERROR", "targetUrl": "https://ci.example/1"},
    {}]},
  "tail": {"nodes": [{"id": "c4", "name": "flaky", "status": "QUEUED", "conclusion": "CANCELLED", "checkSuite": null}]}
}}}]}}}}`

const detailsJSON = `{"repository": {"pullRequest": {
  "headRefOid": "head", "body": "Hello",
  "reviewThreads": {"nodes": [
    {"id": "t1", "isResolved": false, "isOutdated": true, "path": "a.go", "line": null, "originalLine": 4,
     "startLine": 1, "originalStartLine": 2, "diffSide": "RIGHT",
     "comments": {"totalCount": 3, "nodes": [
       {"id": "k1", "author": {"__typename": "User", "login": "ada"}, "viewerDidAuthor": false, "body": "why?",
        "isMinimized": false, "createdAt": "2026-01-01T00:00:00Z", "url": "u1", "diffHunk": "@@ -1 +1 @@\n x",
        "state": "SUBMITTED", "pullRequestReview": {"id": "r1"}},
       {"id": "k2", "author": {"__typename": "User", "login": "noisy"}, "body": "+1", "isMinimized": false},
       {"id": "k3", "author": {"__typename": "User", "login": "me"}, "viewerDidAuthor": true, "body": "fixed",
        "reactionGroups": [{"content": "THUMBS_UP", "viewerHasReacted": true, "reactors": {"totalCount": 2}},
          {"content": "EYES", "viewerHasReacted": false, "reactors": {"totalCount": 0}}],
        "isMinimized": false, "state": "PENDING"}]}},
    {"id": "t2", "comments": {"totalCount": 1, "nodes": [
       {"id": "k4", "author": {"__typename": "User", "login": "ada"}, "body": "spam", "isMinimized": true}]}}]},
  "allReviews": {"nodes": [
    {"id": "r1", "author": {"__typename": "User", "login": "ada"}, "state": "COMMENTED", "body": "", "isMinimized": false},
    {"id": "r2", "author": {"__typename": "Bot", "login": "robot"}, "state": "COMMENTED", "body": "No issues found.", "isMinimized": false},
    {"id": "r3", "author": {"__typename": "Bot", "login": "robot"}, "state": "COMMENTED", "body": "Found one", "isMinimized": true,
     "minimizedReason": "OUTDATED"},
    {"id": "r4", "author": {"__typename": "User", "login": "me"}, "state": "PENDING", "body": ""}]},
  "comments": {"nodes": [{"id": "x1", "author": null, "body": "ghost", "isMinimized": true, "minimizedReason": "OFF_TOPIC"}]},
  "reviewRequests": {"nodes": [
    {"asCodeOwner": true, "requestedReviewer": {"__typename": "Team", "slug": "core", "name": "Core"}},
    {"asCodeOwner": false, "requestedReviewer": {"__typename": "User", "login": "bea"}},
    {"asCodeOwner": false, "requestedReviewer": null}]},
  "baseRef": {"rules": {"nodes": [
    {"type": "PULL_REQUEST", "parameters": {"requiredApprovingReviewCount": 1, "dismissStaleReviewsOnPush": true, "requireCodeOwnerReview": true}},
    {"type": "PULL_REQUEST", "parameters": {"requiredApprovingReviewCount": 2}},
    {"type": "DELETION", "parameters": null}]}},
  "latestOpinionatedReviews": {"nodes": [{"state": "APPROVED", "commit": {"oid": "head"}}, {"state": "APPROVED", "commit": {"oid": "old"}}]},
  "latestReviews": {"nodes": [
    {"state": "APPROVED", "author": {"__typename": "User", "login": "ada"}, "commit": {"oid": "old"},
     "onBehalfOf": {"nodes": [{"slug": "core", "name": "Core"}]}},
    {"state": "COMMENTED", "author": {"__typename": "User", "login": "noisy"}, "commit": {"oid": "head"}, "onBehalfOf": {"nodes": []}}]},
  "requested": {"nodes": [
    {"createdAt": "2026-01-01T00:00:00Z", "requestedReviewer": {"slug": "core"}},
    {"createdAt": "2026-01-01T00:00:05Z", "requestedReviewer": {"login": "bea"}}]},
  "history": {"nodes": [
    {"__typename": "PullRequestCommit", "url": "c1", "commit": {"abbreviatedOid": "aaa1111", "messageHeadline": "Start",
     "committedDate": "2026-01-01T00:00:00Z", "author": {"name": "Ada L", "user": {"login": "ada"}}}},
    {"__typename": "HeadRefForcePushedEvent", "createdAt": "2026-01-01T01:00:00Z", "actor": {"login": "ada"},
     "beforeCommit": {"abbreviatedOid": "aaa1111"}, "afterCommit": {"abbreviatedOid": "bbb2222"}},
    {"__typename": "PullRequestCommit", "url": "c2", "commit": {"abbreviatedOid": "bbb2222", "messageHeadline": "Again",
     "committedDate": "2026-01-01T00:59:00Z", "author": {"name": "Someone", "user": null}}}]}
}}}`

func TestDetails(t *testing.T) {
	var a detailsAnswer
	var ch checksAnswer
	if err := json.Unmarshal([]byte(detailsJSON), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(checksJSON), &ch); err != nil {
		t.Fatal(err)
	}
	env := DetailsEnv{IgnoredChecks: []string{"flaky"}, ReviewWorkflows: []string{"Robot"}, Bots: []string{"robot"},
		Muted: []string{"noisy"}, Acked: map[string]bool{"k3": true, "r3": true}}
	out, _ := json.Marshal(details(env, &a, &ch))
	var got, want any
	_ = json.Unmarshal(out, &got)
	// (as github_pr_details printed it, these answers given)
	_ = json.Unmarshal([]byte(`{
  "checks": [
    {"name": "lint", "url": null, "started": null, "completed": null, "ignored": false, "state": "SUCCESS"},
    {"name": "robot", "url": null, "started": null, "completed": null, "ignored": true, "state": "PENDING"},
    {"name": "flaky", "url": null, "started": null, "completed": null, "ignored": true, "state": "CANCELLED"},
    {"name": "deploy", "url": "https://ci.example/1", "started": null, "completed": null, "ignored": false, "state": "FAILURE"}],
  "description": "Hello", "queue_checks": [],
  "threads": [{"id": "t1", "path": "a.go", "line": 4, "resolved": false, "outdated": true, "start": 2, "side": "RIGHT",
    "author": "ada", "body": "why?", "at": "2026-01-01T00:00:00Z", "url": "u1", "comment_id": "k1", "review": "r1",
    "draft": false, "mine": false, "acked": true, "replies": 1,
    "comments": [{"id": "k3", "author": "me", "bot": false, "body": "fixed", "at": null, "draft": true, "mine": true, "url": null,
      "reactions": [{"content": "THUMBS_UP", "count": 2, "mine": true}]}],
    "hunk": [" x"], "hunk_old": 1, "hunk_new": 1}],
  "discussion_reviews": [
    {"id": "r1", "author": "ada", "bot": false, "state": "COMMENTED", "body": "", "at": null, "url": null, "mine": false, "acked": false, "hidden": null},
    {"id": "r3", "author": "robot", "bot": true, "state": "COMMENTED", "body": "Found one", "at": null, "url": null, "mine": false, "acked": true, "hidden": "outdated"}],
  "conversation": [{"id": "x1", "author": null, "bot": false, "body": "ghost", "at": null, "url": null, "acked": false, "mine": false, "hidden": "off-topic"}],
  "team_requests": [{"slug": "core", "at": "2026-01-01T00:00:00Z"}],
  "requests": [
    {"team": "core", "name": "Core", "login": null, "bot": false, "code_owner": true, "at": "2026-01-01T00:00:00Z"},
    {"team": null, "name": "bea", "login": "bea", "bot": false, "code_owner": false, "at": "2026-01-01T00:00:05Z"}],
  "reviews": [{"login": "ada", "bot": false, "state": "APPROVED", "stale": true, "teams": [{"slug": "core", "name": "Core"}]}],
  "approvals_required": 2, "owners_missing": 1, "approvals": 1, "memberships": null,
  "history": [
    {"kind": "commit", "oid": "aaa1111", "headline": "Start", "author": "ada", "at": "2026-01-01T00:00:00Z", "url": "c1"},
    {"kind": "force", "oid": "bbb2222", "before": "aaa1111", "author": "ada", "at": "2026-01-01T01:00:00Z"},
    {"kind": "commit", "oid": "bbb2222", "headline": "Again", "author": "Someone", "at": "2026-01-01T00:59:00Z", "url": "c2"}]}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s", out)
	}
	// Approved, GitHub says, its code owner still asked (another owner of
	// its files approving): none missing
	approved := "APPROVED"
	a.Repository.PullRequest.ReviewDecision = &approved
	if d := details(env, &a, &ch); d.OwnersMissing != 0 || d.ApprovalsRequired != 2 {
		t.Errorf("approved: %d owners missing, %d required", d.OwnersMissing, d.ApprovalsRequired)
	}
}

// A thread on the whole file: no line, no side (GitHub tells line 1,
// RIGHT); one with no comment left (its last deleted, GitHub not done with
// it yet): none
func TestDetailsFileThread(t *testing.T) {
	var a detailsAnswer
	if err := json.Unmarshal([]byte(`{"repository": {"pullRequest": {"reviewThreads": {"nodes": [
    {"id": "t1", "path": "a.go", "line": 1, "originalLine": 1, "diffSide": "RIGHT", "subjectType": "FILE",
     "comments": {"totalCount": 1, "nodes": [{"id": "k1", "body": "split it up", "state": "PENDING", "viewerDidAuthor": true}]}},
    {"id": "t2", "path": "a.go", "line": 1, "subjectType": "FILE", "comments": {"totalCount": 0, "nodes": []}}]}}}}`), &a); err != nil {
		t.Fatal(err)
	}
	d := details(DetailsEnv{}, &a, &checksAnswer{})
	if len(d.Threads) != 1 || d.Threads[0].Line != nil || d.Threads[0].Start != nil || d.Threads[0].Side != nil {
		t.Errorf("%+v", d.Threads)
	}
}
