package main

import (
	"deck/agentd/wire"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/turns"
	"deck/ui"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An agent's request failing and tried again shows why, and which try, on
// its last card; once it gets through, or answers, Thinking shows again.
func TestRetryShown(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	at := m.now.UTC().Format(time.RFC3339)
	text := `{"type":"user","timestamp":"` + at + `","message":{"content":"Review it"}}` + "\n"
	readsLog(m, path)
	poll := func(more string) string {
		t.Helper()
		text += more
		putFile(t, path, text)
		return polled(m)
	}
	if v := poll(""); !strings.Contains(v, thinking) {
		t.Fatalf("at work:\n%s", v)
	}
	v := poll(`{"type":"system","subtype":"api_error","error":{"formatted":"The token is expired"},"retryInMs":9000,"retryAttempt":7,"maxRetries":10,"timestamp":"` + at + `"}` + "\n")
	if !strings.Contains(v, glyphs.Prompt+" Review it") || !strings.Contains(v, "The token is expired") || !strings.Contains(v, "Retrying, 7 of 10 ─") || strings.Contains(v, thinking) {
		t.Errorf("failing:\n%s", v)
	}
	if v = poll(`{"type":"api-request"}` + "\n"); !strings.Contains(v, "Retrying, 7 of 10 ─") {
		t.Errorf("nothing told since:\n%s", v)
	}
	m.now = m.now.Add(time.Minute)
	if v = screen(m); strings.Contains(v, "Retrying") {
		t.Errorf("no failure since:\n%s", v)
	}
	m.now = m.now.Add(-time.Minute)
	if v = poll(`{"type":"assistant","message":{"content":[{"type":"text","text":"All fine"}]}}` + "\n"); strings.Contains(v, "Retrying") || !strings.Contains(v, "All fine") {
		t.Errorf("through:\n%s", v)
	}
}

// It keeps counting though the prompt is gone from the entries kept
func TestThinkingFor(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	session, start := m.selected().Session, m.now
	m.logs = map[string]*agentLog{}
	read := func(appended bool, entries ...transcript.Entry) {
		m.gotTranscript(transcriptMsg{session: session, size: 1, appended: appended, entries: entries, prompts: promptTexts(entries)})
	}
	told := func(after time.Duration, want string) {
		t.Helper()
		m.now = start.Add(after)
		if v := screen(m); !strings.Contains(v, "╰─ "+want+" ─") {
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

// The tokens its turn took so far, read as they come; too narrow: left out
func TestThinkingTokens(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	readsLog(m, path)
	text := `{"type":"user","timestamp":"` + m.now.Add(-time.Minute).UTC().Format(time.RFC3339) + `","message":{"content":"Review it"}}` + "\n"
	for i, want := range []string{thinking + " · 1m 0s · 12.4k tokens ─", thinking + " · 1m 0s · 24.8k tokens ─"} {
		text += `{"type":"assistant","message":{"id":"` + itoa(i) + `","usage":{"output_tokens":12400},"content":[{"type":"thinking"}]}}` + "\n"
		putFile(t, path, text)
		if v := polled(m); !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	label := m.thinkingLabel(m.now.Add(-time.Minute), 12_000)
	for width, want := range map[int]string{60: label, 30: thinking + " · 1m 0s", 18: thinking} {
		if foot := m.workingCard([]string{"x"}, label, width)[2]; ui.Width(foot) != width || !strings.Contains(plainText([]string{foot}), "╰─ "+want+" ") {
			t.Errorf("%d wide: %q", width, foot)
		}
	}
}

// A turn over tells what it took on its card's foot, no more Thinking; those
// before it too; one with no answer, nothing. Too narrow: the time alone
func TestTurnTook(t *testing.T) {
	m, _ := demoOn(t, "pr:acme/api#4127", tabAgent)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	readsLog(m, path)
	start := m.now.Add(-time.Hour).Truncate(time.Second)
	at := func(s int) string { return start.Add(time.Duration(s) * time.Second).UTC().Format(time.RFC3339) }
	prompt := func(s int, text string) string {
		return `{"type":"user","timestamp":"` + at(s) + `","message":{"content":"` + text + `"}}` + "\n"
	}
	answer := func(s int, id, tokens, text string) string {
		return `{"type":"assistant","timestamp":"` + at(s) + `","message":{"id":"` + id + `","usage":{"output_tokens":` + tokens + `},"content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	text := prompt(0, "Review it") + answer(30, "a", "400", "Reading") + answer(65, "b", "12000", "All fine") +
		prompt(100, "Never mind") + prompt(200, "Fix it") + answer(204, "c", "90", "On it")
	putFile(t, path, text)
	m.selected().Agent = "running"
	if v := polled(m); !strings.Contains(v, "╰─ 1m 5s · 12.4k tokens ─") || !strings.Contains(v, thinking) || strings.Contains(v, "╰─ 4s") {
		t.Errorf("at work:\n%s", v)
	}
	m.selected().Agent = "idle"
	putFile(t, path, text+answer(210, "d", "10", "Fixed")) // read on its own, counted on from the rest
	v := polled(m)
	if !strings.Contains(v, "╰─ 10s · 100 tokens ─") || strings.Contains(v, thinking) || strings.Count(v, " tokens ─") != 2 {
		t.Errorf("over:\n%s", v)
	}
	m.selected().Agent, m.drawn = "attention", false
	if v := screen(m); strings.Contains(v, "╰─ 10s") || !strings.Contains(v, "╰─ 1m 5s") {
		t.Errorf("waiting for me, not over:\n%s", v)
	}
	m.selected().Agent = "idle"
	entries := m.logs[m.selected().Session].entries
	cards, _, last := turns.Draw(entries, 18, turns.View{})
	if foot := plainText(last[len(last)-1:]); !strings.Contains(foot, "╰─ 10s ─") || ui.Width(foot) != 18 || !strings.Contains(plainText(cards), "╰─ 1m 5s ─") {
		t.Errorf("narrow: %q", foot)
	}
	if _, _, last = turns.Draw(entries[len(entries)-1:], 60, turns.View{Asked: start}); !strings.Contains(plainText(last), "╰─ 3m 30s · 100 tokens ─") {
		t.Errorf("its prompt let go of:\n%s", plainText(last))
	}
	woken := `{"type":"user","timestamp":"` + at(3800) + `","message":{"content":"<task-notification>over</task-notification>"}}` + "\n"
	putFile(t, path, text+answer(210, "d", "10", "Fixed")+woken)
	polled(m)
	putFile(t, path, text+answer(210, "d", "10", "Fixed")+woken+answer(3805, "e", "5", "All of it"))
	if v := polled(m); !strings.Contains(v, "╰─ 15s · 105 tokens ─") {
		t.Errorf("gone on once woken, its wait left out:\n%s", v)
	}
}

// ctrl+c's hint while it would cancel the turn: a daemon's agent, no box
// open
func TestCancelHint(t *testing.T) {
	m, _, l := liveModel(t)
	m.selected().Agent = "running"
	hinted := func() bool { return strings.Contains(screen(m), thinking+cancelHint) }
	events(m, l, wire.Event{Kind: wire.State, State: "running"})
	if !hinted() {
		t.Errorf("at work, no hint:\n%s", screen(m))
	}
	press(m, "i")
	if hinted() {
		t.Error("a prompt open: ctrl+c discards it")
	}
	press(m, "ctrl+c")
	m.live = nil
	if hinted() {
		t.Error("in a terminal: ctrl+c does nothing")
	}
}

// It glows with the label, in grey, at half its strength; a frame reused too
func TestCancelHintGlow(t *testing.T) {
	m := glowingModel(t)
	tones := theme.GlowTones
	theme.GlowTones = map[string]string{"": "#f0f0f0"}
	t.Cleanup(func() { theme.GlowTones = tones })
	m.View()
	at := time.Now().Truncate(theme.GlowPeriod)
	seen := map[string]bool{}
	for i := range 5 {
		now := at.Add(time.Duration(i) * 200 * time.Millisecond)
		m.Update(glowMsg(now))
		grey := theme.Blend(theme.Blend("#f0f0f0", theme.GlowFrom, theme.GlowFaint), theme.GlowFrom, theme.GlowAt(now))
		if v := m.View(); !strings.Contains(v, m.thinkingStyle().Render(m.pulse.label)+theme.Fg(grey).Render(cancelHint)) {
			t.Fatalf("frame %d: not in %s", i, grey)
		}
		seen[grey] = true
	}
	if len(seen) < 4 {
		t.Errorf("hardly glowing: %v", seen)
	}
}
