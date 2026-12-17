package main

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"deck/github"
	"deck/source"
)

// Live (DECK_LIVE=1, DECK_PRS: <owner/repo>#<number>, space separated):
// the helpers ported that only read, printing what the shell's print
// (JSON: as JSON). Those changing things: see their packages' tests
func TestNativeLive(t *testing.T) {
	if os.Getenv("DECK_LIVE") == "" || os.Getenv("DECK_PRS")+os.Getenv("DECK_CALLS") == "" {
		t.Skip("DECK_LIVE, or DECK_PRS and DECK_CALLS, unset")
	}
	var calls [][]string
	// DECK_CALLS: calls of their own, ; separated (<helper> <argument>…)
	for _, c := range strings.Split(os.Getenv("DECK_CALLS"), ";") {
		if f := strings.Fields(c); len(f) > 0 {
			calls = append(calls, f)
		}
	}
	org := ""
	for _, pr := range strings.Fields(os.Getenv("DECK_PRS")) {
		repo, n, _ := strings.Cut(pr, "#")
		org, _, _ = strings.Cut(repo, "/")
		calls = append(calls, []string{"github_pr_diff", repo, n}, []string{"github_pr_head", repo, n},
			[]string{"github_review_requests", repo, n},
			[]string{"queue_concerns", "FAILURE", "DRAFT", "UNKNOWN", "2", "3", repo, n, "no"},
			[]string{"queue_concerns", "SUCCESS", "-", "MERGEABLE", "1", "1", repo, n, "yes"})
		// A failed job's log (its page in the details)
		out, err := helper("github_pr_details", repo, n)
		if err != nil {
			t.Fatal(err)
		}
		if job := regexp.MustCompile(`/actions/runs/[0-9]+/job/([0-9]+)`).FindStringSubmatch(out); job != nil {
			calls = append(calls, []string{"github_job_log", repo, job[1]})
		}
	}
	if org != "" {
		calls = append(calls, []string{"github_people", org, "mine"}, []string{"github_people", org},
			[]string{"github_pr_head", "cli/cli", "1"}, []string{"github_pr_diff", "cli/cli", "999999999"})
	}
	for _, call := range calls {
		start := time.Now()
		got, gerr := helper(call[0], call[1:]...)
		took := time.Since(start)
		start = time.Now()
		want, werr := source.Shell(call[0], call[1:]...)
		t.Logf("%v: %v, shell %v", call, took.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		if (gerr == nil) != (werr == nil) {
			t.Errorf("%v: %v, shell: %v", call, gerr, werr)
			continue
		}
		if gerr != nil {
			t.Logf("  both failed: %v | shell: %.200s", gerr, werr)
			continue
		}
		var a, b any
		if json.Unmarshal([]byte(got), &a) == nil && json.Unmarshal([]byte(want), &b) == nil {
			if !reflect.DeepEqual(a, b) {
				t.Errorf("%v:\n go    %.800s\n shell %.800s", call, got, want)
			}
		} else if got != want {
			gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := range max(len(gl), len(wl)) {
				if i >= len(gl) || i >= len(wl) || gl[i] != wl[i] {
					t.Errorf("%v: %d lines, shell %d; line %d differs", call, len(gl), len(wl), i+1)
					break
				}
			}
		}
	}
	_ = github.Timeout
}

// Live (DECK_LIVE=1, DECK_PRS): github_acknowledge, on copies of the
// acknowledged file (twice: acknowledged, then nothing new: forgotten),
// the same said, the same file left
func TestAcknowledgeLive(t *testing.T) {
	if os.Getenv("DECK_LIVE") == "" || os.Getenv("DECK_PRS") == "" {
		t.Skip("DECK_LIVE or DECK_PRS unset")
	}
	real, _ := os.ReadFile(github.AckedFile())
	state := func() string {
		dir := t.TempDir()
		_ = os.MkdirAll(dir+"/github", 0o755)
		_ = os.WriteFile(dir+"/github/acknowledged", real, 0o644)
		return dir
	}
	goState, shState := state(), state()
	for _, pr := range strings.Fields(os.Getenv("DECK_PRS")) {
		repo, n, _ := strings.Cut(pr, "#")
		for range 3 {
			t.Setenv("XDG_STATE_HOME", goState)
			got, gerr := helper("github_acknowledge", repo, n)
			t.Setenv("XDG_STATE_HOME", shState)
			want, werr := source.Shell("github_acknowledge", repo, n)
			t.Logf("%s: %q %v, shell %q %v", pr, got, gerr, want, werr)
			g, _ := os.ReadFile(goState + "/github/acknowledged")
			s, _ := os.ReadFile(shState + "/github/acknowledged")
			if got != want || (gerr == nil) != (werr == nil) || string(g) != string(s) {
				t.Errorf("%s: %q %v, shell %q %v; files the same: %v", pr, got, gerr, want, werr, string(g) == string(s))
			}
		}
	}
}
