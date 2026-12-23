package main

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/agentd/wire"
	"deck/transcript"
)

func optionsTold(t *testing.T, s *stubs) {
	t.Helper()
	b, _ := json.Marshal(wire.Reply{Agents: []wire.Info{{ID: "1", Model: "us.anthropic.claude-opus-5-6", Mode: "plan", Effort: "high"}},
		Options: &wire.Options{Models: []wire.Choice{{Value: "default", Name: "Default", Is: "us.anthropic.claude-opus-5-6", Efforts: []string{"low", "medium", "high"}}, {Value: "sonnet", Name: "Sonnet", About: "Simpler tasks"}},
			Commands: []wire.Choice{{Value: "compact", About: "Free up context"}, {Value: "model", About: "Set the model"}}}})
	s.replies["agent_options"] = string(b)
}

// m, M, E: its models, its modes, its efforts, the cursor on the one it's on; picked: set; refused:
// told. What it runs on: on its prompt box; shift+tab: its next mode
func TestSettle(t *testing.T) {
	m, s, l := liveModel(t)
	optionsTold(t, s)
	press(m, "m")
	if m.picker == nil || len(m.picker.items) != 2 || !m.picker.items[0].checked || m.picker.items[1].checked {
		t.Fatalf("models: %+v", m.picker)
	}
	press(m, "2")
	if got := s.last(s.called); got != "agent_set 1 model sonnet" || !strings.Contains(s.last(s.told), "Its model: Sonnet") {
		t.Errorf("picked: %q, said %q", got, s.last(s.told))
	}
	press(m, "E")
	if m.picker == nil || len(m.picker.items) != 3 || !m.picker.items[2].checked || m.picker.sel != 2 {
		t.Fatalf("efforts: %+v", m.picker)
	}
	press(m, "1")
	if got := s.last(s.called); got != "agent_set 1 effort low" {
		t.Errorf("an effort picked: %q", got)
	}
	s.replies["agent_set"] = "!auto mode unavailable for this model"
	press(m, "M")
	if m.picker == nil || !m.picker.items[2].checked {
		t.Fatalf("modes: %+v", m.picker)
	}
	press(m, "4")
	if s.last(s.called) != "agent_set 1 mode auto" || !strings.Contains(s.last(s.failed), "auto mode unavailable") {
		t.Errorf("refused: %q, said %q", s.last(s.called), s.last(s.failed))
	}
	delete(s.replies, "agent_set")

	bottom := func() string { // (its last line)
		lines := strings.Split(strings.TrimRight(ansi.Strip(m.View()), "\n"), "\n")
		return lines[len(lines)-1]
	}
	m.note = ""
	v := events(m, l, wire.Event{Kind: wire.Set, Model: "us.anthropic.claude-opus-5-6-20261001-v1:0", Mode: "plan"})
	if !strings.Contains(bottom(), " opus-5-6 · plan "+sepLeft) || strings.Count(v, "opus-5-6 · plan") != 1 {
		t.Errorf("not in the bottom line alone:\n%s", v)
	}
	press(m, "i")
	if v := bottom(); !strings.Contains(v, " opus-5-6 · plan "+sepLeft) {
		t.Errorf("its prompt open: %s", v)
	}
	press(m, "shift+tab")
	if got := s.last(s.called); got != "agent_set 1 mode default" {
		t.Errorf("shift+tab: %q", got)
	}
	if v := events(m, l, wire.Event{Kind: wire.Set, Effort: "high"}); !strings.Contains(v, " opus-5-6 · high · plan "+sepLeft) {
		t.Errorf("its effort: not told:\n%s", v)
	}
	lipgloss.SetColorProfile(termenv.ANSI)
	for effort, style := range map[string]lipgloss.Style{"low": dim, "medium": green, "high": yellow, "xhigh": red, "max": magenta} {
		events(m, l, wire.Event{Kind: wire.Set, Effort: effort})
		want := dim.Render("opus-5-6") + dim.Render(" · ") + style.Faint(true).Render(effort) + dim.Render(" · ") + cyan.Render("plan")
		if m.runsOn() != want {
			t.Errorf("%s: not in its color", effort)
		}
	}
	events(m, l, wire.Event{Kind: wire.Set, Mode: "auto"})
	if !strings.Contains(m.runsOn(), cyan.Faint(true).Render("auto")) {
		t.Error("auto: not dim")
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	if v := events(m, l, wire.Event{Kind: wire.Set, Mode: "default", Effort: wire.NoEffort}); !strings.Contains(v, " opus-5-6 "+sepLeft) {
		t.Errorf("asking first: not told:\n%s", v)
	}
	// What's told there first: a note too long to leave it room
	m.say("%s", strings.Repeat("told ", 60))
	if v := bottom(); !strings.Contains(v, "told told") || strings.Contains(v, "opus-5-6") || w(v) > 160 {
		t.Errorf("a long note: %s", v)
	}
	m.note = ""
	// Another tab, another row's agent, not watched: as the daemon lists it
	pickKey(t, m, "pr:acme/api#4127")
	m.live = nil
	m.where = func(string) (string, string) { return "", "" }
	session := m.selected().Session
	reply, _ := json.Marshal(wire.Reply{Agents: []wire.Info{{ID: session, Model: "claude-haiku-5-5", Mode: "acceptEdits"}}})
	s.replies["agent_running"] = string(reply)
	showTab(m, tabMain)
	ask := m.askRunning()
	if ask == nil || m.askRunning() != nil {
		t.Fatal("not asked, or twice at once")
	}
	m.Update(ask())
	if v := bottom(); !strings.Contains(v, " haiku-5-5 · accept edits "+sepLeft) {
		t.Errorf("another tab: %s", v)
	}
	s.replies["agent_running"] = "!no daemon"
	m.Update(m.askRunning()())
	if v := bottom(); !strings.Contains(v, "haiku-5-5") {
		t.Errorf("the daemon gone a moment: %s", v)
	}
	s.replies["agent_running"] = "{}"
	m.Update(m.askRunning()())
	if v := bottom(); strings.Contains(v, "haiku-5-5") {
		t.Errorf("its agent gone: %s", v)
	}
}

// Its commands, as it tells them, listed once / is typed; /model: picked
// here, not sent
func TestCommands(t *testing.T) {
	m, s, _ := liveModel(t)
	optionsTold(t, s)
	press(m, "i", "/")
	v := ansi.Strip(m.View())
	for _, want := range []string{"/compact", "Free up context", "/mode "} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	m.ask.input.SetValue("/model")
	m.ask.sel = -1
	press(m, "enter")
	if m.picker == nil || m.ask != nil || len(m.pending["1"]) > 0 || len(m.drafts) > 0 {
		t.Errorf("/model: picker %v, drafts %v", m.picker, m.drafts)
	}
}

// /effort high: set at once, not sent
func TestEffortSaid(t *testing.T) {
	m, s, _ := liveModel(t)
	optionsTold(t, s)
	press(m, "i", "/")
	m.ask.input.SetValue("/effort high")
	m.ask.sel = -1
	press(m, "enter")
	if got := s.last(s.called); got != "agent_set 1 effort high" || m.ask != nil || len(m.pending["1"]) > 0 {
		t.Errorf("called %q, pending %v", got, m.pending)
	}
}

func TestModelName(t *testing.T) {
	for id, want := range map[string]string{"us.anthropic.claude-haiku-4-5-20251001-v1:0": "haiku-4-5", "claude-opus-5-6": "opus-5-6",
		"claude-sonnet-5-6[1m]": "sonnet-5-6", "other": "other"} {
		if got := modelName(id); got != want {
			t.Errorf("%s: %q", id, got)
		}
	}
}

// h on the Agent tab: its tools unfolded: commands whole, edits' changes,
// what they returned; again: folded
func TestToolsOpen(t *testing.T) {
	m, _, _ := liveModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 60})
	m.logs["1"] = &agentLog{entries: []transcript.Entry{{Kind: transcript.Prompt, Text: "Tell me"},
		{Kind: transcript.Tool, Name: "Bash", Text: "make …", Input: `{"command":"make \\\n  all \u001b[31m"}`},
		{Kind: transcript.Result, Text: strings.Repeat("built\n", 20) + "end", Lines: 21},
		{Kind: transcript.Tool, Name: "Edit", Text: "/x.go", Input: `{"file_path":"/x.go","old_string":"was","new_string":"now"}`},
		{Kind: transcript.Result, Text: "Updated", Lines: 1}}}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Ran 1 command, edited 1 file") || strings.Contains(v, "- was") {
		t.Fatalf("folded:\n%s", v)
	}
	press(m, "h")
	v := m.View()
	if strings.Contains(v, "all \x1b[31m") {
		t.Error("its input's escapes kept")
	}
	v = ansi.Strip(v)
	for _, want := range []string{"● Bash make \\", "all", "⎿ built", "… +9 lines", "● Edit /x.go", "- was", "+ now", "⎿ Updated"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q:\n%s", want, v)
		}
	}
	press(m, "h")
	if v := ansi.Strip(m.View()); strings.Contains(v, "- was") {
		t.Error("not folded again")
	}
}
