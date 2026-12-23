package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/board"
	"deck/transcript"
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
	if strings.Contains(v, "Prompt for the agent") || !strings.Contains(v, gAgents+"  a prompt, or /skill") ||
		strings.Contains(lines[len(lines)-1], "enter") /* (no keys under it) */ || !strings.Contains(v, "Investigate flaky checkout spec") {
		t.Fatalf("its prompt, in its Agent tab, the list beside:\n%s", v)
	}
	typed(m, "hello there")
	press(m, "enter")
	if s.last(s.called) != "agent_prompt 1 hello there" || m.ask != nil {
		t.Fatalf("called %q", s.called)
	}
	if len(m.syncing) != 0 { // (its row held while sending, free after)
		t.Errorf("its row still loading: %v", m.syncing)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, gPrompt+" hello there") || !strings.Contains(v, "╭─ sending ─") {
		t.Errorf("no turn pending:\n%s", v)
	}
	m.promptsRead("1", []readPrompt{{text: "hello there"}}) // (its transcript: the prompt read)
	if v := ansi.Strip(m.View()); strings.Contains(v, "sending") {
		t.Errorf("pending still, read:\n%s", v)
	}
	// At work: sent all the same, queued
	s.replies["agent_free"] = "!still working"
	press(m, "i")
	typed(m, "then this")
	press(m, "enter")
	if s.last(s.called) != "agent_prompt 1 then this" || !strings.Contains(ansi.Strip(m.View()), gPromptQueued+" queued") {
		t.Errorf("at work: not queued: %q", s.called)
	}
}

