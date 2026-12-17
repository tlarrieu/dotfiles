package github

import (
	"context"
	"os"
	"os/exec"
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
