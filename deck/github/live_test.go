package github

import (
	"context"
	"os"
	"os/exec"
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
// commit>], space separated): PRDetails, fetched (checked against
// github_pr_details's, field for field, before the shell went)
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
		t.Logf("%s: %v", pr, time.Since(start).Round(time.Millisecond))
		if d == nil {
			t.Errorf("%s: no details", pr)
		}
	}
}