// esc: closed, what's typed kept as a draft (on the row, in the Agent
// tab), back in it on i; sending fails: kept too. Nothing typed: none
func TestPromptDraft(t *testing.T) {
	m, s := demoModel(t)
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
	if v := ansi.Strip(m.View()); !regexp.MustCompile(`│ ` + gAgents + `  half a thought +│`).MatchString(v) { // (in its box, see agentBox)
		t.Errorf("no draft in its Agent tab:\n%s", v)
	}
	press(m, "i")
	if m.ask == nil || m.ask.input.Value() != "half a thought" || strings.Contains(ansi.Strip(m.View()), "edit the draft") {
		t.Fatal("its draft not back in it")
	}
	// Not sent: back as a draft, said so
	sh := m.sh
	m.sh = func(fn string, args ...string) (string, error) {
		if fn == "agent_prompt" {
			return "", errors.New("no terminal")
		}
		return sh(fn, args...)
	}
	typed(m, ", whole")
	press(m, "enter")
	if m.drafts["1"].Text != "half a thought, whole" || len(s.failed) == 0 || strings.Contains(ansi.Strip(m.View()), "sending") {
		t.Fatalf("not kept, failing: %+v, %q", m.drafts, s.last(s.failed))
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
	if at < 0 || !strings.Contains(after[at+1], "/open") || !strings.Contains(after[at+4], gAgents+"  /") {
		t.Fatalf("skills not right above the prompt:\n%s", strings.Join(after, "\n"))
	}
	if after[2] != before[2] || len(after) != len(before) {
		t.Errorf("the pane moved:\n%s", strings.Join(after, "\n"))
	}
	press(m, "tab") // (picked, not sent: arguments to add)
	if m.ask == nil || m.ask.input.Value() != "/approve " {
		t.Fatalf("not picked: %+v", m.ask)
	}
	typed(m, "now")
	press(m, "enter")
	if s.last(s.called) != "agent_prompt 1 /approve now" {
		t.Errorf("called %q", s.called)
	}
	// Enter: the one picked, sent at once
	press(m, "i", "/", "down", "enter")
	if m.ask != nil || s.last(s.called) != "agent_prompt 1 /open" {
		t.Errorf("not sent: called %q", s.called)
	}
}

// The skill named as typed first, then those starting so, then the others:
// enter runs the first
func TestSkillsRanked(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	press(m, "i")
	m.ask.skills = []skill{{name: "my-mode"}, {name: "model"}, {name: "mode"}, {name: "open"}}
	typed(m, "/mode")
	var got []string
	for _, s := range m.ask.shown() {
		got = append(got, s.name)
	}
	if want := "mode model my-mode"; strings.Join(got, " ") != want || m.ask.sel != 0 {
		t.Errorf("listed %q, on %d, want %q", got, m.ask.sel, want)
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

// Its agent at work: its last turn's card's border blue, Thinking on its
// bottom left, a prompt pending under it; at rest: not. Their blue eased
// in and out together: dimmed (the blue into the background), lit midway,
// smoothly; without a theme's blue: dimmed, still
func TestWorkingGlows(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	s.replies["agent_free"] = "!still working"
	r := m.selected()
	r.Agent = "running"
	press(m, "i")
	typed(m, "after that")
	press(m, "enter")
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	from, to := glowFrom, glowTo
	defer func() { glowFrom, glowTo = from, to }()
	glowFrom, glowTo = "#000000", "#6496c8"
	start := time.UnixMilli(0)
	for _, c := range []struct {
		at   time.Duration
		want string
	}{{0, blend(glowTo, glowFrom, glowLow)}, {glowPeriod * 7 / 10, glowTo}, {glowPeriod, blend(glowTo, glowFrom, glowLow)}} {
		m.glowAt = start.Add(c.at)
		content := strings.Join(agentLines(m, r, 80), "\n")
		glow := lipgloss.NewStyle().Foreground(lipgloss.Color(c.want))
		at, sent := strings.LastIndex(content, cardLine.Render("╰─ ")+glow.Render(thinking)), strings.Index(content, gPrompt+" after that")
		if strings.Contains(content, glow.Render("╭"+strings.Repeat("─", 78)+"╮")) {
			t.Errorf("at %v: its border glowing too", c.at)
		}
		if at < 0 || sent < at {
			t.Errorf("at %v: not %s, over the prompt pending (%d, %d)", c.at, c.want, at, sent)
		}
	}
	// Eased: rising to its peak by little, falling quicker (steeper), back
	// to its dimmest
	step := glowPeriod / 40
	last, rise, fall := glowAt(start), 0.0, 0.0
	for k := 1; k <= 40; k++ {
		now := glowAt(start.Add(step * time.Duration(k)))
		if k <= 28 {
			if now < last {
				t.Errorf("step %d: %.2f after %.2f, rising", k, now, last)
			}
			rise = max(rise, now-last)
		} else {
			if now > last {
				t.Errorf("step %d: %.2f after %.2f, falling", k, now, last)
			}
			fall = max(fall, last-now)
		}
		last = now
	}
	if rise > 0.1 || fall < 2*rise {
		t.Errorf("rising by %.2f at most, falling by %.2f", rise, fall)
	}
	m.glowAt = time.Time{}
	if !m.glowing() || m.glowTick() == nil || m.glowTick() != nil { // (a frame due, one at a time)
		t.Error("no frame due, glowing, or two")
	}
	glowTo = ""
	edge := cardLine.Render("╰─ ")
	if !strings.Contains(strings.Join(agentLines(m, r, 80), "\n"), edge+blue.Faint(true).Render(thinking)) || m.glowing() {
		t.Error("no theme: not dimmed, still")
	}
	r.Agent = "attention"
	if content := strings.Join(agentLines(m, r, 80), "\n"); strings.Contains(content, thinking) {
		t.Error("thinking at rest")
	}
}

// ! first in the inline prompt: a shell command (its glyph !, no
// skills), backspace in it empty: a prompt again. Sent: its ! typed as a
// key, the command pasted; pending as "! …", read back as the transcript
// tells it; closed, kept as a draft, its mode back once reopened
func TestInlineBash(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	press(m, "i")
	typed(m, "!")
	if !m.ask.bash || m.ask.input.Value() != "" || !strings.Contains(ansi.Strip(m.View()), gShell+"  a shell command") {
		t.Fatalf("not a shell command: %+v\n%s", m.ask, ansi.Strip(m.View()))
	}
	press(m, "backspace")
	if m.ask.bash || !strings.Contains(ansi.Strip(m.View()), gAgents+"  a prompt, or /skill") {
		t.Fatal("backspace: still a shell command")
	}
	typed(m, "!")
	typed(m, "/usr/bin/true")
	if len(m.ask.shown()) != 0 {
		t.Error("skills listed")
	}
	press(m, "esc")
	if d := m.drafts["1"]; d.Text != "! /usr/bin/true" {
		t.Fatalf("draft: %q", d.Text)
	}
	press(m, "i")
	if !m.ask.bash || m.ask.input.Value() != "/usr/bin/true" {
		t.Fatalf("reopened: bash %v, %q", m.ask.bash, m.ask.input.Value())
	}
	m.ask.input.SetValue("git status")
	press(m, "enter")
	called := strings.Join(s.called, "\n")
	if !strings.Contains(called, "agent_shell 1 git status") {
		t.Fatalf("called %q", s.called)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "! git status") || strings.Contains(v, gAgents+"  ! git status") {
		t.Errorf("not pending as a shell command:\n%s", v)
	}
	m.promptsRead("1", []readPrompt{{text: "! git status"}}) // (as transcript.prompt reads it)
	if v := ansi.Strip(m.View()); strings.Contains(v, "sending") {
		t.Errorf("pending still, read:\n%s", v)
	}
}

// Its agent at work on a prompt sent, not in its transcript yet:
// Thinking on that prompt's card (its bottom), not on its last turn's;
// queued ones under it as they were
func TestThinkingOnSent(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	r := m.selected()
	r.Agent = "running"
	m.pending[r.Session] = []pendingPrompt{{id: 1, text: "commit this"}, {id: 2, text: "then push", queued: true}}
	content := ansi.Strip(strings.Join(agentLines(m, r, 80), "\n"))
	at, sent, queued := strings.Index(content, thinking), strings.Index(content, gPrompt+" commit this"), strings.Index(content, gPrompt+" then push")
	if strings.Count(content, thinking) != 1 || at < sent || at > queued {
		t.Errorf("not on the prompt sent (%d, %d, %d):\n%s", at, sent, queued, content)
	}
	if !strings.Contains(content, "╰─ "+thinking) || !strings.Contains(content, "╭─ sending ") {
		t.Errorf("its borders:\n%s", content)
	}
	m.pending[r.Session] = m.pending[r.Session][1:] // (queued alone: its turn's still)
	content = ansi.Strip(strings.Join(agentLines(m, r, 80), "\n"))
	if at, queued := strings.Index(content, thinking), strings.Index(content, gPrompt+" then push"); at < 0 || at > queued {
		t.Errorf("queued alone: not on its last turn (%d, %d)", at, queued)
	}
}

// Prompts pending, gone as their transcript has them, by their text: one
// taken mid-turn ahead of those before it, several queued as one; one
// typed in its terminal: none of them (an image's mark: numbered anew
// there); one the same from before they were sent (read again, whole):
// not them, those queued still kept
func TestPromptsRead(t *testing.T) {
	m := newModel(nil, board.Status{}, "")
	sent := time.Unix(1_800_000_000, 0)
	pend := func(texts ...string) {
		m.pending["s"] = nil
		for _, s := range texts {
			m.sends++
			m.pending["s"] = append(m.pending["s"], pendingPrompt{id: m.sends, text: s, at: sent, queued: true})
		}
	}
	left := func() string {
		var out []string
		for _, p := range m.pending["s"] {
			out = append(out, p.text)
		}
		return strings.Join(out, ", ")
	}
	now, before := sent.Add(time.Second), sent.Add(-time.Hour)
	read := func(texts ...string) []readPrompt {
		var out []readPrompt
		for _, s := range texts {
			out = append(out, readPrompt{s, now})
		}
		return out
	}
	for _, c := range []struct {
		name    string
		pending []string
		read    []readPrompt
		want    string
	}{
		{"in order", []string{"a", "b"}, read("a"), "b"},
		{"out of order", []string{"a", "b"}, read("b"), "a"},
		{"typed in its terminal", []string{"a", "b"}, read("c"), "a, b"},
		{"typed in its terminal, one's words in it", []string{"yes", "b"}, read("yes, and also this"), "yes, b"},
		{"queued as one", []string{"a one", "b two", "c"}, read("a one\nb two"), "c"},
		{"an image", []string{"see [Image #1]  here"}, read("see [Image #3] here"), ""},
		{"the same twice", []string{"ok", "ok"}, read("ok"), "ok"},
		{"read again, whole", []string{"ok", "b"}, []readPrompt{{"ok", before}, {"b", before}, {"ok", now}}, "b"},
		{"no time said", []string{"a"}, []readPrompt{{text: "a"}}, ""},
	} {
		pend(c.pending...)
		m.promptsRead("s", c.read)
		if got := left(); got != c.want {
			t.Errorf("%s: left %q, want %q", c.name, got, c.want)
		}
	}
}

// A send failing: its own pending turn gone (another sent meanwhile kept),
// it back as a draft, before a draft kept since (that one's images
// numbered after its), into the prompt open
func TestPromptSendFails(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	m.pending["1"] = []pendingPrompt{{id: 1, text: "first"}, {id: 2, text: "second"}}
	m.drafts["1"] = promptDraft{"since [Image #1]", []string{"/b.png"}}
	m.gotPromptSent(promptSentMsg{session: "1", id: 1, draft: promptDraft{"first [Image #1]", []string{"/a.png"}}, err: errors.New("no terminal")})
	if len(m.pending["1"]) != 1 || m.pending["1"][0].text != "second" {
		t.Errorf("pending: %+v", m.pending["1"])
	}
	if d := m.drafts["1"]; d.Text != "first [Image #1]\n\nsince [Image #2]" || strings.Join(d.Images, " ") != "/a.png /b.png" {
		t.Errorf("draft: %+v", d)
	}
	press(m, "i")
	typed(m, " more")
	m.gotPromptSent(promptSentMsg{session: "1", id: 2, draft: promptDraft{"second", nil}, err: errors.New("no terminal")})
	if v := m.ask.input.Value(); !strings.HasPrefix(v, "second\n\nfirst [Image #1]") || !strings.HasSuffix(v, " more") ||
		len(m.pending["1"]) != 0 {
		t.Errorf("open: %q, pending %+v", v, m.pending["1"])
	}
}

// The prompt inline open, its row gone: closed, what's typed a draft
func TestPromptRowGone(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	key := m.selected().Key
	press(m, "i")
	typed(m, "half")
	var rows []*board.Row
	for _, r := range m.rows {
		if r.Key != key && r.Parent == nil {
			rows = append(rows, r)
		}
	}
	m.setRows(rows, m.status, false)
	if m.ask != nil || m.drafts["1"].Text != "half" {
		t.Errorf("still open (%v), draft %+v", m.ask != nil, m.drafts["1"])
	}
}

// A transcript of a single turn: rendered once, not every frame
func TestOneTurnCached(t *testing.T) {
	m, _ := demoModel(t)
	m.logs["s"] = &agentLog{entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "hi"}}}
	first := m.agentTab("s", false, false, 60)
	m.logs["s"].entries = append(m.logs["s"].entries, transcript.Entry{Kind: transcript.Text, Text: "not read anew"})
	if got := m.agentTab("s", false, false, 60); strings.Contains(ansi.Strip(strings.Join(got, "\n")), "not read anew") || len(got) != len(first) {
		t.Error("rendered again")
	}
}

// A transcript not there yet, then written: its turn shown, not
// "Nothing said yet" still
func TestTranscriptWrittenAfterWaiting(t *testing.T) {
	m, _ := demoModel(t)
	m.gotTranscript(transcriptMsg{session: "s", waiting: true})
	if got := ansi.Strip(strings.Join(m.agentTab("s", false, false, 60), "\n")); !strings.Contains(got, "Nothing said yet") {
		t.Fatalf("waiting: %q", got)
	}
	m.gotTranscript(transcriptMsg{session: "s", size: 1, entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "hi there"}}})
	if got := ansi.Strip(strings.Join(m.agentTab("s", false, false, 60), "\n")); !strings.Contains(got, gPrompt+" hi there") || strings.Contains(got, "Nothing said yet") {
		t.Errorf("written: %q", got)
	}
}

