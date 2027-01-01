package main

import (
	"deck/glyphs"
	"deck/transcript"
	"deck/ui"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The Jobs tab: a card per running job, a line per finished one. In the Agent
// one's place once asked for, never landed on.
func TestJobsTab(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	if m.shownTab() != tabAgent || slices.Contains(m.tabPriority(r), tabJobs) {
		t.Fatalf("landed on %d of %v", m.shownTab(), m.tabPriority(r))
	}
	if v := screen(m); !strings.Contains(v, " Agent"+glyphs.CapRight+ui.PillCount(4)+glyphs.CapRight) {
		t.Errorf("its jobs not counted on the card alone:\n%s", v)
	}
	for _, c := range []struct {
		key string
		tab int
	}{{"$", tabJobs}, {"$", tabAgent}, {"1", tabMain}, {"$", tabAgent}, {"$", tabJobs}, {"1", tabMain}, {"$", tabJobs},
		{"ctrl+tab", tabMain}, {"ctrl+shift+tab", tabJobs}} {
		press(m, c.key)
		if m.shownTab() != c.tab || slices.Contains(m.tabOrder(r), tabAgent) == slices.Contains(m.tabOrder(r), tabJobs) {
			t.Fatalf("%s: on %d, want %d of %v", c.key, m.shownTab(), c.tab, m.tabOrder(r))
		}
	}
	press(m, "j", "k")
	if m.shownTab() != tabAgent {
		t.Fatalf("back on it: %d", m.shownTab())
	}
	for _, want := range []int{tabJobs, tabAgent, tabJobs} { // its pill, clicked again
		_ = m.View()
		listW, _ := m.panes()
		i := slices.IndexFunc(m.tabSpots, func(s ui.TabSpot) bool { return agentSide(s.Tab) })
		m.Update(tea.MouseMsg{X: listW + detailInset + m.tabSpots[i].X, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if m.shownTab() != want {
			t.Fatalf("clicked: on %d, want %d", m.shownTab(), want)
		}
	}
	v := screen(m)
	wantIn(t, v, " Agent"+glyphs.CapRight+ui.PillCount(4)+glyphs.CapRight, "╭─ ● Start the Rails server ─", " command · 42m10 ─╮", "Listening on http://127.0.0.1:3000",
		"monitor · 18m left ─╮", "start -> running (ticks=481)", "╰─ … 3 more ─", gAgentRunning+" Rounding review", "subagent · 2m10 · 61k", "Grep round(", "╰─ … 11 more ─",
		"╭─ Over · 2 done, 1 failed ─", "│ "+glyphs.Failure+" Run the slow specs", "exit 1")
	for _, width := range []int{20, 34, 60, 120} {
		for _, l := range m.jobsContent(r, width) {
			if ui.Width(l) != width {
				t.Errorf("%d wide, not %d: %q", ui.Width(l), width, ansi.Strip(l))
			}
		}
	}

	// Its output sent elsewhere; a long event shows its first lines.
	m.crews[r.Session] = transcript.Crew{Tasks: []transcript.Task{{ID: "a", About: "Serve", Command: "serve > log", Started: m.now},
		{ID: "b", About: "Watch", Monitor: true, Started: m.now, Told: 1, Events: []transcript.Event{{At: m.now, Text: strings.Repeat("x\n", 20)}}}}}
	got := plainText(m.jobsContent(r, 60))
	if !strings.Contains(got, "serve > log") || strings.Count(got, "x ") != jobLines {
		t.Errorf("\n%s", got)
	}

	m.crews[r.Session] = transcript.Crew{}
	if m.shownTab() != tabAgent || slices.Contains(m.tabOrder(r), tabJobs) {
		t.Errorf("none: tab %d of %v", m.shownTab(), m.tabOrder(r))
	}
}

// x on the Jobs tab: stops them once confirmed, then clears them, for good
func TestStopJobs(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	m.clearedFile = filepath.Join(t.TempDir(), "deck", "cleared.json")
	press(m, "$", "x")
	if m.confirm == nil || !strings.Contains(screen(m), "stop the 4 jobs") || !strings.Contains(screen(m), "and 1 more") && !strings.Contains(screen(m), "Start the Rails server") {
		t.Fatalf("not asked:\n%s", screen(m))
	}
	press(m, "n")
	if s.lastOf("agent_stop_jobs") != "" {
		t.Fatal("stopped unasked")
	}
	was := m.crews[r.Session]
	press(m, "x", "y")
	if got := strings.Fields(s.lastOf("agent_stop_jobs")); len(got) != 6 || got[1] != "2" || s.lastOf("agent_stop") != "" {
		t.Fatalf("called %q", s.called)
	}
	if running, over := m.jobs(r.Session); len(running) != 0 || len(over) != 7 || m.shownTab() != tabJobs || was.Tasks[0].State != transcript.SubRunning {
		t.Fatalf("not at once: %d running, %d over", len(running), len(over))
	}
	wantIn(t, screen(m), "4 stopped · x: clear")

	press(m, "x")
	if m.confirm != nil || m.jobsShown(r) || m.shownTab() != tabAgent {
		t.Fatalf("not cleared: tab %d", m.shownTab())
	}
	if again := loadCleared(m.clearedFile); again[r.Session].IsZero() {
		t.Error("back once deck starts again")
	}
	press(m, "x") // the Agent tab's: the agent itself
	if m.confirm == nil || !strings.Contains(screen(m), "close agent") {
		t.Error("x on the Agent tab: not the agent's")
	}
	press(m, "n")
	m.crews[r.Session] = transcript.Crew{Tasks: append(slices.Clone(m.crews[r.Session].Tasks), transcript.Task{ID: "new", About: "Serve", Started: m.now})}
	if running, over := m.jobs(r.Session); !m.jobsShown(r) || len(running) != 1 || len(over) != 0 {
		t.Errorf("a new one: %d running, %d over", len(running), len(over))
	}

	s.replies["agent_stop_jobs"] = "!gone"
	press(m, "$", "x", "y")
	if len(s.failed) == 0 {
		t.Error("a failure not told")
	}
}

// Jobs are read every second, even from another tab.
func TestJobsRead(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabMain)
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
	if got := runSince("4194999"); time.Since(got) > time.Minute {
		t.Errorf("a process gone: %v", got)
	}
	if !runSince("-").IsZero() || !runSince("").IsZero() {
		t.Error("none known")
	}
}
