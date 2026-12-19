package github

import (
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// pendingWith: a pull request on head, my pending review (on commit, ""
// none) and its threads
func pendingWith(commit, threads string) string {
	review := ""
	if commit != "" {
		review = `, {"id": "R1", "author": {"login": "me"}, "commit": {"oid": "` + commit + `"}, "comments": {"totalCount": 3}}`
	}
	return `{"viewer": {"login": "me"}, "repository": {"pullRequest": {"id": "PR1", "headRefOid": "head1234567",
	  "reviews": {"nodes": [{"id": "R0", "author": {"login": "bea"}, "commit": {"oid": "x"}, "comments": {"totalCount": 1}}` + review + `]},
	  "reviewThreads": {"nodes": [` + threads + `]}}}}`
}

const threads = `
  {"path": "a.go", "line": 4, "startLine": 2, "diffSide": "RIGHT", "subjectType": "LINE",
   "comments": {"nodes": [{"id": "D1", "body": "Rename it", "state": "PENDING", "pullRequestReview": {"id": "R1"}}]}},
  {"path": "b.go", "line": null, "startLine": null, "diffSide": null, "subjectType": "FILE",
   "comments": {"nodes": [{"id": "D2", "body": "Whole file", "state": "PENDING", "pullRequestReview": {"id": "R1"}}]}},
  {"path": "c.go", "line": null, "subjectType": "LINE",
   "comments": {"nodes": [{"id": "D3", "body": "outdated", "state": "PENDING", "pullRequestReview": {"id": "R1"}}]}},
  {"path": "d.go", "line": 1, "subjectType": "LINE",
   "comments": {"nodes": [{"id": "D4", "body": "posted", "state": "SUBMITTED", "pullRequestReview": {"id": "R9"}}]}},
  {"path": "e.go", "line": 1, "subjectType": "LINE",
   "comments": {"nodes": [{"id": "D5", "body": "bea's", "state": "PENDING", "pullRequestReview": {"id": "R0"}}]}}`

// PendingReview: as github_pending_review prints it (its jq, given these
// answers)
func TestPendingReview(t *testing.T) {
	c, _ := recorder(t, map[string]string{"reviews(states: PENDING": pendingWith("head1234567", threads)})
	p, err := c.PendingReview(context.Background(), "o/r", 7)
	got, _ := json.Marshal(p)
	want := `{"pr":"PR1","head":"head1234567","review":"R1","commit":"head1234567","count":3,"drafts":[` +
		`{"id":"D1","body":"Rename it","path":"a.go","line":4,"start":2,"side":"RIGHT","file":false},` +
		`{"id":"D2","body":"Whole file","path":"b.go","line":null,"start":null,"side":null,"file":true}]}`
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	c, _ = recorder(t, map[string]string{"reviews(states: PENDING": pendingWith("", threads)})
	p, _ = c.PendingReview(context.Background(), "o/r", 7)
	if got, _ := json.Marshal(p); string(got) != `{"pr":"PR1","head":"head1234567","review":null,"commit":null,"count":0,"drafts":[]}` {
		t.Errorf("%s", got)
	}
}

func TestDraftComment(t *testing.T) {
	ctx := context.Background()
	thread := `{"addPullRequestReviewThread": {"thread": {"comments": {"nodes": [{"id": "N1"}]}}}}`
	for _, c := range []struct {
		name, commit, at, start, line string
		side                          string // (RIGHT: "")
		answers                       map[string]string
		out, err                      string
		vars                          map[string]any // addPullRequestReviewThread's
		ops                           []string
	}{
		{name: "on lines, a review started", at: "head1234567", start: "2", line: "4",
			answers: map[string]string{"reviews(states: PENDING": pendingWith("", ""),
				"addPullRequestReview": `{"addPullRequestReview": {"pullRequestReview": {"id": "R2"}}}`, "addPullRequestReviewThread(": thread},
			out: "N1", vars: map[string]any{"review": "R2", "path": "a.go", "body": "Hm", "subject": "LINE", "line": float64(4),
				"side": "RIGHT", "start": float64(2), "start_side": "RIGHT"},
			ops: []string{"reviews(states: PENDING", "addPullRequestReview", "addPullRequestReviewThread("}},
		{name: "across sides, a review started", at: "head1234567", start: "2", line: "4", side: "LEFT:RIGHT",
			answers: map[string]string{"reviews(states: PENDING": pendingWith("", ""),
				"addPullRequestReview": `{"addPullRequestReview": {"pullRequestReview": {"id": "R2"}}}`, "addPullRequestReviewThread(": thread},
			out: "N1", vars: map[string]any{"review": "R2", "path": "a.go", "body": "Hm", "subject": "LINE", "line": float64(4),
				"side": "RIGHT", "start": float64(2), "start_side": "LEFT"},
			ops: []string{"reviews(states: PENDING", "addPullRequestReview", "addPullRequestReviewThread("}},
		{name: "on a line, in mine", commit: "head1234567", at: "head1234567", line: "4",
			answers: map[string]string{"reviews(states: PENDING": pendingWith("head1234567", ""), "addPullRequestReviewThread(": thread},
			out:     "N1", vars: map[string]any{"review": "R1", "path": "a.go", "body": "Hm", "subject": "LINE", "line": float64(4),
				"side": "RIGHT", "start": nil, "start_side": nil},
			ops: []string{"reviews(states: PENDING", "addPullRequestReviewThread("}},
		{name: "on the file", commit: "head1234567", at: "head1234567",
			answers: map[string]string{"reviews(states: PENDING": pendingWith("head1234567", ""), "addPullRequestReviewThread(": thread},
			out:     "N1", vars: map[string]any{"review": "R1", "path": "a.go", "body": "Hm", "subject": "FILE", "line": nil,
				"side": nil, "start": nil, "start_side": nil},
			ops: []string{"reviews(states: PENDING", "addPullRequestReviewThread("}},
		{name: "pushed since", at: "old7654321", line: "4", answers: map[string]string{"reviews(states: PENDING": pendingWith("", "")},
			err: "Pushed to since (now on head123, the diff is of old7654): reopen it to comment", ops: []string{"reviews(states: PENDING"}},
		{name: "mine older", commit: "older000", at: "head1234567", line: "4",
			answers: map[string]string{"reviews(states: PENDING": pendingWith("older000", "")},
			err:     "My pending review is on an older commit (older00): submit it, or discard it, first", ops: []string{"reviews(states: PENDING"}},
		{name: "out of the diff: the review started discarded", at: "head1234567", line: "400",
			answers: map[string]string{"reviews(states: PENDING": pendingWith("", ""),
				"addPullRequestReview":        `{"addPullRequestReview": {"pullRequestReview": {"id": "R2"}}}`,
				"addPullRequestReviewThread(": `{"addPullRequestReviewThread": {"thread": null}}`, "deletePullRequestReview": `{}`},
			err: "GitHub took no comment there: lines in the diff alone, or near its changes",
			ops: []string{"reviews(states: PENDING", "addPullRequestReview", "addPullRequestReviewThread(", "deletePullRequestReview"}},
	} {
		cl, calls := recorder(t, c.answers)
		out, err := cl.DraftComment(ctx, "o/r", 7, c.at, "a.go", cmp.Or(c.side, "RIGHT"), c.start, c.line, "Hm")
		if out != c.out || (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
			t.Errorf("%s: %q %v", c.name, out, err)
		}
		if !reflect.DeepEqual(ops(*calls), c.ops) {
			t.Errorf("%s: %v", c.name, ops(*calls))
		}
		for _, call := range *calls {
			if call.Op == "addPullRequestReviewThread(" && !reflect.DeepEqual(call.Vars, c.vars) && c.vars != nil {
				t.Errorf("%s: %v", c.name, call.Vars)
			}
		}
	}
}

func TestEditDraft(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		state, body string
		ops         []string
		err         string
	}{
		{"PENDING", "Better", []string{"PullRequestReviewComment { state }", "updatePullRequestReviewComment"}, ""},
		{"PENDING", "", []string{"PullRequestReviewComment { state }", "deletePullRequestReviewComment"}, ""},
		{"SUBMITTED", "x", []string{"PullRequestReviewComment { state }"}, "No longer a draft"},
	} {
		cl, calls := recorder(t, map[string]string{"PullRequestReviewComment { state }": `{"node": {"state": "` + c.state + `"}}`,
			"updatePullRequestReviewComment": `{}`, "deletePullRequestReviewComment": `{}`})
		err := cl.EditDraft(ctx, "D1", c.body)
		if (err == nil) != (c.err == "") || err != nil && !strings.HasPrefix(err.Error(), c.err) || !reflect.DeepEqual(ops(*calls), c.ops) {
			t.Errorf("%s %q: %v %v", c.state, c.body, err, ops(*calls))
		}
	}
}
