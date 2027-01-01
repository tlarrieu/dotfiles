package main

import (
	"deck/agentd/wire"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func optionsTold(t *testing.T, s *stubs) {
	t.Helper()
	b, _ := json.Marshal(wire.Reply{Agents: []wire.Info{{ID: "1", Model: "us.anthropic.claude-opus-5-6", Mode: "plan", Effort: "high"}},
		Options: &wire.Options{Models: []wire.Choice{{Value: "default", Name: "Default", Is: "us.anthropic.claude-opus-5-6", Efforts: []string{"low", "medium", "high"}}, {Value: "sonnet", Name: "Sonnet", About: "Simpler tasks"}},
			Commands: []wire.Choice{{Value: "compact", About: "Free up context"}, {Value: "model", About: "Set the model"}}}})
	s.replies["agent_options"] = string(b)
}

// m, M, E open its model, mode and effort pickers; shift+tab steps the mode.
func TestSettle(t *testing.T) {
	m, s, l := liveModel(t)
	optionsTold(t, s)
	press(m, "m")
	if m.picker == nil || len(m.picker.Items) != 2 || !m.picker.Items[0].Checked || m.picker.Items[1].Checked {
		t.Fatalf("models: %+v", m.picker)
	}
	press(m, "2")
	if got := s.last(s.called); got != "agent_set 1 model sonnet" || !strings.Contains(s.last(s.told), "Its model: Sonnet") {
		t.Errorf("picked: %q, said %q", got, s.last(s.told))
	}
	press(m, "E")
	if m.picker == nil || len(m.picker.Items) != 3 || !m.picker.Items[2].Checked || m.picker.Sel != 2 {
		t.Fatalf("efforts: %+v", m.picker)
	}
	press(m, "1")
	if got := s.last(s.called); got != "agent_set 1 effort low" {
		t.Errorf("an effort picked: %q", got)
	}
	s.replies["agent_set"] = "!auto mode unavailable for this model"
	press(m, "M")
	if m.picker == nil || !m.picker.Items[2].Checked {
		t.Fatalf("modes: %+v", m.picker)
	}
	press(m, "4")
	if s.last(s.called) != "agent_set 1 mode auto" || !strings.Contains(s.last(s.failed), "auto mode unavailable") {
		t.Errorf("refused: %q, said %q", s.last(s.called), s.last(s.failed))
	}
	delete(s.replies, "agent_set")

	bottom := func() string {
		lines := strings.Split(strings.TrimRight(screen(m), "\n"), "\n")
		return lines[len(lines)-1]
	}
	m.note = ""
	m.running = map[string]wire.Info{"1": {Names: map[string]string{"us.anthropic.claude-opus-5-6-20261001-v1:0": "Opus 5.6"}}}
	v := events(m, l, wire.Event{Kind: wire.Set, Model: "us.anthropic.claude-opus-5-6-20261001-v1:0", Mode: "plan"})
	if !strings.Contains(bottom(), " Opus 5.6 · plan "+glyphs.SepLeft) || strings.Count(v, "Opus 5.6 · plan") != 1 {
		t.Errorf("not in the bottom line alone:\n%s", v)
	}
	press(m, "i")
	if v := bottom(); !strings.Contains(v, " Opus 5.6 · plan "+glyphs.SepLeft) {
		t.Errorf("its prompt open: %s", v)
	}
	press(m, "shift+tab")
	if got := s.last(s.called); got != "agent_set 1 mode default" {
		t.Errorf("shift+tab: %q", got)
	}
	if v := events(m, l, wire.Event{Kind: wire.Set, Effort: "high"}); !strings.Contains(v, " Opus 5.6 · high · plan "+glyphs.SepLeft) {
		t.Errorf("its effort: not told:\n%s", v)
	}
	lipgloss.SetColorProfile(termenv.ANSI)
	for effort, style := range map[string]lipgloss.Style{"low": theme.Dim, "medium": theme.Green, "high": theme.Yellow, "xhigh": theme.Red, "max": theme.Magenta} {
		events(m, l, wire.Event{Kind: wire.Set, Effort: effort})
		want := theme.Dim.Render("Opus 5.6") + theme.Dim.Render(" · ") + style.Faint(true).Render(effort) + theme.Dim.Render(" · ") + theme.Cyan.Render("plan")
		if m.runsOn() != want {
			t.Errorf("%s: not in its color", effort)
		}
	}
	events(m, l, wire.Event{Kind: wire.Set, Mode: "auto"})
	if !strings.Contains(m.runsOn(), theme.Cyan.Faint(true).Render("auto")) {
		t.Error("auto: not dim")
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	if v := events(m, l, wire.Event{Kind: wire.Set, Mode: "default", Effort: wire.NoEffort}); !strings.Contains(v, " Opus 5.6 "+glyphs.SepLeft) {
		t.Errorf("asking first: not told:\n%s", v)
	}
	// What's told there first: a note too long to leave it room.
	m.say("%s", strings.Repeat("told ", 60))
	if v := bottom(); !strings.Contains(v, "told told") || strings.Contains(v, "Opus 5.6") || ui.Width(v) > 160 {
		t.Errorf("a long note: %s", v)
	}
	m.note = ""
	pickKey(t, m, "pr:acme/api#4127")
	m.live = nil
	m.where = func(string) (string, string) { return "", "" }
	session := m.selected().Session
	reply, _ := json.Marshal(wire.Reply{Agents: []wire.Info{{ID: session, Model: "claude-haiku-5-5", Mode: "acceptEdits", Names: map[string]string{"claude-haiku-5-5": "Haiku 5.5"}}}})
	s.replies["agent_running"] = string(reply)
	showTab(m, tabMain)
	ask := m.askRunning()
	if ask == nil || m.askRunning() != nil {
		t.Fatal("not asked, or twice at once")
	}
	m.Update(ask())
	if v := bottom(); !strings.Contains(v, " Haiku 5.5 · accept edits "+glyphs.SepLeft) {
		t.Errorf("another tab: %s", v)
	}
	s.replies["agent_running"] = "!no daemon"
	m.Update(m.askRunning()())
	if v := bottom(); !strings.Contains(v, "Haiku 5.5") {
		t.Errorf("the daemon gone a moment: %s", v)
	}
	s.replies["agent_running"] = "{}"
	m.Update(m.askRunning()())
	if v := bottom(); strings.Contains(v, "Haiku 5.5") {
		t.Errorf("its agent gone: %s", v)
	}
}

// Its commands are listed as it tells them; /model is picked here, not sent.
func TestCommands(t *testing.T) {
	m, s, _ := liveModel(t)
	optionsTold(t, s)
	press(m, "i", "/")
	v := screen(m)
	wantIn(t, v, "/compact", "Free up context", "/mode ")
	m.ask.Input.SetValue("/model")
	m.ask.sel = -1
	press(m, "enter")
	if m.picker == nil || m.ask != nil || len(m.pending["1"]) > 0 || len(m.drafts) > 0 {
		t.Errorf("/model: picker %v, drafts %v", m.picker, m.drafts)
	}
}

// /effort sets at once; it's not sent.
func TestEffortSaid(t *testing.T) {
	m, s, _ := liveModel(t)
	optionsTold(t, s)
	press(m, "i", "/")
	m.ask.Input.SetValue("/effort high")
	m.ask.sel = -1
	press(m, "enter")
	if got := s.last(s.called); got != "agent_set 1 effort high" || m.ask != nil || len(m.pending["1"]) > 0 {
		t.Errorf("called %q, pending %v", got, m.pending)
	}
}

// A model's name is as its harness tells it; else its id.
func TestModelNamed(t *testing.T) {
	m, _, l := liveModel(t)
	o := wire.Options{Models: []wire.Choice{{Value: "default", Name: "Default (recommended)", Is: "acme/big-v2"}, {Value: "big", Name: "Acme Big", Is: "acme/big-v2"},
		{Value: "small-1", Name: "Acme Small"}, {Value: "default", Name: "Default", Is: "claude-opus-5-6"}}}
	m.running = map[string]wire.Info{"1": {Model: "small-1", Names: o.Names()}}
	for id, want := range map[string]string{"acme/big-v2": "Acme Big", "big": "Acme Big", "small-1": "Acme Small", "claude-opus-5-6": "claude-opus-5-6"} {
		if got := m.modelName(id); got != want {
			t.Errorf("%s: %q", id, got)
		}
	}
	events(m, l, wire.Event{Kind: wire.Set, Model: "acme/big-v2"})
	if got := ansi.Strip(m.runsOn()); !strings.HasPrefix(got, "Acme Big") {
		t.Errorf("bottom line: %q", got)
	}
	if got := ansi.Strip(costLines(&wire.Spent{Models: []wire.ModelSpent{{Model: "small-1", Cost: 1}}}, m.modelName)[0]); !strings.HasPrefix(got, "Acme Small") {
		t.Errorf("/cost: %q", got)
	}
}

// h unfolds the Agent tab's tools: commands whole, edits, what they
// returned; again folds them.
func TestToolsOpen(t *testing.T) {
	m, _, _ := liveModel(t)
	resize(m, 160, 60)
	m.logs["1"] = &agentLog{entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "Tell me"},
		{Kind: transcript.Tool, Name: "Bash", Text: "make …", Input: `{"command":"make \\\n  all \u001b[31m"}`},
		{Kind: transcript.Result, Text: strings.Repeat("built\n", 20) + "end", Lines: 21},
		{Kind: transcript.Tool, Name: "Edit", Text: "/x.go", Input: `{"file_path":"/x.go","old_string":"was","new_string":"now"}`},
		{Kind: transcript.Result, Text: "Updated", Lines: 1}}}
	if v := screen(m); !strings.Contains(v, "Ran 1 command, edited 1 file") || strings.Contains(v, "- was") {
		t.Fatalf("folded:\n%s", v)
	}
	press(m, "h")
	v := m.View()
	if strings.Contains(v, "all \x1b[31m") {
		t.Error("its input's escapes kept")
	}
	v = ansi.Strip(v)
	wantIn(t, v, "\uf5f6 Bash make \\", "all", "╰─ built", "… +9 lines", "\uf5f6 Edit /x.go", "- was", "+ now", "╰─ Updated")
	press(m, "h")
	if v := screen(m); strings.Contains(v, "- was") {
		t.Error("not folded again")
	}
}

