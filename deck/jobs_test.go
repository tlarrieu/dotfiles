package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/transcript"
)

// The Jobs tab: a card for each running, a line for each over, as
// wide as the pane; no key on its pill, ctrl+tab to it, never landed on
func TestJobsTab(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	if m.shownTab() != tabAgent || slices.Contains(m.tabPriority(r), tabJobs) {
		t.Fatalf("landed on %d of %v", m.shownTab(), m.tabPriority(r))
	}
	press(m, "ctrl+tab") // (right after its agent's)
	if m.shownTab() != tabJobs {
		t.Fatalf("ctrl+tab: tab %d", m.shownTab())
	}
	v := ansi.Strip(m.View())
	for _, want := range []string{"Jobs │ " + strings.TrimSpace(pillCount(4)), "╭─ ● Start the Rails server ─", " command · 42m10 ─╮", "Listening on http://127.0.0.1:3000",
		"monitor · 18m left ─╮", "start -> running (ticks=481)", "╰─ … 3 more ─", gAgentRunning + " Rounding review", "subagent · 2m10 · 61k", "Grep round(", "╰─ … 11 more ─",
		"╭─ Over · 2 done, 1 failed ─", "│ " + gFailure + " Run the slow specs", "exit 1"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	for _, width := range []int{20, 34, 60, 120} {
		for _, l := range m.jobsContent(r, width) {
			if w(l) != width {
				t.Errorf("%d wide, not %d: %q", w(l), width, ansi.Strip(l))
			}
		}
	}

	// Its output sent elsewhere: what it runs; a long event: its first lines
	m.crews[r.Session] = transcript.Crew{Tasks: []transcript.Task{{ID: "a", About: "Serve", Command: "serve > log", Started: m.now},
		{ID: "b", About: "Watch", Monitor: true, Started: m.now, Told: 1, Events: []transcript.Event{{At: m.now, Text: strings.Repeat("x\n", 20)}}}}}
	got := ansi.Strip(strings.Join(m.jobsContent(r, 60), "\n"))
	if !strings.Contains(got, "serve > log") || strings.Count(got, "x ") != jobLines {
		t.Errorf("\n%s", got)
	}

	m.crews[r.Session] = transcript.Crew{}
	if m.shownTab() != tabAgent || slices.Contains(m.tabOrder(r), tabJobs) {
		t.Errorf("none: tab %d of %v", m.shownTab(), m.tabOrder(r))
	}
}

// Another tab shown, they're read all the same, each second
func TestJobsRead(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	r := m.selected()
	delete(m.crews, r.Session)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	at := m.now.Add(-time.Minute).UTC().Format(time.RFC3339)
	if err := os.WriteFile(path, []byte(`{"type":"assistant","timestamp":"`+at+`","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"serve"}}]}}
{"type":"user","timestamp":"`+at+`","toolUseResult":{"backgroundTaskId":"b1"},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"Sent"}]}}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	m.where = func(string) (string, string) { return path, "claude" }
	cmd := m.readCrew()
	if cmd == nil || m.readCrew() != nil {
		t.Fatal("not read, or twice at once")
	}
	gen := m.gen
	m.Update(cmd())
	if !m.jobsShown(r) || m.shownTab() != tabMain || m.gen != gen || m.reading[r.Session] {
		t.Errorf("shown %v, tab %d, reading %v", m.jobsShown(r), m.shownTab(), m.reading[r.Session])
	}
	showTab(m, tabAgent)
	if m.readCrew() != nil {
		t.Error("the Agent tab's: read with its transcript")
	}
}

func TestRunSince(t *testing.T) {
	if got := runSince("4194999"); time.Since(got) > time.Minute { // (past pid_max)
		t.Errorf("a process gone: %v", got)
	}
	if !runSince("-").IsZero() || !runSince("").IsZero() {
		t.Error("none known")
	}
}
