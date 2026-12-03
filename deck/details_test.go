package main

import (
	"strings"
	"testing"
	"time"
)

const prDetails = `{"checks": [
  {"name": "lint", "state": "SUCCESS", "started": "2026-12-03T10:00:00Z", "completed": "2026-12-03T10:01:30Z", "ignored": false, "url": "u1"},
  {"name": "rspec", "state": "FAILURE", "started": "2026-12-03T10:00:00Z", "completed": "2026-12-03T10:12:00Z", "ignored": false},
  {"name": "build", "state": "PENDING", "started": "2026-12-03T10:00:00Z", "completed": null, "ignored": false},
  {"name": "Check required reviewers approvals", "state": "FAILURE", "started": null, "completed": null, "ignored": true},
  {"name": "deploy preview", "state": "SKIPPED", "started": null, "completed": null, "ignored": false}],
 "threads": [
  {"path": "app/a.rb", "line": 3, "resolved": true, "outdated": false, "author": "bob", "body": "old", "replies": 0},
  {"path": "app/models/very/deep/b.rb", "line": 12, "resolved": false, "outdated": true, "author": "carol", "body": "Batch this", "replies": 2}],
 "files": [{"path": "app/a.rb", "additions": 10, "deletions": 2, "change": "MODIFIED"},
           {"path": "app/new.rb", "additions": 40, "deletions": 0, "change": "ADDED"}],
 "files_total": 5}`

func TestParseDetails(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, "2026-12-03T10:05:00Z")
	d, err := parseDetails([]byte(prDetails), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Checks) != 5 || d.Checks[0].Took != 90*time.Second || !d.Checks[2].Running ||
		d.Checks[2].Took != 5*time.Minute || !d.Checks[3].Ignored {
		t.Fatalf("checks: %+v", d.Checks)
	}
	if len(d.Threads) != 2 || d.Threads[1].Replies != 2 || !d.Threads[1].Outdated || d.FilesTotal != 5 ||
		d.Files[1].Change != "ADDED" {
		t.Fatalf("threads, files: %+v %+v", d.Threads, d.Files)
	}
	if n := checksCount(d.Checks); n != 1 {
		t.Errorf("checks count %d, want 1 (the failing one, not the ignored)", n)
	}
}

// The tabs fetch a pull request's details as the pane opens on them, show
// them, and fetch again on r
func TestFetchDetails(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = prDetails
	pick(t, m, "#4133") // no demo details: fetched
	press(m, "tab")     // the Agent tab: nothing fetched
	if strings.Contains(strings.Join(s.called, "|"), "github_pr_details") {
		t.Fatal("fetched for the Agent tab")
	}
	press(m, "l") // Checks
	if s.last(s.called) != "github_pr_details acme/api 4133" {
		t.Fatalf("called %q", s.called)
	}
	v := m.View()
	for _, want := range []string{"Checks 1", "Threads 1", "Files 5", "rspec", "(not counted)", "1 skipped"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in the Checks tab", want)
		}
	}
	if strings.Index(v, "rspec") > strings.Index(v, "lint") {
		t.Error("failing check not first")
	}
	press(m, "l") // Threads: no fetch again
	calls := len(s.called)
	if v := m.View(); !strings.Contains(v, "…") && !strings.Contains(v, "b.rb:12") || !strings.Contains(v, "2 replies") {
		t.Errorf("thread not shown:\n%s", v)
	}
	press(m, "l") // Files
	if v := m.View(); !strings.Contains(v, "3 more, on GitHub") {
		t.Error("files past those fetched not told")
	}
	if len(s.called) != calls {
		t.Fatalf("fetched again: %q", s.called[calls:])
	}

	// r: fetched again
	press(m, "r")
	if s.last(s.called) != "github_pr_details acme/api 4133" || len(s.called) == calls {
		t.Fatalf("r: not fetched again: %q", s.called)
	}

	// Failing: said, in the tab
	s.replies["github_pr_details"] = "!HTTP 502"
	pick(t, m, "#981")
	press(m, "2") // its Checks tab
	if !strings.Contains(m.View(), "Could not fetch it from GitHub: HTTP 502") {
		t.Error("failure not told")
	}
}
