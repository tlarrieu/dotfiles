package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"deck/transcript"
)

// Told on the row and the Agent tab, no card in it; not finished ones, nor
// commands
func TestSubagentsMark(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	r := m.selected()
	marks := func() string { return m.marks(r, false, plainly, 0) }
	r.Subagents = 5 // as its hooks tell, behind
	if !strings.Contains(marks(), gSubagents+" 2") {
		t.Errorf("marks %q", marks())
	}
	v := screen(m)
	wantIn(t, v, gSubagents+" Agent │ ")
	if strings.Contains(v, "Rounding review") {
		t.Errorf("a card still:\n%s", v)
	}
	m.jobsStopped(r.Session, []string{"a", "b"})
	if strings.Contains(marks(), gSubagents) || strings.Contains(screen(m), gSubagents) {
		t.Error("commands alone: told as subagents")
	}
	press(m, "j")
	if !strings.Contains(marks(), gSubagents+" 5") {
		t.Errorf("not selected: %q", marks())
	}
}

// Read with its agent's transcript, grown or not.
func TestCrewRead(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	s := m.selected().Session
	path := filepath.Join(t.TempDir(), "s.jsonl")
	write := func(file, text string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		putFile(t, file, text+"\n")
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
		return screen(m)
	}
	if v := poll(); strings.Contains(v, gSubagents) {
		t.Errorf("none yet:\n%s", v)
	}
	kid := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-a1")
	write(kid+".meta.json", `{"description":"Naming review","toolUseId":"toolu_1"}`)
	write(kid+".jsonl", `{"type":"user","isSidechain":true,"timestamp":"`+at(-5*time.Second)+`","message":{"content":"Go"}}`)
	if v := poll(); !strings.Contains(v, gSubagents+" Agent") {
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
