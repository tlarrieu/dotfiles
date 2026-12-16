package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"deck/board"
)

// Details fetched: kept, read back as deck starts (as fetched when
// written: shown, fetched again once stale); a day old: deleted. Not kept
// without a directory (the tests', the demo's)
func TestKept(t *testing.T) {
	m, s := demoModel(t)
	dir := t.TempDir()
	m.keptDir = dir
	s.replies["github_pr_details"] = `{"description": "Kept body", "checks": [], "threads": []}`
	s.replies["linear_issue"] = `{"issue": {"description": "Kept ticket"}, "comments": []}`
	delete(m.details, "pr:acme/api#4127")
	m.cursor = pickKey(t, m, "pr:acme/api#4127")
	drain(m, m.fetchPR(m.selected()))
	drain(m, m.fetchTicketNow("INV-31"))
	for _, name := range []string{"pr_acme_api_4127.json", "linear_INV-31.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("not kept: %v", err)
		}
	}
	old := filepath.Join(dir, "pr_acme_api_1.json")
	if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	day := time.Now().Add(-keptFor)
	_ = os.Chtimes(old, day, day)

	n, _ := demoModel(t)
	clear(n.details)
	clear(n.tickets)
	n.loadKept(dir, map[string]bool{"pr:acme/api#4127": true, board.TicketKey("INV-31"): true, "pr:acme/api#1": true})
	d, tk := n.details["pr:acme/api#4127"], n.tickets["INV-31"]
	if d == nil || d.Description != "Kept body" || d.at.IsZero() || tk == nil || tk.at.IsZero() {
		t.Fatalf("not read back: %+v %+v", d, tk)
	}
	if _, err := os.Stat(old); err == nil || n.details["pr:acme/api#1"] != nil {
		t.Error("a day old: kept")
	}

	m.keptDir = ""
	keep(m.keptDir, "pr:acme/api#2", "{}")
	if _, err := os.Stat(filepath.Join(dir, "pr_acme_api_2.json")); err == nil {
		t.Error("kept without a directory")
	}
}
