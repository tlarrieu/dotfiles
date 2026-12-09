package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A shell function, a script hung (a child of theirs too): stopped past
// their limit, told so, not waited on for ever
func TestLimits(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, lib := range []string{"github", "sentry", "linear"} {
		_ = os.WriteFile(filepath.Join(dir, "lib", lib+".sh"), nil, 0o644)
	}
	_ = os.WriteFile(filepath.Join(dir, "lib", "agents.sh"), []byte("hang() { sleep 30 & wait; }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "tracker"), []byte("#!/bin/sh\necho partial\nsleep 30\n"), 0o755)
	t.Setenv("DECK_SCRIPTS", dir)
	was, wasRun := shellLimit, runLimit
	shellLimit, runLimit = 200*time.Millisecond, 200*time.Millisecond
	defer func() { shellLimit, runLimit = was, wasRun }()

	start := time.Now()
	_, err := Shell("hang")
	if err == nil || !strings.Contains(err.Error(), "hang took over") || time.Since(start) > 3*time.Second {
		t.Errorf("Shell: %v after %s", err, time.Since(start))
	}
	start = time.Now()
	if _, code := Run("tracker"); code == 0 || time.Since(start) > 3*time.Second {
		t.Errorf("Run: exit %d after %s", code, time.Since(start))
	}
}
