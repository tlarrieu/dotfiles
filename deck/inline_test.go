package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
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
)

// Pending until its transcript has it. Waiting on me: not opened; at work:
// sent queued
func TestPromptInline(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	for _, busy := range []string{"waiting on you", "gone"} {
		s.replies["agent_free"] = "!" + busy
		press(m, "i")
		if m.ask != nil || !strings.Contains(m.note, "The agent is "+busy) {
			t.Fatalf("%s: prompted: %q", busy, m.note)
		}
	}
	s.replies["agent_free"] = ""
	showTab(m, tabDiff)
	press(m, "i")
	if m.ask == nil || !m.ask.pane || m.shownTab() != tabAgent {
		t.Fatalf("not inline: %+v, tab %d", m.ask, m.shownTab())
	}
	v := screen(m)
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
	if len(m.syncing) != 0 { // its row held while sending, free after
		t.Errorf("its row still loading: %v", m.syncing)
	}
	if v := screen(m); !strings.Contains(v, glyphs.Prompt+" hello there") || !strings.Contains(v, "╭─ sending ─") {
		t.Errorf("no turn pending:\n%s", v)
	}
	m.promptsRead("1", []readPrompt{{text: "hello there"}})
	if v := screen(m); strings.Contains(v, "sending") {
		t.Errorf("pending still, read:\n%s", v)
	}
	// At work: sent all the same, queued
	s.replies["agent_free"] = "!still working"
	press(m, "i")
	typed(m, "then this")
	press(m, "enter")
	if s.last(s.called) != "agent_prompt 1 then this" || !strings.Contains(screen(m), glyphs.PromptQueued+" then this") {
		t.Errorf("at work: not queued: %q", s.called)
	}
}

