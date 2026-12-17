package source

import (
	"os"
	"path/filepath"
	"testing"
)

// A command's output and status (deck run with its subcommand); exiting
// 2: its complaint (stderr) instead; no such command: -1
func TestRun(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "deck")
	t.Setenv("DECK_BIN", bin)
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
case "$*" in
  "track merge-queue --cached") echo records ;;
  "track review-queue") echo records; exit 1 ;;
  "agent list") echo nothing; echo 'agent-list: signed out' >&2; exit 2 ;;
  *) echo "$*"; exit 3 ;;
esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := Run("nothing-of-deck's"); out != nil || code != -1 {
		t.Errorf("no such command: %q %d", out, code)
	}
	for _, c := range []struct {
		script, arg, want string
		code              int
	}{{"merge-queue", "--cached", "records\n", 0}, {"review-queue", "", "records\n", 1},
		{"agent-list", "", "agent-list: signed out\n", 2}} {
		var args []string
		if c.arg != "" {
			args = []string{c.arg}
		}
		if out, code := Run(c.script, args...); string(out) != c.want || code != c.code {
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