// agentLines: the Agent tab's lines whole, its transcript then its foot
// (see agentFoot)
func agentLines(m *model, r *board.Row, width int) []string {
	return append(m.agentContent(r, width), m.agentFoot(r, width)...)
}

// Its foot pinned at the bottom of the pane, whatever the transcript's
// scroll: a prompt pending in sight, the transcript scrolled up as far as
// it goes
func TestAgentFootPinned(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 18})
	pick(t, m, "api")
	r := m.selected()
	m.pending[r.Session] = []pendingPrompt{{id: 1, text: "commit this", queued: true}}
	showTab(m, tabAgent)
	press(m, "tab") // (its pane full)
	for range 200 {
		m.detailUp()
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, gPrompt+" commit this") || !strings.Contains(v, gPromptQueued+" queued") {
		t.Fatalf("not pinned, scrolled up:\n%s", v)
	}
	// The transcript scrolled: what's under it told, above the foot
	below, pinned := strings.Index(v, "↓ "), strings.Index(v, gPrompt+" commit this")
	if below < 0 || below > pinned {
		t.Errorf("not scrolled, or the foot not under it (%d, %d):\n%s", below, pinned, v)
	}
}

// i scrolled up in the Agent tab: the inline prompt opens there, its
// transcript where it was (what I read in sight); from another tab: the
// Agent tab, at its end
func TestInlineKeepsScroll(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 18})
	pick(t, m, "api")
	showTab(m, tabAgent)
	m.detailUp()
	m.detailUp()
	press(m, "i")
	if m.ask == nil || !m.ask.pane || m.scroll != 2 {
		t.Fatalf("scroll %d, prompt %+v", m.scroll, m.ask)
	}
	press(m, "esc")
	showTab(m, tabDiff)
	press(m, "i")
	if m.shownTab() != tabAgent || m.scroll != 0 {
		t.Errorf("from another tab: tab %d, scroll %d", m.shownTab(), m.scroll)
	}
}

