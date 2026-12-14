package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// i on a row with an agent: its prompt inline, in its Agent tab (no
// dialog, no heading), its keys in the bottom bar; sent, a turn pending,
// gone once its transcript has it. Waiting on me, gone: not opened; at
// work: opened, sent queued
func TestPromptInline(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api") // the agent's row
	for _, busy := range []string{"waiting on you", "gone"} {
		s.replies["agent_free"] = "!" + busy
		press(m, "i")
		if m.ask != nil || !strings.Contains(m.note, "The agent is "+busy) {
			t.Fatalf("%s: prompted: %q", busy, m.note)
		}
	}
	s.replies["agent_free"] = ""
	showTab(m, tabDiff) // (another tab: the Agent tab shown for it)
	press(m, "i")
	if m.ask == nil || !m.ask.pane || m.shownTab() != tabAgent {
		t.Fatalf("not inline: %+v, tab %d", m.ask, m.shownTab())
	}
	v := ansi.Strip(m.View())
	lines := strings.Split(v, "\n")
	if strings.Contains(v, "Prompt for the agent") || !strings.Contains(v, "❯ a prompt, or /skill") ||
		!strings.Contains(lines[len(lines)-1], "enter send") || !strings.Contains(v, "Investigate flaky checkout spec") {
		t.Fatalf("its prompt, in its Agent tab, the list beside:\n%s", v)
	}
	typed(m, "hello there")
	press(m, "enter")
	if s.last(s.called) != "agent_send 1 hello there" || m.ask != nil {
		t.Fatalf("called %q", s.called)
	}
	if len(m.syncing) != 0 { // (its row held while sending, free after)
		t.Errorf("its row still loading: %v", m.syncing)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "❯ hello there") || !strings.Contains(v, "╭─ sending ─") {
		t.Errorf("no turn pending:\n%s", v)
	}
	m.promptsRead("1", 1, false) // (its transcript: the prompt read)
	if v := ansi.Strip(m.View()); strings.Contains(v, "sending") {
		t.Errorf("pending still, read:\n%s", v)
	}
	// At work: sent all the same, queued
	s.replies["agent_free"] = "!still working"
	press(m, "i")
	typed(m, "then this")
	press(m, "enter")
	if s.last(s.called) != "agent_send 1 then this" || !strings.Contains(ansi.Strip(m.View()), "queued, for after its turn") {
		t.Errorf("at work: not queued: %q", s.called)
	}
}

// esc: closed, what's typed kept as a draft (on the row, in the Agent
// tab), back in it on i; sending fails: kept too. Nothing typed: none
func TestPromptDraft(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m.draftsDir = t.TempDir()
	pick(t, m, "api")
	r := m.selected()
	press(m, "i")
	typed(m, "half a thought")
	press(m, "esc")
	if m.ask != nil || m.drafts["1"].Text != "half a thought" || !strings.Contains(rowShown(m, r.Key), gDraftComment) {
		t.Fatalf("no draft kept: %+v", m.drafts)
	}
	if data, _ := os.ReadFile(filepath.Join(m.draftsDir, "1")); !strings.Contains(string(data), "half a thought") {
		t.Errorf("not on disk: %q", data)
	}
	if v := ansi.Strip(m.View()); !regexp.MustCompile("❯ half a thought +"+gDraftComment+" draft").MatchString(v) || !strings.Contains(v, "i edit the draft") {
		t.Errorf("no draft in its Agent tab:\n%s", v)
	}
	press(m, "i")
	if m.ask == nil || m.ask.input.Value() != "half a thought" || strings.Contains(ansi.Strip(m.View()), "edit the draft") {
		t.Fatal("its draft not back in it")
	}
	// Not sent: back as a draft, said so
	sh := m.sh
	m.sh = func(fn string, args ...string) (string, error) {
		if fn == "agent_send" {
			return "", errors.New("no terminal")
		}
		return sh(fn, args...)
	}
	typed(m, ", whole")
	press(m, "enter")
	if m.drafts["1"].Text != "half a thought, whole" || !m.noteFailed || strings.Contains(ansi.Strip(m.View()), "sending") {
		t.Fatalf("not kept, failing: %+v, %q", m.drafts, m.note)
	}
	if len(m.syncing) != 0 {
		t.Errorf("its row still loading, failed: %v", m.syncing)
	}
	m.sh = sh
	press(m, "i", "enter") // sent: gone
	if _, ok := m.drafts["1"]; ok || strings.Contains(rowShown(m, r.Key), gDraftComment) {
		t.Error("draft kept, sent")
	}
	if _, err := os.Stat(filepath.Join(m.draftsDir, "1")); err == nil {
		t.Error("draft still on disk, sent")
	}
	press(m, "i", "esc") // nothing typed: none
	if _, ok := m.drafts["1"]; ok {
		t.Error("an empty draft")
	}
	// On disk: read back, those of agents gone dropped
	runtime := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	_ = os.MkdirAll(filepath.Join(runtime, "agents"), 0o755)
	_ = os.WriteFile(filepath.Join(runtime, "agents", "7"), []byte("x"), 0o644)
	m.keepDraft("7", promptDraft{Text: "kept"})
	m.keepDraft("8", promptDraft{Text: "gone"})
	if got := loadDrafts(m.draftsDir); len(got) != 1 || got["7"].Text != "kept" {
		t.Errorf("read back: %+v", got)
	}
}

