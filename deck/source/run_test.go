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
