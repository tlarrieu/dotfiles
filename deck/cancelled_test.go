package main

import (
	"deck/glyphs"
	"deck/ui"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A prompt whose turn I stopped: told cancelled on its card, still
// once another one's in; its turn gone on since: not
func TestPromptCancelled(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	at := m.now.UTC().Format(time.RFC3339)
	text := ""
	readsLog(m, path)
	user := func(s string) string {
		return `{"type":"user","timestamp":"` + at + `","message":{"content":[{"type":"text","text":"` + s + `"}]}}` + "\n"
	}
	poll := func(more string) string {
		t.Helper()
		text += more
		putFile(t, path, text)
		return polled(m)
	}
	if v := poll(user("Review it")); strings.Contains(v, "cancelled") {
		t.Fatalf("at work:\n%s", v)
	}
	if v := poll(user("[Request interrupted by user]")); !strings.Contains(v, "Review it · cancelled") ||
		strings.Contains(v, "[Request") {
		t.Errorf("stopped:\n%s", v)
	}
	if v := poll(user("Fix it")); strings.Count(v, "cancelled") != 1 || !strings.Contains(v, glyphs.Prompt+" Review it · cancelled") {
		t.Errorf("another since:\n%s", v)
	}
	poll(user("[Request interrupted by user for tool use]"))
	if v := poll(`{"type":"assistant","message":{"content":[{"type":"text","text":"On it again"}]}}` + "\n"); strings.Contains(v, "Fix it · cancelled") {
		t.Errorf("gone on since:\n%s", v)
	}
}

// Live text under a prompt alone: past a rule, as its answer
func TestPromptThenLive(t *testing.T) {
	turn := []string{glyphs.Prompt + " Fix it"}
	if got := withLive(turn, []string{"\uf5ee Back"}); strings.Join(got, "|") != turn[0]+"|"+ui.CardRule+"|\uf5ee Back" {
		t.Errorf("%q", got)
	}
}
