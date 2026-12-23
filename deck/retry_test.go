package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/transcript"
)

// Its agent's request failing, tried again: why, and which try, on its last
// card; got through (or answering since), Thinking again
func TestRetryShown(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	at := m.now.UTC().Format(time.RFC3339)
	text := `{"type":"user","timestamp":"` + at + `","message":{"content":"Review it"}}` + "\n"
	m.logs = map[string]*agentLog{}
	m.where = func(string) (string, string) { return path, "claude" }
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
	if v := poll(""); !strings.Contains(v, thinking) {
		t.Fatalf("at work:\n%s", v)
	}
	v := poll(`{"type":"system","subtype":"api_error","error":{"formatted":"The token is expired"},"retryInMs":9000,"retryAttempt":7,"maxRetries":10,"timestamp":"` + at + `"}` + "\n")
	if !strings.Contains(v, gPrompt+" Review it") || !strings.Contains(v, "The token is expired") || !strings.Contains(v, "Retrying, 7 of 10 ─") || strings.Contains(v, thinking) {
		t.Errorf("failing:\n%s", v)
	}
	if v = poll(`{"type":"api-request"}` + "\n"); !strings.Contains(v, "Retrying, 7 of 10 ─") {
		t.Errorf("nothing told since:\n%s", v)
	}
	m.now = m.now.Add(time.Minute)
	if v = ansi.Strip(m.View()); strings.Contains(v, "Retrying") {
		t.Errorf("no failure since:\n%s", v)
	}
	m.now = m.now.Add(-time.Minute)
	if v = poll(`{"type":"assistant","message":{"content":[{"type":"text","text":"All fine"}]}}` + "\n"); strings.Contains(v, "Retrying") || !strings.Contains(v, "All fine") {
		t.Errorf("through:\n%s", v)
	}
}

// How long it's been at its latest prompt, past thinkingShort: told after
// Thinking, by the second; its prompt long gone from the entries kept,
// still; another prompt: from there
func TestThinkingFor(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabAgent)
	session, start := m.selected().Session, m.now
	m.logs = map[string]*agentLog{}
	read := func(appended bool, entries ...transcript.Entry) {
		m.gotTranscript(transcriptMsg{session: session, size: 1, appended: appended, entries: entries, prompts: promptTexts(entries)})
	}
	told := func(after time.Duration, want string) {
		t.Helper()
		m.now = start.Add(after)
		if v := ansi.Strip(m.View()); !strings.Contains(v, "╰─ "+want+" ─") {
			t.Errorf("%s on, no %q:\n%s", after, want, v)
		}
	}
	read(false, transcript.Entry{Kind: transcript.Prompt, Text: "Review it", At: start})
	told(9*time.Second, thinking)
	told(10*time.Second, thinking+" · 10s")
	told(65*time.Second, thinking+" · 1m 5s")
	for range keepEntries + 1 {
		read(true, transcript.Entry{Kind: transcript.Text, Text: "On it"})
	}
	told(time.Hour+2*time.Minute, thinking+" · 1h 2m 0s")
	read(true, transcript.Entry{Kind: transcript.Prompt, Text: "Fix it", At: start.Add(2 * time.Hour)})
	told(2*time.Hour+12*time.Second, thinking+" · 12s")
	read(true, transcript.Entry{Kind: transcript.Prompt, Text: "No time said"})
	told(3*time.Hour, thinking)
}
