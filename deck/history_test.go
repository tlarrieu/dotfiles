package main

import (
	"path/filepath"
	"strings"
	"testing"

	"deck/source"
	"deck/transcript"
)

// Then back to what I was typing; each comes back as I left it
func TestPromptHistory(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "api")
	session := m.selected().Session
	entries := []transcript.Entry{}
	for _, p := range []string{"first\nits second line", "/approve 12", "/approve 12", "! git status", "see [Image #1], then [Image #2] fix it", "[Image #1]"} {
		entries = append(entries, transcript.Entry{Kind: transcript.Prompt, Text: p})
	}
	m.logs[session].typed = typedPrompts(promptTexts(entries), nil)
	m.pending[session] = []pendingPrompt{{id: 1, text: "queued one", queued: true}}
	s.replies["harness_do"] = "approve\tApprove a pull request"
	open := func() { t.Helper(); press(m, "i"); m.ask.skills = []skill{{name: "approve"}} }
	is := func(want string) {
		t.Helper()
		if got := m.ask.marked(m.ask.input.Value()); got != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	open()
	typed(m, "half")
	press(m, "ctrl+n")
	is("half")
	for _, want := range []string{"queued one", "see, then fix it", "! git status", "/approve 12", "first\nits second line", "first\nits second line"} {
		press(m, "ctrl+p")
		is(want)
	}
	press(m, "ctrl+n") // past the slash command: no skills in the way
	is("/approve 12")
	press(m, "ctrl+n")
	if is("! git status"); !m.ask.bash {
		t.Error("not a shell command")
	}
	typed(m, " -s")
	press(m, "ctrl+n", "ctrl+n", "ctrl+n")
	if is("half"); m.ask.bash {
		t.Error("a shell command still")
	}
	press(m, "ctrl+p", "ctrl+p", "ctrl+p")
	is("! git status -s")

	press(m, "esc")
	if got := m.drafts[session].Text; got != "! git status -s" {
		t.Errorf("changed, closed: draft %q", got)
	}
	open()
	press(m, "ctrl+p", "esc")
	if got := m.drafts[session].Text; got != "! git status -s" {
		t.Errorf("as sent, closed: draft %q", got)
	}

	open()
	press(m, "ctrl+p", "enter")
	if got := s.last(s.called); got != "agent_prompt "+session+" queued one" {
		t.Errorf("called %q", got)
	}
}

// Its list closed, so that ctrl+p moves on to the one before
func TestHistorySkills(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	log := m.logs[m.selected().Session]
	log.typed = []string{"before", "/approve"}
	press(m, "i")
	m.ask.skills = []skill{{name: "approve", description: "Approve it"}, {name: "approve-all"}}
	press(m, "ctrl+p")
	if v := screen(m); m.ask.input.Value() != "/approve" || strings.Contains(v, "/approve-all") {
		t.Fatalf("%q, or its skills listed:\n%s", m.ask.input.Value(), v)
	}
	press(m, "ctrl+p")
	if got := m.ask.input.Value(); got != "before" {
		t.Errorf("before it: %q", got)
	}
	press(m, "ctrl+n", "ctrl+n")
	typed(m, "/app")
	press(m, "ctrl+n")
	if m.ask.sel != 1 || m.ask.input.Value() != "/app" {
		t.Errorf("listed: picked %d, %q", m.ask.sel, m.ask.input.Value())
	}
	m.ask, m.drafts = nil, map[string]promptDraft{}
	log.typed = nil
	press(m, "i")
	typed(m, "new")
	press(m, "ctrl+p")
	if got := m.ask.input.Value(); got != "new" {
		t.Errorf("no history: %q", got)
	}
}

// A script's prompts are not mine to go back to.
func TestTypedPrompts(t *testing.T) {
	told := map[string]string{source.PromptKey("Push it, then resolve"): "agent-pr: push"}
	if got := typedPrompts([]readPrompt{{text: "mine"}, {text: "Push it,\nthen resolve"}, {text: "mine too"}}, told); strings.Join(got, "|") != "mine|mine too" {
		t.Errorf("%q", got)
	}
}

// History is read from the agent's transcript, more as it grows; one with a
// tab is kept untouched, as sent.
func TestHistoryRead(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	showTab(m, tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	readsLog(m, path)
	text := ""
	for _, p := range []string{`one`, `a\tb`} {
		text += `{"type":"user","message":{"content":"` + p + `"}}` + "\n"
		putFile(t, path, text)
		m.pollArmed = false
		m.Update(m.pollTranscript()())
	}
	if got := m.logs[m.selected().Session].typed; strings.Join(got, "|") != "one|a\tb" {
		t.Fatalf("read: %q", got)
	}
	press(m, "i", "ctrl+p")
	if !m.ask.recalled() {
		t.Errorf("%q: changed", m.ask.input.Value())
	}
	press(m, "ctrl+p")
	if got := m.ask.input.Value(); got != "one" {
		t.Errorf("before it: %q", got)
	}
}
