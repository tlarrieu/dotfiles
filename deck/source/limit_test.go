package source

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A script hung (a child of its too): stopped past its limit, not waited
// on for ever
func TestLimits(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "tracker"), []byte("#!/bin/sh\necho partial\nsleep 30\n"), 0o755)
	t.Setenv("DECK_SCRIPTS", dir)
	was := runLimit
	runLimit = 200 * time.Millisecond
	defer func() { runLimit = was }()

	start := time.Now()
	if _, code := Run("tracker"); code == 0 || time.Since(start) > 3*time.Second {
		t.Errorf("Run: exit %d after %s", code, time.Since(start))
	}
}
