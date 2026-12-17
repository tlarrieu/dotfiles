package source

import (
	"os"
	"path/filepath"
	"testing"
)

// A script's output and status; exiting 2: its complaint (stderr) instead
func TestRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DECK_SCRIPTS", dir)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("fine", "echo records\n")
	write("stale", "echo records; exit 1\n")
	write("out", "echo nothing; echo 'out: signed out' >&2; exit 2\n")
	for _, c := range []struct {
		script, want string
		code         int
	}{{"fine", "records\n", 0}, {"stale", "records\n", 1}, {"out", "out: signed out\n", 2}} {
		if out, code := Run(c.script); string(out) != c.want || code != c.code {
			t.Errorf("%s: %q %d, want %q %d", c.script, out, code, c.want, c.code)
		}
	}
}

// Why a tracker's last refresh failed: its .stale's first line; none
// told (an empty one, none at all, not a tracker): ""
func TestStaleWhy(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := filepath.Join(state, "linear", "projects")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if why := StaleWhy("linear-projects"); why != "" {
		t.Errorf("none: %q", why)
	}
	if err := os.WriteFile(filepath.Join(dir, ".stale"), []byte("timed out · retrying\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := StaleWhy("linear-projects"); why != "timed out · retrying" {
		t.Errorf("told: %q", why)
	}
	if why := StaleWhy("agent-list"); why != "" {
		t.Errorf("not a tracker: %q", why)
	}
}

// Records written as the trackers print them, read back as written
func TestRecordsWritten(t *testing.T) {
	out := Header("repo", "title", "url") + "\n" + Line("o/r", "Fix\tthe\nbug\r", "-") + "\n"
	if out != "#repo\ttitle\turl\no/r\tFix the bug \t-\n" {
		t.Fatalf("%q", out)
	}
	recs := Parse([]byte(out))
	if len(recs) != 1 || recs[0].Get("title") != "Fix the bug " || recs[0].Has("url") {
		t.Errorf("%+v", recs)
	}
}
