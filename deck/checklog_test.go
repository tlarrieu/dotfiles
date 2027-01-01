package main

import (
	"strings"
	"testing"
)

// A failing check's log is read once, the details keeping it when fetched
// again; a passing one's never is.
func TestCheckLogs(t *testing.T) {
	m, s := demoModel(t)
	page := "https://github.com/acme/api/actions/runs/7/job/42"
	s.replies["github_pr_details"] = `{"checks": [
	  {"name": "rspec", "state": "FAILURE", "url": "` + page + `"},
	  {"name": "lint", "state": "SUCCESS", "url": "https://github.com/acme/api/actions/runs/7/job/43"}]}`
	s.replies["github_job_log"] = "2026-12-04T11:14:00.6295116Z Inspecting\n2026-12-04T11:14:00.6295116Z ##[error]Process completed with exit code 1."
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	press(m, "tab")
	logs := func() int {
		n := 0
		for _, c := range s.called {
			if strings.HasPrefix(c, "github_job_log") {
				n++
			}
		}
		return n
	}
	if logs() != 1 || s.last(s.called) != "github_job_log acme/api 42" {
		t.Fatalf("called %q", s.called)
	}
	if v := m.View(); !strings.Contains(v, "│ Process completed with exit code 1.") || strings.Contains(v, readingLog) {
		t.Errorf("its log not shown:\n%s", v)
	}
	press(m, "r")
	if v := m.View(); logs() != 1 || !strings.Contains(v, "exit code 1") {
		t.Errorf("log read again (%d), or lost:\n%s", logs(), v)
	}
}
