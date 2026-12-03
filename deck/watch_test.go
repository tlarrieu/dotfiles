package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A change in a watched directory reloads once, as it settles
func TestWatch(t *testing.T) {
	dir := t.TempDir()
	reloads := make(chan struct{}, 10)
	go watch([]string{dir}, time.Hour, func() { reloads <- struct{}{} })
	time.Sleep(100 * time.Millisecond)
	for i := 0; i < 3; i++ { // a burst
		if err := os.WriteFile(filepath.Join(dir, "queue.tsv"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-reloads:
	case <-time.After(2 * time.Second):
		t.Fatal("no reload")
	}
	select {
	case <-reloads:
		t.Fatal("a burst reloaded twice")
	case <-time.After(500 * time.Millisecond):
	}
}
