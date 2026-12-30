package github

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestToggleAcked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "acknowledged")
	toggle := func(pr string, ids []string, want string) {
		t.Helper()
		if said, err := toggleAcked(file, pr, ids, nil); err != nil || said != want {
			t.Errorf("%s: %q, %v, want %q", pr, said, err, want)
		}
	}
	kept := func(want string) {
		t.Helper()
		if data, _ := os.ReadFile(file); string(data) != want {
			t.Errorf("kept %q, want %q", data, want)
		}
	}
	toggle("o/r#1\t", nil, "")
	toggle("o/r#1\t", []string{"a", "b"}, "acknowledged 2 0")
	toggle("o/r#2\t", []string{"c"}, "acknowledged 1 0")
	kept("o/r#1\ta\no/r#1\tb\no/r#2\tc\n")
	toggle("o/r#1\t", nil, "unacknowledged 2")
	kept("o/r#2\tc\n")

	var many []string
	for i := range ackedKept {
		many = append(many, fmt.Sprint(i))
	}
	toggle("o/r#3\t", many, fmt.Sprintf("acknowledged %d 0", ackedKept))
	data, _ := os.ReadFile(file)
	if n := strings.Count(string(data), "\n"); n != ackedKept || strings.Contains(string(data), "#2") {
		t.Errorf("%d kept, the oldest first gone: %v", n, !strings.Contains(string(data), "#2"))
	}
}

func TestUnacknowledge(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_ = os.MkdirAll(filepath.Dir(AckedFile()), 0o700)
	if _, err := toggleAcked(AckedFile(), "o/r#1\t", []string{"a", "b"}, []string{"t"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"unacknowledged 3", ""} {
		if said, err := Unacknowledge("o/r", 1); err != nil || said != want {
			t.Errorf("%q, %v, want %q", said, err, want)
		}
	}
}

// Archiving marks what was shown alone: what came since still counts
func TestAcknowledgeUntil(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data": {"repository": {"pullRequest": {
      "reviews": {"nodes": [
        {"id": "r1", "author": {"login": "ada"}, "state": "COMMENTED", "body": "a", "createdAt": "2026-12-01T10:00:00Z", "submittedAt": "2026-12-01T12:00:00Z"},
        {"id": "r2", "author": {"login": "ada"}, "state": "COMMENTED", "body": "b", "createdAt": "2026-12-01T10:00:00Z", "submittedAt": "2026-12-01T14:00:00Z"}]},
      "conversation": {"nodes": []},
      "reviewThreads": {"nodes": [
        {"comments": {"nodes": [{"state": "SUBMITTED"}]}, "latest": {"nodes": [{"id": "t1", "createdAt": "2026-12-01T10:00:00Z", "pullRequestReview": {"submittedAt": "2026-12-01T14:00:00Z"}}]}},
        {"comments": {"nodes": [{"state": "SUBMITTED"}]}, "latest": {"nodes": [{"id": "t2", "createdAt": "2026-12-01T11:00:00Z"}]}},
        {"comments": {"nodes": [{"state": "SUBMITTED"}]}, "latest": {"nodes": [{"id": "t3", "viewerDidAuthor": true, "createdAt": "2026-12-01T15:00:00Z"}]}}]}}}}}`)
	})
	until := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).Unix()
	for i, want := range []string{"acknowledged 1 2", ""} { // again: none forgotten
		env := DetailsEnv{Acked: map[string]bool{}}
		data, _ := os.ReadFile(AckedFile())
		for _, l := range strings.Fields(string(data)) {
			env.Acked[l] = true
		}
		if said, err := c.Acknowledge(context.Background(), env, "o/r", 1, until); err != nil || said != want {
			t.Errorf("%d: %q, %v, want %q", i, said, err, want)
		}
	}
	if data, _ := os.ReadFile(AckedFile()); string(data) != "o/r#1\tr1\no/r#1\tt2\no/r#1\tt3\n" {
		t.Errorf("kept %q", data)
	}
}
