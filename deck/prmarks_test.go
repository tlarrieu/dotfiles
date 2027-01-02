package main

import (
	"path/filepath"
	"testing"
	"time"
)

// Two deck running: neither's marks are lost, nor brought back once taken off
func TestPRMarksShared(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	file := filepath.Join(t.TempDir(), "deck", "marks")
	first := loadPRMarks(file)
	first.toggle("pr:acme/api#1", now)
	a, b := loadPRMarks(file), loadPRMarks(file)
	a.set("pr:acme/api#2", "app/a.rb", now)
	b.toggle("pr:acme/api#1", now)
	b.set("pr:acme/api#3", "lib/b c.rb", now)
	a.set("pr:acme/api#4", "bad\tname", now)
	a.set("pr:acme/api#5", "old.rb", now.Add(-seenKeep))
	for name, got := range map[string]prMarks{"on disk": loadPRMarks(file), "here": a} {
		if got.on("pr:acme/api#1") || got.get("pr:acme/api#2") != "app/a.rb" || got.get("pr:acme/api#3") != "lib/b c.rb" {
			t.Errorf("%s: %v", name, got.at)
		}
	}
	a.set("pr:acme/api#2", "app/a.rb", now)
	if got := loadPRMarks(file); len(got.at) != 2 {
		t.Errorf("kept: %v", got.at)
	}
}