// i: nothing moves, scrolled up or at its end, the box drawn over the
// bottom (hiding what's there), nor as it grows; pgdown past the end, as
// far as it hides, shows what it hides
func TestInlineMovesNothing(t *testing.T) {
	for _, up := range []int{0, 3} {
		m, _ := demoModel(t)
		m.Update(tea.WindowSizeMsg{Width: 160, Height: 22})
		pick(t, m, "api")
		showTab(m, tabAgent)
		for range up {
			m.detailUp()
		}
		before := strings.Split(ansi.Strip(m.View()), "\n")
		press(m, "i")
		same := func(when string) {
			after := strings.Split(ansi.Strip(m.View()), "\n")
			box := slices.IndexFunc(after, func(l string) bool {
				return strings.Contains(l, gAgents+"  a prompt") || strings.Contains(l, gAgents+"  one")
			})
			if box < 2 || len(after) != len(before) {
				t.Fatalf("scrolled %d, %s: no box, or %d lines (%d before):\n%s", up, when, len(after), len(before), strings.Join(after, "\n"))
			}
			for i := 0; i < box-1; i++ { // (its top border, then it)
				if after[i] != before[i] {
					t.Fatalf("scrolled %d, %s: line %d moved:\n%q\nwas\n%q", up, when, i, after[i], before[i])
				}
			}
		}
		same("opened")
		typed(m, "one")
		m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true}) // (a line break)
		typed(m, "two")
		if m.ask.input.Value() != "one\ntwo" {
			t.Fatalf("not two lines: %q", m.ask.input.Value())
		}
		same("grown")
		if up == 0 {
			if m.pastEnd == 0 {
				t.Fatal("hiding nothing at its end")
			}
			for range m.pastEnd {
				press(m, "pgdown")
			}
			if m.scroll != -m.pastEnd {
				t.Errorf("pgdown: scroll %d, past %d", m.scroll, m.pastEnd)
			}
		}
	}
}

