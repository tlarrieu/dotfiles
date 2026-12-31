package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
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
		{"@@ -1,1 +1,1 @@\n", 40, []string{""}, 1, 1}, // a trailing line break: an empty line, as split
	} {
		lines, old, new := hunkOf(c.diff, c.n)
		if !reflect.DeepEqual(lines, c.lines) || old != c.old || new != c.new {
			t.Errorf("%q: %q %d %d, want %q %d %d", c.diff, lines, old, new, c.lines, c.old, c.new)
		}
	}
}

// answers: GitHub's, made up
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
  "comments": {"nodes": [{"id": "x1", "author": null, "body": "ghost", "isMinimized": true, "minimizedReason": "OFF_TOPIC"},
    {"id": "x2", "author": {"__typename": "Bot", "login": "noisy"}, "body": "Linked", "isMinimized": false}]},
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
	_ = json.Unmarshal([]byte(`{
  "checks": [
    {"name": "lint", "url": null, "started": null, "completed": null, "ignored": false, "state": "SUCCESS", "workflow": "CI"},
    {"name": "robot", "url": null, "started": null, "completed": null, "ignored": true, "state": "PENDING", "workflow": "Robot review"},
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
    {"id": "r2", "author": "robot", "bot": true, "state": "COMMENTED", "body": "No issues found.", "at": null, "url": null, "mine": false, "acked": false, "hidden": null, "quiet": true},
    {"id": "r3", "author": "robot", "bot": true, "state": "COMMENTED", "body": "Found one", "at": null, "url": null, "mine": false, "acked": true, "hidden": "outdated"}],
  "conversation": [{"id": "x1", "author": null, "bot": false, "body": "ghost", "at": null, "url": null, "acked": false, "mine": false, "hidden": "off-topic"},
    {"id": "x2", "author": "noisy", "bot": true, "body": "Linked", "at": null, "url": null, "acked": false, "mine": false, "hidden": null, "quiet": true}],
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

// A FILE thread has no line or side, though GitHub sends line 1 RIGHT. A
// thread whose comments are all deleted is dropped.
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

// Its first comment muted or hidden: told from the first that isn't, on the
// same code. All of them: not told
func TestDetailsThreadHead(t *testing.T) {
	var a detailsAnswer
	if err := json.Unmarshal([]byte(`{"repository": {"pullRequest": {"reviewThreads": {"nodes": [
    {"id": "t1", "path": "a.go", "line": 1, "comments": {"totalCount": 4, "nodes": [
      {"id": "k1", "author": {"login": "noisy"}, "body": "ad", "diffHunk": "@@ -1 +1 @@\n x"},
      {"id": "k2", "author": {"login": "bea"}, "body": "off", "isMinimized": true},
      {"id": "k3", "author": {"login": "ada"}, "body": "it's right, though", "url": "u3"},
      {"id": "k4", "author": {"login": "bea"}, "body": "yes"}]}},
    {"id": "t2", "path": "a.go", "line": 2, "comments": {"totalCount": 2, "nodes": [
      {"id": "k5", "author": {"login": "noisy"}, "body": "ad"},
      {"id": "k6", "author": {"login": "noisy"}, "body": "ad again"}]}}]}}}}`), &a); err != nil {
		t.Fatal(err)
	}
	d := details(DetailsEnv{Muted: []string{"noisy"}}, &a, &checksAnswer{})
	if len(d.Threads) != 1 {
		t.Fatalf("%+v", d.Threads)
	}
	th := d.Threads[0]
	if Deref(th.CommentID) != "k3" || Deref(th.Author) != "ada" || Deref(th.URL) != "u3" || th.Replies != 1 ||
		len(th.Comments) != 1 || Deref(th.Comments[0].ID) != "k4" || !reflect.DeepEqual(th.Hunk, []string{" x"}) {
		t.Errorf("%+v", th)
	}
}

// Past 200, the checks between the first and the last 100 count too; not
// told, the CI's state isn't either.
func TestAllChecks(t *testing.T) {
	const total, failing = 350, 220
	page := func(from, to int) string {
		var all []string
		for i := from; i < min(to, total); i++ {
			conclusion := "SUCCESS"
			if i == failing {
				conclusion = "FAILURE"
			}
			all = append(all, fmt.Sprintf(`{"id": "c%03d", "name": "job %d", "status": "COMPLETED", "conclusion": "%s"}`, i, i, conclusion))
		}
		return "[" + strings.Join(all, ",") + "]"
	}
	down := false
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Query     string
			Variables map[string]any
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		commits := fmt.Sprintf(`"commits": {"nodes": [{"commit": {"statusCheckRollup": {"id": "R1", "head": {"totalCount": %d, "pageInfo": {"endCursor": "100"}, "nodes": %s},
		  "tail": {"nodes": %s}}}}]}`, total, page(0, 100), page(total-100, total))
		switch {
		case strings.Contains(q.Query, "node(id"):
			if down {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
			from, _ := strconv.Atoi(q.Variables["after"].(string))
			if q.Variables["id"] != "R1" {
				t.Errorf("asked for %v", q.Variables)
			}
			fmt.Fprintf(w, `{"data": {"node": {"contexts": {"pageInfo": {"hasNextPage": %v, "endCursor": "%d"}, "nodes": %s}}}}`,
				from+100 < total, from+100, page(from, from+100))
		case strings.Contains(q.Query, "search("):
			fmt.Fprintf(w, `{"data": {"viewer": {"login": "me"}, "search": {"issueCount": 1, "nodes": [{"id": "P1", %s}]}}}`, commits)
		case strings.Contains(q.Query, "p0:"):
			fmt.Fprintf(w, `{"data": {"viewer": {"login": "me"}, "p0": {"pullRequest": {"id": "P1", %s}}}}`, commits)
		default:
			fmt.Fprintf(w, `{"data": {"repository": {"pullRequest": {%s}}}}`, commits)
		}
	})
	ctx := context.Background()
	asks := map[string]func() (string, error){
		"searched": func() (string, error) {
			_, prs, err := c.SearchPRs(ctx, "q", CIQuery)
			if err != nil {
				return "", err
			}
			return CI(DetailsEnv{}, prs[0].Head()), nil
		},
		"by alias": func() (string, error) {
			_, prs, err := c.PRsByAlias(ctx, "p0: x", 1)
			if err != nil {
				return "", err
			}
			return CI(DetailsEnv{}, prs[0].Head()), nil
		},
		"its details": func() (string, error) {
			d, err := c.PRDetails(ctx, DetailsEnv{}, "acme/api", 1, "")
			if err != nil {
				return "", err
			}
			if len(d.Checks) != total {
				t.Errorf("%d checks", len(d.Checks))
			}
			return d.Checks[failing].State, nil
		},
	}
	for name, ask := range asks {
		down = false
		if ci, err := ask(); ci != "FAILURE" || err != nil {
			t.Errorf("%s: %q, %v", name, ci, err)
		}
		down = true
		if ci, err := ask(); err == nil {
			t.Errorf("%s, some not told: %q", name, ci)
		}
	}
}

// Someone else's words alone, a review's as submitted, not as drafted
func TestSaidAt(t *testing.T) {
	at := func(day int) string { return fmt.Sprintf("2026-12-%02dT10:00:00Z", day) }
	for name, c := range map[string]struct {
		js          string
		day         int // 0: never
		botsAreWord bool
	}{
		"nothing":       {`{}`, 0, false},
		"a bot":         {`{"conversation": {"nodes": [{"author": {"__typename": "Bot", "login": "robot"}, "body": "1 nit", "createdAt": "` + at(3) + `"}]}}`, 3, true},
		"a bot of mine": {`{"conversation": {"nodes": [{"author": {"__typename": "User", "login": "helper"}, "body": "1 nit", "createdAt": "` + at(3) + `"}]}}`, 3, true},
		"a comment": {`{"conversation": {"nodes": [{"author": {"login": "ada"}, "body": "hm", "createdAt": "` + at(3) + `"},
		  {"author": {"login": "me"}, "viewerDidAuthor": true, "body": "yes", "createdAt": "` + at(5) + `"},
		  {"author": {"login": "noisy"}, "body": "ad", "createdAt": "` + at(6) + `"}]}}`, 3, false},
		"a thread's reply":  {`{"reviews": {"nodes": [{"author": {"login": "ada"}, "state": "COMMENTED", "body": "", "createdAt": "` + at(2) + `", "submittedAt": "` + at(4) + `"}]}}`, 4, false},
		"approved, no word": {`{"reviews": {"nodes": [{"author": {"login": "ada"}, "state": "APPROVED", "body": "", "submittedAt": "` + at(4) + `"}]}}`, 0, false},
		"pending":           {`{"reviews": {"nodes": [{"author": {"login": "ada"}, "state": "PENDING", "body": "x", "createdAt": "` + at(4) + `"}]}}`, 0, false},
	} {
		var p PR
		if err := json.Unmarshal([]byte(c.js), &p); err != nil {
			t.Fatal(err)
		}
		want := int64(0)
		if c.day > 0 {
			day := at(c.day)
			when, _ := parseAt(&day)
			want = when.Unix()
		}
		env := DetailsEnv{Muted: []string{"noisy"}, Bots: []string{"helper"}}
		if got := p.SaidAt(env); got != want {
			t.Errorf("%s: %d, not %d", name, got, want)
		}
		if c.botsAreWord {
			want = 0
		}
		if got := p.SpokenAt(env); got != want {
			t.Errorf("%s: spoken %d, not %d", name, got, want)
		}
	}
}