// esc keeps what's typed as a draft, back in it on i; so does a send that
// fails.
func TestPromptDraft(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	m.draftsDir = t.TempDir()
	pick(t, m, "api")
	r := m.selected()
	press(m, "i")
	typed(m, "half a thought")
	press(m, "esc")
	if m.ask != nil || m.drafts["1"].Text != "half a thought" || !strings.Contains(rowShown(m, r.Key), gPromptUnsent) {
		t.Fatalf("no draft kept: %+v", m.drafts)
	}
	if data, _ := os.ReadFile(filepath.Join(m.draftsDir, "1")); !strings.Contains(string(data), "half a thought") {
		t.Errorf("not on disk: %q", data)
	}
	if v := screen(m); !regexp.MustCompile(`│ ` + gAgents + `  half a thought +│`).MatchString(v) { // in its box
		t.Errorf("no draft in its Agent tab:\n%s", v)
	}
	press(m, "i")
	if m.ask == nil || m.ask.Input.Value() != "half a thought" || shown(m, "edit the draft") {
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
	if m.drafts["1"].Text != "half a thought, whole" || len(s.failed) == 0 || shown(m, "sending") {
		t.Fatalf("not kept, failing: %+v, %q", m.drafts, s.last(s.failed))
	}
	if len(m.syncing) != 0 {
		t.Errorf("its row still loading, failed: %v", m.syncing)
	}
	m.sh = sh
	press(m, "i", "enter")
	if _, ok := m.drafts["1"]; ok || strings.Contains(rowShown(m, r.Key), gPromptUnsent) {
		t.Error("draft kept, sent")
	}
	if _, err := os.Stat(filepath.Join(m.draftsDir, "1")); err == nil {
		t.Error("draft still on disk, sent")
	}
	press(m, "i", "esc")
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

// Its skills show, once / is typed, over the transcript right above the
// prompt; nothing is kept for them.
func TestPromptInlineSkills(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	s.replies["harness_do"] = "approve\tApprove a pull request\nopen\tMark a draft ready"
	pick(t, m, "api")
	press(m, "i")
	before := strings.Split(screen(m), "\n")
	if strings.Contains(strings.Join(before, "\n"), "/approve") {
		t.Fatal("skills listed, nothing typed")
	}
	press(m, "/")
	after := strings.Split(screen(m), "\n")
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
	press(m, "tab") // picked, not sent: arguments to add
	if m.ask == nil || m.ask.Input.Value() != "/approve " {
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
	m.ask.skills = []ui.Command{{Name: "my-mode"}, {Name: "model"}, {Name: "mode"}, {Name: "open"}}
	typed(m, "/mode")
	var got []string
	for _, s := range m.ask.shown() {
		got = append(got, s.Name)
	}
	if want := "mode model my-mode"; strings.Join(got, " ") != want || m.ask.sel != 0 {
		t.Errorf("listed %q, on %d, want %q", got, m.ask.sel, want)
	}
}

// Too narrow for the split: the details full screen meanwhile, back to the
// list once closed
func TestPromptInlineNarrow(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, splitMin-1, 30)
	pick(t, m, "api")
	at := m.cursor
	press(m, "i")
	if !m.full() || m.ask == nil {
		t.Fatal("narrow: not full")
	}
	press(m, "j", "k", "tab")
	if m.cursor != at || !m.full() || m.ask.Input.Value() != "jk" {
		t.Fatalf("keys not the prompt's: cursor %d, full %v, %q", m.cursor, m.full(), m.ask.Input.Value())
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

// The blue eases in and out, dimmed into the background, lit midway; without
// a theme's, dimmed still
func TestWorkingGlows(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	s.replies["agent_free"] = "!still working"
	r := m.selected()
	r.Agent = "running"
	press(m, "i")
	typed(m, "after that")
	press(m, "enter")
	colorsOn(t, termenv.TrueColor)
	from, to := theme.GlowFrom, theme.GlowTo
	defer func() { theme.GlowFrom, theme.GlowTo = from, to }()
	theme.GlowFrom, theme.GlowTo = "#000000", "#6496c8"
	start := time.UnixMilli(0)
	for _, c := range []struct {
		at   time.Duration
		want string
	}{{0, theme.Blend(theme.GlowTo, theme.GlowFrom, theme.GlowLow)}, {theme.GlowPeriod * 7 / 10, theme.GlowTo}, {theme.GlowPeriod, theme.Blend(theme.GlowTo, theme.GlowFrom, theme.GlowLow)}} {
		m.glowAt = start.Add(c.at)
		content := strings.Join(agentLines(m, r, 80), "\n")
		glow := lipgloss.NewStyle().Foreground(lipgloss.Color(c.want))
		at, sent := strings.LastIndex(content, theme.CardLine.Render("╰─ ")+glow.Render(thinking)), strings.Index(content, glyphs.PromptQueued+" after that")
		if strings.Contains(content, glow.Render("╭"+strings.Repeat("─", 78)+"╮")) {
			t.Errorf("at %v: its border glowing too", c.at)
		}
		if at < 0 || sent < at {
			t.Errorf("at %v: not %s, over the prompt pending (%d, %d)", c.at, c.want, at, sent)
		}
	}
	// Eased: rising to its peak by little, falling quicker (steeper), back
	// to its dimmest
	step := theme.GlowPeriod / 40
	last, rise, fall := theme.GlowAt(start), 0.0, 0.0
	for k := 1; k <= 40; k++ {
		now := theme.GlowAt(start.Add(step * time.Duration(k)))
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
	if !m.glowing() || m.glowTick() == nil || m.glowTick() != nil { // a frame due, one at a time
		t.Error("no frame due, glowing, or two")
	}
	noTones(t)
	theme.GlowTo = ""
	edge := theme.CardLine.Render("╰─ ")
	if !strings.Contains(strings.Join(agentLines(m, r, 80), "\n"), edge+theme.Blue.Faint(true).Render(thinking)) || m.glowing() {
		t.Error("no theme: not dimmed, still")
	}
	r.Agent = "attention"
	if content := strings.Join(agentLines(m, r, 80), "\n"); strings.Contains(content, thinking) {
		t.Error("thinking at rest")
	}
}

// A ! first makes a shell command, backspace on it empty a prompt again.
// Sent, its ! is typed as a key, the command pasted
func TestInlineBash(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	press(m, "i")
	typed(m, "!")
	if !m.ask.bash || m.ask.Input.Value() != "" || !strings.Contains(screen(m), gShell+"  a shell command") {
		t.Fatalf("not a shell command: %+v\n%s", m.ask, screen(m))
	}
	press(m, "backspace")
	if m.ask.bash || !strings.Contains(screen(m), gAgents+"  a prompt, or /skill") {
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
	if !m.ask.bash || m.ask.Input.Value() != "/usr/bin/true" {
		t.Fatalf("reopened: bash %v, %q", m.ask.bash, m.ask.Input.Value())
	}
	m.ask.Input.SetValue("git status")
	press(m, "enter")
	called := strings.Join(s.called, "\n")
	if !strings.Contains(called, "agent_shell 1 git status") {
		t.Fatalf("called %q", s.called)
	}
	if v := screen(m); !strings.Contains(v, "! git status") || strings.Contains(v, gAgents+"  ! git status") {
		t.Errorf("not pending as a shell command:\n%s", v)
	}
	m.promptsRead("1", []readPrompt{{text: "! git status"}}) // as transcript.prompt reads it
	if v := screen(m); strings.Contains(v, "sending") {
		t.Errorf("pending still, read:\n%s", v)
	}
}

// Thinking shows on a sent prompt's card while its agent works, before the
// transcript has it, not on its last turn's; queued ones stay under it.
func TestThinkingOnSent(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	r := m.selected()
	r.Agent = "running"
	m.pending[r.Session] = []pendingPrompt{{id: 1, text: "commit this"}, {id: 2, text: "then push", queued: true}}
	content := plainText(agentLines(m, r, 80))
	at, sent, queued := strings.Index(content, thinking), strings.Index(content, glyphs.Prompt+" commit this"), strings.Index(content, glyphs.PromptQueued+" then push")
	if strings.Count(content, thinking) != 1 || at < sent || at > queued {
		t.Errorf("not on the prompt sent (%d, %d, %d):\n%s", at, sent, queued, content)
	}
	if !strings.Contains(content, "╰─ "+thinking) || !strings.Contains(content, "╭─ sending ") {
		t.Errorf("its borders:\n%s", content)
	}
	m.pending[r.Session] = m.pending[r.Session][1:] // queued alone: its turn's still
	content = plainText(agentLines(m, r, 80))
	if at, queued := strings.Index(content, thinking), strings.Index(content, glyphs.PromptQueued+" then push"); at < 0 || at > queued {
		t.Errorf("queued alone: not on its last turn (%d, %d)", at, queued)
	}
}

// Matched by its text: one taken mid-turn goes ahead of those before it,
// several queued count as one; one typed in its terminal is none of them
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

// By another of its names, shown as its transcript has it, so taken once there
func TestCommandAliasSent(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	press(m, "i")
	m.ask.skills = []ui.Command{{Name: "newer"}, {Name: "clear", Aliases: []string{"reset", "new"}}, {Name: "reset"}}
	typed(m, "/new")
	if got := m.ask.shown(); len(got) != 2 || got[0].Name != "clear" {
		t.Errorf("listed: %+v", got)
	}
	for text, want := range map[string]string{"/new": "/clear", "/new a name": "/clear a name", "/reset": "/reset", "/news": "/news", "new": "new"} {
		if got := ui.Unaliased(m.ask.skills, text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	typed(m, " a name")
	press(m, "enter")
	if got := s.last(s.called); got != "agent_prompt 1 /new a name" {
		t.Fatalf("called %q", got)
	}
	if !shown(m, glyphs.Prompt+" /clear a name") {
		t.Errorf("not shown as /clear:\n%s", screen(m))
	}
	m.promptsRead("1", []readPrompt{{text: "/clear a name"}})
	if len(m.pending["1"]) != 0 || shown(m, "sending") {
		t.Errorf("pending still, read: %+v", m.pending["1"])
	}
	press(m, "i")
	m.ask.skills = []ui.Command{{Name: "clear", Aliases: []string{"reset", "new"}}}
	typed(m, "/new")
	press(m, "enter") // picked in the list
	if got := s.last(s.called); got != "agent_prompt 1 /clear" {
		t.Fatalf("called %q", got)
	}
	m.promptsRead("1", []readPrompt{{text: "/clear"}})
	if len(m.pending["1"]) != 0 || shown(m, "sending") {
		t.Errorf("pending still, read: %+v", m.pending["1"])
	}
}

// A failed send drops its own pending turn (another sent meanwhile is kept)
// and comes back as a draft, before any draft kept since.
func TestPromptSendFails(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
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
	if v := m.ask.Input.Value(); !strings.HasPrefix(v, "second\n\nfirst [Image #1]") || !strings.HasSuffix(v, " more") ||
		len(m.pending["1"]) != 0 {
		t.Errorf("open: %q, pending %+v", v, m.pending["1"])
	}
}

// The prompt inline closes when its row goes; what's typed becomes a draft.
func TestPromptRowGone(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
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
	if got := m.agentTab("s", false, false, 60); strings.Contains(plainText(got), "not read anew") || len(got) != len(first) {
		t.Error("rendered again")
	}
}

// A transcript not there yet, then written: its turn shown, not
// "Nothing said yet" still
func TestTranscriptWrittenAfterWaiting(t *testing.T) {
	m, _ := demoModel(t)
	m.gotTranscript(transcriptMsg{session: "s", waiting: true})
	if got := plainText(m.agentTab("s", false, false, 60)); !strings.Contains(got, "Nothing said yet") {
		t.Fatalf("waiting: %q", got)
	}
	m.gotTranscript(transcriptMsg{session: "s", size: 1, entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "hi there"}}})
	if got := plainText(m.agentTab("s", false, false, 60)); !strings.Contains(got, glyphs.Prompt+" hi there") || strings.Contains(got, "Nothing said yet") {
		t.Errorf("written: %q", got)
	}
}

func agentLines(m *model, r *board.Row, width int) []string {
	return append(m.agentContent(r, width), m.agentFoot(r, width)...)
}

// The foot stays pinned at the pane's bottom, whatever the transcript's
// scroll, with a prompt pending in sight.
func TestAgentFootPinned(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 18)
	pick(t, m, "api")
	r := m.selected()
	m.pending[r.Session] = []pendingPrompt{{id: 1, text: "commit this", queued: true}}
	showTab(m, tabAgent)
	press(m, "tab") // its pane full
	for range 200 {
		m.detailUp()
	}
	v := screen(m)
	if !strings.Contains(v, "│ "+glyphs.PromptQueued+" commit this") || strings.Contains(v, "queued") {
		t.Fatalf("not pinned, scrolled up:\n%s", v)
	}
	// The transcript scrolled: what's under it told, above the foot
	below, pinned := strings.Index(v, "↓ "), strings.Index(v, glyphs.PromptQueued+" commit this")
	if below < 0 || below > pinned {
		t.Errorf("not scrolled, or the foot not under it (%d, %d):\n%s", below, pinned, v)
	}
}

// From another tab: at its end
func TestInlineKeepsScroll(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 18)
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

// The box is drawn over the bottom: pgdown past the end shows what it hides
func TestInlineMovesNothing(t *testing.T) {
	for _, up := range []int{0, 3} {
		m, _ := demoModel(t)
		resize(m, 160, 22)
		pick(t, m, "api")
		showTab(m, tabAgent)
		for range up {
			m.detailUp()
		}
		before := strings.Split(screen(m), "\n")
		press(m, "i")
		same := func(when string) {
			after := strings.Split(screen(m), "\n")
			box := slices.IndexFunc(after, func(l string) bool {
				return strings.Contains(l, gAgents+"  a prompt") || strings.Contains(l, gAgents+"  one")
			})
			if box < 2 || len(after) != len(before) {
				t.Fatalf("scrolled %d, %s: no box, or %d lines (%d before):\n%s", up, when, len(after), len(before), strings.Join(after, "\n"))
			}
			for i := 0; i < box-1; i++ { // its top border, then it
				if after[i] != before[i] {
					t.Fatalf("scrolled %d, %s: line %d moved:\n%q\nwas\n%q", up, when, i, after[i], before[i])
				}
			}
		}
		same("opened")
		typed(m, "one")
		m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true}) // a line break
		typed(m, "two")
		if m.ask.Input.Value() != "one\ntwo" {
			t.Fatalf("not two lines: %q", m.ask.Input.Value())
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
	resize(m, 160, 30)
	pick(t, m, "api")
	showTab(m, tabAgent)
	lines := strings.Split(screen(m), "\n")
	last := func(lines []string) int { // its box's: a prompt in its transcript has one too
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
	after := strings.Split(screen(m), "\n")
	if at := last(after); at != box {
		t.Fatalf("focused, the box moved from line %d to %d:\n%s", box, at, strings.Join(after, "\n"))
	}
}

// Empty, its prompt alone; else its draft, muted; a request pending in its
// place; its agent gone, why nothing goes
func TestAgentBoxAlways(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 22)
	pick(t, m, "api")
	r := m.selected()
	showTab(m, tabAgent)
	if v := screen(m); !strings.Contains(v, gAgents+"  ") || strings.Contains(v, "write to the agent") {
		t.Fatalf("no box:\n%s", v)
	}
	m.drafts[r.Session] = promptDraft{Text: "first line\nsecond line"}
	before := strings.Split(screen(m), "\n")
	v := strings.Join(before, "\n")
	if !strings.Contains(v, gAgents+"  first line") || !strings.Contains(v, "  second line") {
		t.Fatalf("its draft not in full:\n%s", v)
	}
	press(m, "i")
	after := strings.Split(screen(m), "\n")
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
	if v := screen(m); strings.Contains(v, gAgents+"  first line") || !strings.Contains(v, "Its plan") {
		t.Errorf("a request: the box in its place still:\n%s", v)
	}
	delete(m.requests, r.Session)
	r.Agent = ""
	if v := screen(m); !strings.Contains(v, "its agent's gone") {
		t.Errorf("its agent gone, not said:\n%s", v)
	}
}

// Without the theme's colors it blinks, faded every other second, no frame
// due
func TestShippedGlows(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	i := slices.IndexFunc(m.visible, func(r *board.Row) bool { return r.Ticket != nil && r.Session == "" && !r.Faded })
	if i < 0 {
		t.Fatal("no ticket shown")
	}
	r := m.visible[i]
	r.Blink, r.Ticket.PRs, r.Agent = true, map[string]string{"o/api#1": "MERGED"}, ""
	m.cols = colsKept{} // its glyph's room: measured again
	colorsOn(t, termenv.TrueColor)
	from, to, tones := theme.GlowFrom, theme.GlowTo, theme.GlowTones
	defer func() { theme.GlowFrom, theme.GlowTo, theme.GlowTones = from, to, tones }()
	const fg, mag = "#ffffff", "#c864b4"
	theme.GlowFrom, theme.GlowTo, theme.GlowTones = "#000000", "", map[string]string{"": fg, "5": mag}
	start := time.UnixMilli(0)
	for _, at := range []time.Duration{0, theme.GlowPeriod * 7 / 10} {
		m.glowAt = start.Add(at)
		lit := theme.GlowAt(m.glowAt)
		for _, sec := range []int64{0, 1} { // lit, either second
			m.now = time.Unix(sec, 0)
			v := m.View()
			for _, c := range []struct{ part, color string }{
				{glyphs.Merged + " ", theme.Blend(mag, theme.GlowFrom, lit)},
				{r.Title[:8], theme.Blend(fg, theme.GlowFrom, lit)},
				{"(" + r.Author + ")", theme.Blend(theme.Blend(fg, theme.GlowFrom, theme.GlowFaint), theme.GlowFrom, lit)},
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
	theme.GlowTones = nil
	m.now = time.Unix(1, 0)
	if v := m.View(); !strings.Contains(v, theme.Magenta.Faint(true).Render(glyphs.Merged+" ")) || m.glowing() {
		t.Error("no theme's colors: not blinking, or glowing still")
	}
}

// Its lines are as wide as the plain card's, none cut short: ui.CardBox once
// padded them in place, and the card at work padded them again.
func TestWorkingPromptCardFits(t *testing.T) {
	theme.GlowFrom, theme.GlowTo = "#000000", "#6496c8"
	t.Cleanup(func() { theme.GlowFrom, theme.GlowTo = "", "" })
	m, _ := demoModel(t)
	m.pending["s"] = []pendingPrompt{{id: 1, text: "let's write the release notes (keep the migration out of them) and then open the pull request"}}
	for _, width := range []int{40, 60, 81} {
		for _, working := range []bool{false, true} {
			for _, l := range m.promptTail("s", working, width) {
				if s := ansi.Strip(l); ui.Width(l) != width || strings.Contains(s, "…") {
					t.Errorf("width %d, working %v: %d wide %q", width, working, ui.Width(l), s)
				}
			}
		}
	}
}

// By the agent's state when the prompt goes, not when it opened
func TestPromptQueuedAsSent(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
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
	press(m, "i") // at work as it opens
	typed(m, "now this")
	setAgent("idle") // its turn over, meanwhile
	s.replies["agent_free"] = ""
	press(m, "enter")
	if len(m.pending[r.Session]) != 1 || m.pending[r.Session][0].queued || m.sending(r.Session) != 0 {
		t.Fatalf("its turn over, queued still: %+v", m.pending[r.Session])
	}
	setAgent("running") // on it
	if v := screen(m); !strings.Contains(v, "╭─ sending ─") || strings.Contains(v, glyphs.PromptQueued+" ") {
		t.Errorf("not shown sending:\n%s", v)
	}
	content := plainText(agentLines(m, m.selected(), 80))
	if at, sent := strings.Index(content, thinking), strings.Index(content, glyphs.Prompt+" now this"); strings.Count(content, thinking) != 1 || at < sent {
		t.Errorf("Thinking not on it (%d, %d):\n%s", at, sent, content)
	}

	m.pending[r.Session] = nil
	setAgent("idle") // its row behind: at work, by its terminal
	s.replies["agent_free"] = "!still working"
	press(m, "i")
	typed(m, "and that")
	press(m, "enter")
	if p := m.pending[r.Session]; len(p) != 1 || !p[0].queued {
		t.Errorf("at work as it went: not queued: %+v", p)
	}
}

// Sent once a new turn starts, though deck never saw it idle between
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
	update(turn) // its turn going on
	if m.sending(session) >= 0 {
		t.Fatalf("taken mid-turn: %+v", m.pending[session])
	}
	update(turn.Add(40 * time.Second)) // its turn over, a new one started: running all along, as deck saw it
	if m.sending(session) != 1 {
		t.Fatalf("not taken: %+v", m.pending[session])
	}
	content := plainText(agentLines(m, m.selected(), 80))
	if at, last := strings.Index(content, thinking), strings.Index(content, glyphs.Prompt+" and that"); strings.Count(content, thinking) != 1 || at < last {
		t.Errorf("Thinking not on them (%d, %d):\n%s", at, last, content)
	}
}

// A skill's description a few lines long: on its line alone, cut or not
func TestSkillDescriptionLines(t *testing.T) {
	for _, width := range []int{12, 200} {
		got := ui.Cut("Reference for the API.\nTRIGGER: read\r\n\n  it first", width)
		if strings.ContainsAny(got, "\r\n") || ui.Width(got) > width || strings.HasSuffix(got, "…") != (width == 12) {
			t.Errorf("%d wide: %q", width, got)
		}
	}
	m, _ := demoModel(t)
	a := &ask{Prompt: ui.Prompt{Input: textarea.New()}, skills: []ui.Command{{Name: "api", About: "Reference for the API.\nTRIGGER: read it first"}, {Name: "clear", About: "Start anew"}}}
	a.Input.SetValue("/")
	pop := m.promptPop(a, 40)
	if len(pop) != 4 {
		t.Fatalf("%d lines, not one a skill in a card:\n%s", len(pop), plainText(pop))
	}
	for _, l := range pop {
		if strings.Contains(l, "\n") || ui.Width(l) != 40 {
			t.Errorf("%q", ansi.Strip(l))
		}
	}
}

// What it takes, dimmed after it until something is typed; never sent
func TestSkillHint(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	s.replies["harness_do"] = "approve\tApprove a pull request\t[pr-number] [--repo owner/name]\nopen\tMark a draft ready"
	for _, key := range []string{"api", "web"} {
		pick(t, m, key)
		press(m, "i")
		glyph := gAgents
		if key == "web" { // as a dialog, for a new agent
			m.ask.pane, glyph = false, gAgentSpawning
		}
		line := func() string {
			for _, l := range strings.Split(screen(m), "\n") {
				if at := strings.Index(l, glyph+"  /"); at >= 0 && strings.Contains(l[:at], "│") {
					return strings.TrimRight(strings.Trim(l[at+len(glyph)+2:], " │"), " ")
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
		cursor := *ui.CursorAt.Load()
		typed(m, " ")
		if got := line(); got != whole {
			t.Errorf("%s, a space: %q", key, got)
		}
		if at := *ui.CursorAt.Load(); at[0] != cursor[0] || at[1] != cursor[1]+1 {
			t.Errorf("%s: cursor at %v, was %v", key, at, cursor)
		}
		typed(m, "4")
		if got := line(); got != "/approve 4" {
			t.Errorf("%s, an argument: %q", key, got)
		}
		m.ask.Input.SetValue("")
		typed(m, "/app")
		press(m, "tab")
		if got := line(); got != whole || m.ask.Input.Value() != "/approve " {
			t.Errorf("%s, picked: %q", key, got)
		}
		m.ask.Input.SetValue("/open ")
		if got := line(); got != "/open" {
			t.Errorf("%s, none told: %q", key, got)
		}
		m.ask = nil
	}
	a := &ask{Prompt: ui.Prompt{Input: ui.NewInput("")}, skills: []ui.Command{{Name: "approve", Hint: "[pr-number]"}}}
	a.Input.SetValue("/approve ")
	for _, width := range []int{8, 10, 11, 14, 40} { // narrow: cut, no wider
		a.Input.SetWidth(width)
		for _, l := range a.inputLines() {
			if ui.Width(l) != ui.Width(strings.Split(a.Input.View(), "\n")[0]) {
				t.Errorf("%d: %q", width, ansi.Strip(l))
			}
		}
	}
	a.bash = true
	if strings.Contains(plainText(a.inputLines()), "[pr-number]") {
		t.Error("a shell command's")
	}
}