// The Agent tab's input box at the pane's bottom, its transcript short (one
// line here, still being read: none); focused, nothing moves
func TestAgentBoxAtBottom(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	pick(t, m, "api")
	showTab(m, tabAgent)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	last := func(lines []string) int { // (its box's: a prompt in its transcript has one too)
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.Contains(lines[i], gAgents) {
				return i
			}
		}
		return -1
	}
	box := last(lines)
	if box < 0 || box < len(lines)-5 {
		t.Fatalf("box on line %d of %d, not at the bottom:\n%s", box, len(lines), strings.Join(lines, "\n"))
	}
	press(m, "i")
	after := strings.Split(ansi.Strip(m.View()), "\n")
	if at := last(after); at != box {
		t.Fatalf("focused, the box moved from line %d to %d:\n%s", box, at, strings.Join(after, "\n"))
	}
}

// The Agent tab's input box, always: empty, its prompt alone; its draft in
// full (its lines all), muted; a request pending, the request in its
// place; its agent gone, why nothing goes. i on it, a draft of two
// lines: nothing moves
func TestAgentBoxAlways(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 22})
	pick(t, m, "api")
	r := m.selected()
	showTab(m, tabAgent)
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAgents+"  ") || strings.Contains(v, "write to the agent") {
		t.Fatalf("no box:\n%s", v)
	}
	m.drafts[r.Session] = promptDraft{Text: "first line\nsecond line"}
	before := strings.Split(ansi.Strip(m.View()), "\n")
	v := strings.Join(before, "\n")
	if !strings.Contains(v, gAgents+"  first line") || !strings.Contains(v, "  second line") {
		t.Fatalf("its draft not in full:\n%s", v)
	}
	press(m, "i")
	after := strings.Split(ansi.Strip(m.View()), "\n")
	box := slices.IndexFunc(after, func(l string) bool { return strings.Contains(l, gAgents+"  first line") })
	if m.ask == nil || box < 2 || len(after) != len(before) {
		t.Fatalf("i: not in its box:\n%s", strings.Join(after, "\n"))
	}
	for i := 0; i < box-1; i++ {
		if after[i] != before[i] {
			t.Fatalf("i: line %d moved:\n%q\nwas\n%q", i, after[i], before[i])
		}
	}
	press(m, "esc")
	m.requests[r.Session] = &agentRequest{Tool: "ExitPlanMode", Input: []byte(`{"plan":"Do it"}`)}
	if v := ansi.Strip(m.View()); strings.Contains(v, gAgents+"  first line") || !strings.Contains(v, "Its plan") {
		t.Errorf("a request: the box in its place still:\n%s", v)
	}
	delete(m.requests, r.Session)
	r.Agent = ""
	if v := ansi.Strip(m.View()); !strings.Contains(v, "its agent's gone") {
		t.Errorf("its agent gone, not said:\n%s", v)
	}
}

