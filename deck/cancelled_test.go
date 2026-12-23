package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// A prompt whose turn I stopped: told cancelled on its card, still
// once another one's in; its turn gone on since: not
func TestPromptCancelled(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	at := m.now.UTC().Format(time.RFC3339)
	text := ""
	m.logs = map[string]*agentLog{}
	m.where = func(string) (string, string) { return path, "claude" }
	user := func(s string) string {
		return `{"type":"user","timestamp":"` + at + `","message":{"content":[{"type":"text","text":"` + s + `"}]}}` + "\n"
	}
	poll := func(more string) string {
		t.Helper()
		text += more
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		m.pollArmed = false
		m.Update(m.pollTranscript()())
		return ansi.Strip(m.View())
	}
	if v := poll(user("Review it")); strings.Contains(v, "cancelled") {
		t.Fatalf("at work:\n%s", v)
	}
	if v := poll(user("[Request interrupted by user]")); !strings.Contains(v, "Review it · cancelled") ||
		strings.Contains(v, "[Request") {
		t.Errorf("stopped:\n%s", v)
	}
	if v := poll(user("Fix it")); strings.Count(v, "cancelled") != 1 || !strings.Contains(v, gPrompt+" Review it · cancelled") {
		t.Errorf("another since:\n%s", v)
	}
	poll(user("[Request interrupted by user for tool use]"))
	if v := poll(`{"type":"assistant","message":{"content":[{"type":"text","text":"On it again"}]}}` + "\n"); strings.Contains(v, "Fix it · cancelled") {
		t.Errorf("gone on since:\n%s", v)
	}
}

// Live text under a prompt alone: past a rule, as its answer
func TestPromptThenLive(t *testing.T) {
	turn := []string{gPrompt + " Fix it"}
	if got := withLive(turn, []string{"● Back"}); strings.Join(got, "|") != turn[0]+"|"+cardRule+"|● Back" {
		t.Errorf("%q", got)
	}
}

// Told whatever the prompt's length: under it on its card with no room left
func TestCancelledFits(t *testing.T) {
	for _, prompt := range []string{"Short", strings.Repeat("word ", 7), strings.Repeat("word ", 60)} {
		card := cancelledAfter(wrap(strings.TrimSpace(prompt), 36, bold), 36, bold)
		if last := card[len(card)-1]; !strings.HasSuffix(ansi.Strip(last), "cancelled") || w(last) > 36 {
			t.Errorf("on its card: %q", card)
		}
	}
}
