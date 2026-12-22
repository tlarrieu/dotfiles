package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/transcript"
)

// The subagents' card: while one runs or their agent's at work, those over
// since my prompt alone, five at most; its lines as wide as its card,
// above the input box
func TestCrewCard(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabAgent)
	s := m.selected().Session
	at := func(ago int) time.Time { return m.now.Add(-time.Duration(ago) * time.Second) }
	sub := func(id string, started, last int, state transcript.SubState) transcript.Subagent {
		return transcript.Subagent{ID: id, About: "Look at " + id, Started: at(started), Last: at(last), State: state, Tool: "Read", On: "x.rb", Said: "Fine", Tokens: 61_000}
	}
	card := func(working bool, width int) string {
		t.Helper()
		lines := m.crewCard(s, working, width)
		for _, l := range lines {
			if w(l) != width {
				t.Errorf("%d wide, not %d: %q", w(l), width, ansi.Strip(l))
			}
		}
		return ansi.Strip(strings.Join(lines, "\n"))
	}
	m.crews[s] = transcript.Crew{Prompted: at(200), Subagents: []transcript.Subagent{
		sub("old", 400, 300, transcript.SubDone), sub("one", 130, 40, transcript.SubDone), sub("two", 129, 2, transcript.SubRunning), sub("three", 50, 20, transcript.SubFailed)}}
	got := card(true, 60)
	lines := strings.Split(got, "\n")
	if len(lines) != 5 || !strings.Contains(lines[0], "Subagents · 1 running, 1 done, 1 failed ─") || strings.Contains(got, "old") ||
		!strings.Contains(lines[1], gAgentRunning+" Look at two") || !strings.Contains(lines[1], "Read x.rb") || !strings.Contains(lines[1], "2m09   61k") ||
		!strings.Contains(lines[2], "Look at three") || !strings.Contains(lines[3], gSuccess+" Look at one") || !strings.Contains(lines[3], "Fine") || !strings.Contains(lines[3], "1m30") {
		t.Errorf("\n%s", got)
	}
	card(true, 24)
	card(true, 34)
	v := ansi.Strip(m.View())
	if on, box := strings.Index(v, "Subagents · "), strings.LastIndex(v, "╭"); on < 0 || on > box {
		t.Errorf("not above the box:\n%s", v)
	}
	if card(false, 60) == "" {
		t.Error("one running, its agent's turn over: not shown")
	}

	c := m.crews[s]
	c.Subagents[2].State = transcript.SubDone
	if card(true, 60) == "" || card(false, 60) != "" {
		t.Error("all over: there until its agent's turn is")
	}
	c.Subagents = nil
	for i := range 21 {
		c.Subagents = append(c.Subagents, sub(strconv.Itoa(i), 60, 2, transcript.SubRunning))
	}
	m.crews[s] = c
	if got := card(true, 60); strings.Count(got, "\n") != 6 || !strings.Contains(got, "21 running") || !strings.Contains(got, "\n╰─ … 16 more ─") {
		t.Errorf("many:\n%s", got)
	}
}

// Read with its agent's transcript, whether that one grew or not
func TestCrewRead(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabAgent)
	s := m.selected().Session
	path := filepath.Join(t.TempDir(), "s.jsonl")
	write := func(file, text string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(d time.Duration) string { return m.now.Add(d).UTC().Format(time.RFC3339Nano) }
	write(path, `{"type":"user","timestamp":"`+at(-time.Minute)+`","message":{"content":"Review it"}}`)
	m.logs, m.crews = map[string]*agentLog{}, map[string]transcript.Crew{}
	m.where = func(string) (string, string) { return path, "claude" }
	poll := func() string {
		t.Helper()
		m.pollArmed = false
		cmd := m.pollTranscript()
		if cmd == nil {
			t.Fatal("not read")
		}
		m.Update(cmd())
		return ansi.Strip(m.View())
	}
	if v := poll(); strings.Contains(v, "Subagents") {
		t.Errorf("none yet:\n%s", v)
	}
	kid := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-a1")
	write(kid+".meta.json", `{"description":"Naming review","toolUseId":"toolu_1"}`)
	write(kid+".jsonl", `{"type":"user","isSidechain":true,"timestamp":"`+at(-5*time.Second)+`","message":{"content":"Go"}}`)
	if v := poll(); !strings.Contains(v, "Subagents · 1 running") || !strings.Contains(v, "Naming review") {
		t.Errorf("its transcript unchanged:\n%s", v)
	}
	if len(m.crews[s].Subagents) != 1 {
		t.Errorf("%+v", m.crews[s])
	}
}

func TestStartOf(t *testing.T) {
	if at := startOf(strconv.Itoa(os.Getpid())); time.Since(at) < -2*time.Second || time.Since(at) > 10*time.Minute {
		t.Errorf("mine: %v", at)
	}
	if !startOf("-").IsZero() {
		t.Error("none's")
	}
}