// A ticket to mark done (Blink): its whole row glowing as Thinking
// (eased between the background and each part's own color, the theme's):
// its merged glyph in magenta, its title in the foreground, its author
// (faint) at half of it, none faded, frames due; without the theme's
// colors, its row blinking (faded every other second), its glyph
// magenta, no frame due
func TestShippedGlows(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	i := slices.IndexFunc(m.visible, func(r *board.Row) bool { return r.Ticket != nil && r.Session == "" && !r.Faded })
	if i < 0 {
		t.Fatal("no ticket shown")
	}
	r := m.visible[i]
	r.Blink, r.Ticket.PRs, r.Agent = true, map[string]string{"o/api#1": "MERGED"}, ""
	m.cols = colsKept{} // (its glyph's room: measured again)
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	from, to, tones := glowFrom, glowTo, glowTones
	defer func() { glowFrom, glowTo, glowTones = from, to, tones }()
	const fg, mag = "#ffffff", "#c864b4"
	glowFrom, glowTo, glowTones = "#000000", "", map[string]string{"": fg, "5": mag}
	start := time.UnixMilli(0)
	for _, at := range []time.Duration{0, glowPeriod * 7 / 10} {
		m.glowAt = start.Add(at)
		lit := glowAt(m.glowAt)
		for _, sec := range []int64{0, 1} { // (lit, either second)
			m.now = time.Unix(sec, 0)
			v := m.View()
			for _, c := range []struct{ part, color string }{
				{gMerged + " ", blend(mag, glowFrom, lit)},
				{r.Title[:8], blend(fg, glowFrom, lit)},
				{"(" + r.Author + ")", blend(blend(fg, glowFrom, glowFaint), glowFrom, lit)},
			} {
				glow := lipgloss.NewStyle().Foreground(lipgloss.Color(c.color))
				if !strings.Contains(v, strings.TrimSuffix(glow.Render(c.part), "\x1b[0m")) {
					t.Errorf("at %v, second %d: %q not %s", at, sec, c.part, c.color)
				}
			}
		}
	}
	m.glowAt = time.Time{}
	if !m.glowing() || m.glowTick() == nil {
		t.Error("no frame due")
	}
	m.glowArmed = false
	glowTones = nil
	m.now = time.Unix(1, 0)
	if v := m.View(); !strings.Contains(v, magenta.Faint(true).Render(gMerged+" ")) || m.glowing() {
		t.Error("no theme's colors: not blinking, or glowing still")
	}
}

