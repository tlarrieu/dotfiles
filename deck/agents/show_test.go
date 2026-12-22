package agents

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Left for deck, taken once; awesome failing (a Lua error too): told; one
// left long ago: not shown
func TestShown(t *testing.T) {
	w := newWorld(t, list)
	awesome := func(body string) {
		_ = os.WriteFile(filepath.Join(w.bin, "awesome-client"), []byte("#!/bin/sh\n"+body), 0o755)
	}
	awesome(`[ "$1" = 'require("deck").show()' ]`)
	if err := Show("s1"); err != nil {
		t.Fatal(err)
	}
	if got, again := TakeShown(), TakeShown(); got != "s1" || again != "" {
		t.Errorf("taken %q, then %q", got, again)
	}
	awesome("echo 'Error: module deck not found'")
	if Show("s1") == nil {
		t.Error("a Lua error: not told")
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(shownFile(), old, old)
	if got := TakeShown(); got != "" {
		t.Errorf("an old one: %q", got)
	}
}