// Its skills: none until / is typed, then over the transcript, right above
// the prompt (the transcript where it was, nothing kept for them)
func TestPromptInlineSkills(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	s.replies["harness_do"] = "approve\tApprove a pull request\nopen\tMark a draft ready"
	pick(t, m, "api")
	press(m, "i")
	before := strings.Split(ansi.Strip(m.View()), "\n")
	if strings.Contains(strings.Join(before, "\n"), "/approve") {
		t.Fatal("skills listed, nothing typed")
	}
	press(m, "/")
	after := strings.Split(ansi.Strip(m.View()), "\n")
	at := -1
	for i, l := range after {
		if strings.Contains(l, "/approve") {
			at = i
		}
	}
	if at < 0 || !strings.Contains(after[at+1], "/open") || !strings.Contains(after[at+4], "❯ /") {
		t.Fatalf("skills not right above the prompt:\n%s", strings.Join(after, "\n"))
	}
	if after[2] != before[2] || len(after) != len(before) {
		t.Errorf("the pane moved:\n%s", strings.Join(after, "\n"))
	}
	press(m, "enter")
	if s.last(s.called) != "agent_send 1 /approve" {
		t.Errorf("called %q", s.called)
	}
}

// A window too narrow for the split: i, the details full for the prompt;
// closed, back to the list. Keys, clicks: the prompt's, the rows kept;
// pgup, the transcript scrolled
func TestPromptInlineNarrow(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: splitMin - 1, Height: 30})
	pick(t, m, "api")
	at := m.cursor
	press(m, "i")
	if !m.full() || m.ask == nil {
		t.Fatal("narrow: not full")
	}
	press(m, "j", "k", "tab")
	if m.cursor != at || !m.full() || m.ask.input.Value() != "jk" {
		t.Fatalf("keys not the prompt's: cursor %d, full %v, %q", m.cursor, m.full(), m.ask.input.Value())
	}
	press(m, "pgup")
	if m.scroll == 0 {
		t.Error("pgup: the transcript not scrolled")
	}
	press(m, "esc")
	if m.full() || m.ask != nil {
		t.Error("closed: not back to the list")
	}
}

// Its agent at work: what it does, under all else (a prompt pending, a
// draft: above it)
func TestWorkingLast(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	s.replies["agent_free"] = "!still working"
	m.selected().Agent = "running"
	press(m, "i")
	typed(m, "after that")
	press(m, "enter")
	v := ansi.Strip(m.View())
	sent, working := strings.Index(v, "❯ after that"), strings.Index(v, "thinking…")
	if sent < 0 || working < 0 || working < sent {
		t.Errorf("not at work under the prompt pending (%d, %d):\n%s", sent, working, v)
	}
}