// The prompt its agent works on, Thinking on its card: its lines
// as wide as the plain card's, none cut short (cardBox once padded them
// in place, the card at work padding them again: a … for each border)
func TestWorkingPromptCardFits(t *testing.T) {
	glowFrom, glowTo = "#000000", "#6496c8"
	t.Cleanup(func() { glowFrom, glowTo = "", "" })
	m, _ := demoModel(t)
	m.pending["s"] = []pendingPrompt{{id: 1, text: "let's write the release notes (keep the migration out of them) and then open the pull request"}}
	for _, width := range []int{40, 60, 81} {
		for _, working := range []bool{false, true} {
			for _, l := range m.promptTail("s", working, width) {
				if s := ansi.Strip(l); w(l) != width || strings.Contains(s, "…") {
					t.Errorf("width %d, working %v: %d wide %q", width, working, w(l), s)
				}
			}
		}
	}
}

// Queued or not, as its agent is when the prompt goes, not when it
// opened: its turn over meanwhile, taken at once, Thinking on it (not on
// the turn before it); at work by then, though its row said otherwise,
// queued (its terminal telling)
func TestPromptQueuedAsSent(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	r := m.selected()
	setAgent := func(state string) {
		for _, row := range m.rows {
			if row.Session == r.Session {
				row.Agent = state
			}
		}
	}
	setAgent("running")
	s.replies["agent_free"] = "!still working"
	press(m, "i") // (at work as it opens)
	typed(m, "now this")
	setAgent("idle") // (its turn over, meanwhile)
	s.replies["agent_free"] = ""
	press(m, "enter")
	if len(m.pending[r.Session]) != 1 || m.pending[r.Session][0].queued || m.sending(r.Session) != 0 {
		t.Fatalf("its turn over, queued still: %+v", m.pending[r.Session])
	}
	setAgent("running") // (on it)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "╭─ sending ─") || strings.Contains(v, gPromptQueued+" queued") {
		t.Errorf("not shown sending:\n%s", v)
	}
	content := ansi.Strip(strings.Join(agentLines(m, m.selected(), 80), "\n"))
	if at, sent := strings.Index(content, thinking), strings.Index(content, gPrompt+" now this"); strings.Count(content, thinking) != 1 || at < sent {
		t.Errorf("Thinking not on it (%d, %d):\n%s", at, sent, content)
	}

	m.pending[r.Session] = nil
	setAgent("idle") // (its row behind: at work, by its terminal)
	s.replies["agent_free"] = "!still working"
	press(m, "i")
	typed(m, "and that")
	press(m, "enter")
	if p := m.pending[r.Session]; len(p) != 1 || !p[0].queued {
		t.Errorf("at work as it went: not queued: %+v", p)
	}
}

// Prompts queued for an agent at work: queued still while its turn goes
// on, sending once a new one starts (on them, its terminal sending them as
// one), though deck never saw it idle in between; Thinking on the last of
// them, not on the turn before
func TestQueuedTakenAsItWorksAgain(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	session := m.selected().Session
	turn := time.Now().Add(-time.Minute).Truncate(time.Second)
	update := func(started time.Time) {
		rows, _ := demoRows(time.Now())
		for _, r := range rows {
			if r.Session == session {
				r.Agent = "running"
			}
		}
		m.Update(boardMsg{rows: rows, status: board.Status{Turns: map[string]time.Time{session: started}}})
	}
	update(turn)
	m.pending[session] = []pendingPrompt{{id: 1, text: "then this", queued: true}, {id: 2, text: "and that", queued: true}}
	update(turn) // (its turn going on)
	if m.sending(session) >= 0 {
		t.Fatalf("taken mid-turn: %+v", m.pending[session])
	}
	update(turn.Add(40 * time.Second)) // (its turn over, a new one started: running all along, as deck saw it)
	if m.sending(session) != 1 {
		t.Fatalf("not taken: %+v", m.pending[session])
	}
	content := ansi.Strip(strings.Join(agentLines(m, m.selected(), 80), "\n"))
	if at, last := strings.Index(content, thinking), strings.Index(content, gPrompt+" and that"); strings.Count(content, thinking) != 1 || at < last {
		t.Errorf("Thinking not on them (%d, %d):\n%s", at, last, content)
	}
}

