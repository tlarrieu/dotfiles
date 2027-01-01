package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Images a day old go, as new ones come
func TestSweepImages(t *testing.T) {
	dir := t.TempDir()
	old, fresh := filepath.Join(dir, "old.png"), filepath.Join(dir, "fresh.png")
	for _, p := range []string{old, fresh} {
		os.WriteFile(p, []byte("x"), 0o600)
	}
	past := time.Now().Add(-imagesKept - time.Hour)
	os.Chtimes(old, past, past)
	sweepImages(dir)
	if _, err := os.Stat(old); err == nil {
		t.Error("old image kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("fresh image gone")
	}
}
