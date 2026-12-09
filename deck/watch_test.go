package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A change in a watched directory reloads once, as it settles, its source
// only
func TestWatch(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	reloads := make(chan string, 10)
	go watch(map[string]string{a: "a", b: "b"}, time.Hour, nil, func(s []string) { reloads <- strings.Join(s, " ") })
	time.Sleep(100 * time.Millisecond)
	for i := 0; i < 3; i++ { // a burst
		if err := os.WriteFile(filepath.Join(a, "queue.tsv"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case got := <-reloads:
		if got != "a" {
			t.Errorf("reloaded %q, want a", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reload")
	}
	select {
	case <-reloads:
		t.Fatal("a burst reloaded twice")
	case <-time.After(500 * time.Millisecond):
	}
}

// A directory missing as watching starts (the agents' one, before any agent
// after login): watched all the same, once made
func TestWatchMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agents")
	reloads := make(chan string, 10)
	go watch(map[string]string{dir: "agents"}, time.Hour, nil, func(s []string) { reloads <- strings.Join(s, " ") })
	time.Sleep(100 * time.Millisecond)
	_ = os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "session"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-reloads:
		if got != "agents" {
			t.Errorf("reloaded %q, want agents", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reload")
	}
}

// Changes on and on (an agent at work): a reload all the same, settleMost
// after the first at most
func TestWatchSettlesAtMost(t *testing.T) {
	dir := t.TempDir()
	reloads := make(chan struct{}, 10)
	go watch(map[string]string{dir: "a"}, time.Hour, nil, func([]string) { reloads <- struct{}{} })
	time.Sleep(100 * time.Millisecond)
	stop := time.After(4 * settleMost)
	tick := time.NewTicker(settleQuiet / 2)
	defer tick.Stop()
	start := time.Now()
	for {
		select {
		case <-tick.C:
			_ = os.WriteFile(filepath.Join(dir, "state"), []byte("x"), 0o644)
			continue
		case <-reloads:
			if d := time.Since(start); d > settleMost+100*time.Millisecond {
				t.Errorf("first reload after %v", d)
			}
		case <-stop:
			t.Fatal("no reload while changes kept coming")
		}
		return
	}
}