// Calls made at once: one line down their results, unfolded by h or by the
// search
func TestResultsInARow(t *testing.T) {
	entries := []transcript.Entry{{Kind: transcript.Tool, Name: "Bash", Text: "a", Input: `{"command":"a"}`},
		{Kind: transcript.Tool, Name: "Bash", Text: "b", Input: `{"command":"b"}`},
		{Kind: transcript.Result, Text: "one\ntwo", Lines: 2}, {Kind: transcript.Result, Text: "three\nfour", Lines: 2}}
	want := glyphs.Bullet + " Bash a\n" + glyphs.BulletTie + " Bash b\n├─ one\n│  two\n│\n╰─ three\n   four"
	trimmed := func(lines []string) string {
		for i, l := range lines {
			lines[i] = strings.TrimRight(ansi.Strip(l), " ")
		}
		return strings.TrimSpace(strings.Join(lines, "\n"))
	}
	turns := turnsIn(entries, 60, turnsView{open: true})
	if len(turns) != 1 || trimmed(turns[0]) != want {
		t.Errorf("open: %q, want %q", turns, want)
	}
	if got := trimmed(runWhole(entries, 60)); got != want {
		t.Errorf("found: %q, want %q", got, want)
	}
}

// The hint unfolding a failure is dimmer than the rest of the line.
func TestToolsHintDimmer(t *testing.T) {
	wasSoft := theme.Soft
	colorsOn(t, termenv.TrueColor)
	defer func() { theme.Soft = wasSoft }()
	theme.Soft = lipgloss.NewStyle().Foreground(lipgloss.Color("#777777"))
	tool := transcript.Entry{Kind: transcript.Tool, Name: "Bash", Text: "make"}
	lines := transcriptTurns([]transcript.Entry{{Kind: transcript.Prompt, Text: "Go"}, tool, tool, {Kind: transcript.Result, Text: "boom", Error: true}}, 60, false)[0]
	line := lines[len(lines)-1]
	if hint := strings.TrimSuffix(hintTools(), "\x1b[0m"); !strings.HasPrefix(hint, "\x1b[2;") || !strings.Contains(line, hint) {
		t.Errorf("not dimmer: %q", line)
	}
}

// A failure's output shows whole, wrapped; a success's is cut to its first
// lines.
func TestFailureWhole(t *testing.T) {
	long := strings.Repeat("word ", 30) + "tail"
	text := strings.Repeat("line\n", 30) + long + "\nend"
	turn := func(failed, open bool) string {
		return plainText(transcriptTurns([]transcript.Entry{{Kind: transcript.Tool, Name: "Bash", Text: "make", Input: `{"command":"make"}`},
			{Kind: transcript.Result, Text: text, Lines: 32, Error: failed}}, 60, open)[0])
	}
	if got := turn(true, true); !strings.Contains(got, "tail") || !strings.Contains(got, "end") || strings.Contains(got, "…") {
		t.Errorf("a failure cut:\n%s", got)
	}
	if got := turn(false, true); strings.Contains(got, "tail") || !strings.Contains(got, "… +20 lines") {
		t.Errorf("a success not cut:\n%s", got)
	}
	for _, failed := range []bool{true, false} {
		if got := turn(failed, false); !strings.Contains(got, "… +31 lines · h to show") {
			t.Errorf("a tool alone, folded (failed: %v), no key told:\n%s", failed, got)
		}
	}
}