// A skill's description a few lines long: on its line alone, cut or not
func TestSkillDescriptionLines(t *testing.T) {
	for _, width := range []int{12, 200} {
		got := cut("Reference for the API.\nTRIGGER: read\r\n\n  it first", width)
		if strings.ContainsAny(got, "\r\n") || w(got) > width || strings.HasSuffix(got, "…") != (width == 12) {
			t.Errorf("%d wide: %q", width, got)
		}
	}
	m, _ := demoModel(t)
	a := &ask{input: textarea.New(), skills: []skill{{name: "api", description: "Reference for the API.\nTRIGGER: read it first"}, {name: "clear", description: "Start anew"}}}
	a.input.SetValue("/")
	pop := m.promptPop(a, 40)
	if len(pop) != 4 {
		t.Fatalf("%d lines, not one a skill in a card:\n%s", len(pop), ansi.Strip(strings.Join(pop, "\n")))
	}
	for _, l := range pop {
		if strings.Contains(l, "\n") || w(l) != 40 {
			t.Errorf("%q", ansi.Strip(l))
		}
	}
}

// A skill's name whole, typed or picked (tab): what it takes dimmed after
// it, the cursor before it, till something is; never sent. Inline, in a
// dialog; none told, a part of its name, a shell command: none
func TestSkillHint(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	s.replies["harness_do"] = "approve\tApprove a pull request\t[pr-number] [--repo owner/name]\nopen\tMark a draft ready"
	for _, key := range []string{"api", "web"} { // (inline; in a dialog, see below)
		pick(t, m, key)
		press(m, "i")
		if key == "web" { // (as a dialog)
			m.ask.pane = false
		}
		line := func() string {
			for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
				if at := strings.Index(l, gAgents+"  /"); at >= 0 && strings.Contains(l[:at], "│") {
					return strings.TrimRight(strings.Trim(l[at+len(gAgents)+2:], " │"), " ")
				}
			}
			return ""
		}
		const whole = "/approve [pr-number] [--repo owner/name]"
		typed(m, "/appro")
		if got := line(); got != "/appro" {
			t.Errorf("%s, a part: %q", key, got)
		}
		typed(m, "ve")
		if got := line(); got != whole {
			t.Errorf("%s, typed: %q", key, got)
		}
		cursor := *cursorAt.Load()
		typed(m, " ")
		if got := line(); got != whole {
			t.Errorf("%s, a space: %q", key, got)
		}
		if at := *cursorAt.Load(); at[0] != cursor[0] || at[1] != cursor[1]+1 {
			t.Errorf("%s: cursor at %v, was %v", key, at, cursor)
		}
		typed(m, "4")
		if got := line(); got != "/approve 4" {
			t.Errorf("%s, an argument: %q", key, got)
		}
		m.ask.input.SetValue("")
		typed(m, "/app")
		press(m, "tab")
		if got := line(); got != whole || m.ask.input.Value() != "/approve " {
			t.Errorf("%s, picked: %q", key, got)
		}
		m.ask.input.SetValue("/open ")
		if got := line(); got != "/open" {
			t.Errorf("%s, none told: %q", key, got)
		}
		m.ask = nil
	}
	a := &ask{input: promptInput(""), skills: []skill{{name: "approve", hint: "[pr-number]"}}}
	a.input.SetValue("/approve ")
	for _, width := range []int{8, 10, 11, 14, 40} { // (narrow: cut, no wider)
		a.input.SetWidth(width)
		for _, l := range a.inputLines() {
			if w(l) != w(strings.Split(a.input.View(), "\n")[0]) {
				t.Errorf("%d: %q", width, ansi.Strip(l))
			}
		}
	}
	a.bash = true
	if a.hint() != "" {
		t.Error("a shell command's")
	}
}
