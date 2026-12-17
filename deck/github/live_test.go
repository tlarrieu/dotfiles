package github

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Live (DECK_LIVE=1): as gh is signed in, the viewer gh tells; calls after
// the first on the connection kept (timed, as gh api's)
func TestLive(t *testing.T) {
	if os.Getenv("DECK_LIVE") == "" {
		t.Skip("DECK_LIVE unset")
	}
	c, err := Default()
	if err != nil {
		t.Fatal(Why(err))
	}
	want, err := exec.Command("gh", "api", "user", "--jq", ".login").Output()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		start := time.Now()
		var out struct{ Viewer struct{ Login string } }
		if err := c.Query(context.Background(), "query { viewer { login } }", nil, &out); err != nil {
			t.Fatal(Why(err))
		}
		if out.Viewer.Login != strings.TrimSpace(string(want)) {
			t.Fatalf("%q, gh: %q", out.Viewer.Login, want)
		}
		t.Logf("call %d: %v", i+1, time.Since(start).Round(time.Millisecond))
	}
	start := time.Now()
	_ = exec.Command("gh", "api", "graphql", "-f", "query=query { viewer { login } }").Run()
	t.Logf("gh api: %v", time.Since(start).Round(time.Millisecond))
}

// Live (DECK_LIVE=1, DECK_PRS: <owner/repo>#<number>[@<merge group
// commit>], space separated): PRDetails, as github_pr_details prints them
func TestPRDetailsLive(t *testing.T) {
	if os.Getenv("DECK_LIVE") == "" || os.Getenv("DECK_PRS") == "" {
		t.Skip("DECK_LIVE or DECK_PRS unset")
	}
	c, err := Default()
	if err != nil {
		t.Fatal(Why(err))
	}
	for _, pr := range strings.Fields(os.Getenv("DECK_PRS")) {
		pr, queue, _ := strings.Cut(pr, "@")
		repo, n, _ := strings.Cut(pr, "#")
		number, _ := strconv.Atoi(n)
		start := time.Now()
		d, err := c.PRDetails(context.Background(), Env(), repo, number, queue)
		if err != nil {
			t.Fatalf("%s: %s", pr, Why(err))
		}
		took := time.Since(start)
		start = time.Now()
		sh, err := exec.Command("bash", "-c", `. ../../scripts/lib/github.sh; github_pr_details "$@"`, "-", repo, n, queue).Output()
		if err != nil {
			t.Fatalf("%s: shell: %v", pr, err)
		}
		t.Logf("%s: %v, shell %v", pr, took.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		got, _ := json.Marshal(d)
		var a, b any
		_ = json.Unmarshal(got, &a)
		if err := json.Unmarshal(sh, &b); err != nil {
			t.Fatalf("%s: shell: %v", pr, err)
		}
		if !reflect.DeepEqual(a, b) {
			for k, v := range b.(map[string]any) {
				if w := a.(map[string]any)[k]; !reflect.DeepEqual(v, w) {
					gj, _ := json.Marshal(w)
					sj, _ := json.Marshal(v)
					t.Errorf("%s: %s:\n go    %.1500s\n shell %.1500s", pr, k, gj, sj)
				}
			}
		}
	}
}
