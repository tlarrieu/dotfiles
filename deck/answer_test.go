package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"deck/agents"
)

// answerModel: the demo, its agent "api" (session 1) asking req
func answerModel(t *testing.T, req string) *model {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	_ = os.MkdirAll(requestsDir(), 0o755)
	m, _ := demoModel(t)
	resize(m, 160, 50)
	pick(t, m, "api")
	var r agentRequest
	if err := json.Unmarshal([]byte(req), &r); err != nil {
		t.Fatal(err)
	}
	m.requests["1"] = &r
	return m
}

// answered: the decision deck wrote for claude-ask
func answered(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(requestsDir(), "1.answer"))
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}
	var out struct {
		ID       string
		Decision map[string]any
	}
	_ = json.Unmarshal(data, &out)
	if out.ID != "p1" {
		t.Errorf("answer for %q", out.ID)
	}
	return out.Decision
}

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

const bashAsk = `{"id":"p1","tool":"Bash","input":{"command":"curl -sI https://example.com","description":"Fetch its headers"},` +
	`"rules":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"curl -sI https://example.com"}],"behavior":"allow","destination":"localSettings"}]}`

// Yes, yes for good (Claude's rule), no with what to do instead; live once i
// takes me in it
func TestAnswerPermission(t *testing.T) {
	m := answerModel(t, bashAsk)
	v := screen(m)
	wantIn(t, v, "Wants to use Bash", "curl -sI https://example.com", "Fetch its headers", "1. Yes",
		"2. Yes, and don't ask again for Bash(curl -sI https://example.com)", "3. No, and tell it what to do instead", "i to answer it")
	lipgloss.SetColorProfile(termenv.ANSI) // its border in the accent, faint (waiting on me)
	card, want := m.requestCard("1", 60), accent.Faint(true).Render("╭")
	lipgloss.SetColorProfile(termenv.Ascii)
	if !strings.HasPrefix(card[0], strings.TrimSuffix(want, "\x1b[0m")) {
		t.Errorf("its border not in the accent: %q, want %q…", card[0], want)
	}
	press(m, "2")
	if _, err := os.Stat(filepath.Join(requestsDir(), "1.answer")); err == nil {
		t.Fatal("answered, not in its card")
	}
	press(m, "i")
	if m.answer == nil || !shown(m, "enter take it") {
		t.Fatal("i: not in its card")
	}
	press(m, "2")
	if d := answered(t); d["behavior"] != "allow" || !strings.Contains(asJSON(d["updatedPermissions"]), "curl -sI") {
		t.Errorf("yes for good: %v", d)
	}
	if m.answer != nil || !shown(m, "answered, the agent taking it") {
		t.Error("still in it, answered")
	}
	m.gotRequest("1", nil)
	if shown(m, "Wants to use Bash") {
		t.Error("its card kept, gone")
	}
	m = answerModel(t, bashAsk)
	press(m, "i", "j", "j", "enter")
	typed(m, "use wget")
	press(m, "enter")
	if d := answered(t); d["behavior"] != "deny" || d["message"] != "use wget" {
		t.Errorf("no: %v", d)
	}
	// esc: out of it, still pending; gone meanwhile if its terminal
	// answered.
	m = answerModel(t, bashAsk)
	press(m, "i", "esc")
	if m.answer != nil || m.requests["1"] == nil {
		t.Error("esc: not out, or gone")
	}
	press(m, "i")
	m.gotRequest("1", nil)
	if m.answer != nil {
		t.Error("answered in its terminal: still in its card")
	}
}

// Questions: one at a time, a choice each (several, ticked, for a multi one),
// Other typed; sent once all are answered
func TestAnswerQuestions(t *testing.T) {
	m := answerModel(t, `{"id":"p1","tool":"AskUserQuestion","input":{"questions":[`+
		`{"question":"Which one?","header":"Pick","options":[{"label":"A","description":"first"},{"label":"B"}]},`+
		`{"question":"Which ones?","header":"Many","multiSelect":true,"options":[{"label":"X"},{"label":"Y"},{"label":"Z"}]},`+
		`{"question":"Anything else?","header":"Free","options":[{"label":"No"}]}]}}`)
	if v := screen(m); !strings.Contains(v, "Pick · 1/3") || !strings.Contains(v, "Which one?") ||
		!strings.Contains(v, "1. A  first") || !strings.Contains(v, "3. Other") {
		t.Fatalf("its first question:\n%s", v)
	}
	press(m, "i", "2")
	if v := screen(m); !strings.Contains(v, "Many · 2/3") || !strings.Contains(v, "[ ] X") {
		t.Fatalf("its second:\n%s", v)
	}
	press(m, " ", "j", "j", " ", "enter")
	press(m, "j", "enter")
	typed(m, "all good")
	press(m, "enter")
	d := answered(t)
	in, _ := d["updatedInput"].(map[string]any)
	if got := asJSON(in["answers"]); got != `{"Anything else?":"all good","Which one?":"B","Which ones?":"X, Z"}` || d["behavior"] != "allow" {
		t.Errorf("answers: %s (%v)", got, d)
	}
	if _, ok := in["questions"]; !ok {
		t.Error("its questions not sent back")
	}
}

// Other's field: right after its label, its placeholder's first letter as
// muted as the rest; what's typed plain, growing under itself. Under its label
// where there's no room
func TestAnswerField(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	m := answerModel(t, `{"id":"p1","tool":"AskUserQuestion","input":{"questions":[`+
		`{"question":"Which one?","header":"Pick","options":[{"label":"A"},{"label":"B"}]}]}}`)
	press(m, "i", "3")
	lineOf := func(text string) string {
		for _, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(ansi.Strip(l), text) {
				return l
			}
		}
		t.Fatalf("no %q:\n%s", text, screen(m))
		return ""
	}
	col := func(text string) int {
		before, _, _ := strings.Cut(ansi.Strip(lineOf(text)), text)
		return ansi.StringWidth(before)
	}
	if l := lineOf("3. Other  your answer"); !regexp.MustCompile(`\x1b\[2(;[0-9;]+)?my`).MatchString(l) || strings.Contains(l, "\x1b[7") {
		t.Errorf("its first letter: %q", l)
	}
	at := col("your answer")
	if c := cursorAt.Load(); c == nil || c[1] != at {
		t.Errorf("the cursor at %v, not on column %d", c, at)
	}
	typed(m, "hey")
	press(m, "home")
	if l := lineOf("3. Other  hey"); strings.Contains(l, "\x1b[2mh") {
		t.Errorf("typed: %q", l)
	}
	press(m, "end")
	typed(m, strings.Repeat(" word", 20)+" last")
	lineOf("3. Other  hey word")
	if l := ansi.Strip(lineOf("last")); strings.Contains(l, "Other") || !strings.HasPrefix(ansi.Cut(l, at, at+4), "word") {
		t.Errorf("its second line, not under the first:\n%s", screen(m))
	}

	a := &answering{text: promptInput("your answer")}
	a.text.Focus()
	if got := ansi.Strip(strings.Join(a.field("3. Other", "3. Other", 20), "\n")); !strings.HasPrefix(got, "3. Other\n   your answer") {
		t.Errorf("no room after it: %q", got)
	}
}

// How to answer it, after its header: the card as tall once in it
func TestAnswerHint(t *testing.T) {
	for head, req := range map[string]string{
		"Pick · i to answer it": `{"id":"p1","tool":"AskUserQuestion","input":{"questions":[` +
			`{"question":"Which one?","header":"Pick","options":[{"label":"A"},{"label":"B"}]}]}}`,
		"Wants to use Bash · i to answer it":       `{"id":"p1","tool":"Bash","input":{"command":"ls"}}`,
		"Ready to code? Its plan · i to answer it": `{"id":"p1","tool":"ExitPlanMode","input":{"plan":"Fix it"}}`,
	} {
		m := answerModel(t, req)
		if !shown(m, head) {
			t.Errorf("no %q:\n%s", head, screen(m))
		}
		tall := len(m.requestCard("1", 80))
		press(m, "i")
		if got := len(m.requestCard("1", 80)); got != tall || shown(m, "i to answer it") {
			t.Errorf("%q: %d lines, %d once in it:\n%s", head, tall, got, screen(m))
		}
	}
}

// A plan: shown, approved (edits auto-accepted, or each approved), else sent
// back with what to change
func TestAnswerPlan(t *testing.T) {
	plan := `{"id":"p1","tool":"ExitPlanMode","input":{"plan":"## Plan\n\n- fix the clamp"}}`
	m := answerModel(t, plan)
	if v := screen(m); !strings.Contains(v, "Ready to code? Its plan") || !strings.Contains(v, "fix the clamp") ||
		!strings.Contains(v, "1. Yes, and auto-accept edits") {
		t.Fatalf("its plan:\n%s", v)
	}
	press(m, "i", "1")
	if d := answered(t); d["behavior"] != "allow" || !strings.Contains(asJSON(d["updatedPermissions"]), "acceptEdits") {
		t.Errorf("auto-accept: %v", d)
	}
	m = answerModel(t, plan)
	press(m, "i", "3")
	typed(m, "smaller")
	press(m, "enter")
	if d := answered(t); d["behavior"] != "deny" || d["message"] != "smaller" {
		t.Errorf("keep planning: %v", d)
	}
}

// Deck running or not: one started later finds the request. Answered in its
// terminal: it steps aside
func TestClaudeAskHook(t *testing.T) {
	t.Setenv("DECK_AGENT", "") // run by an agent of the daemon's: not its
	runtime := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	_ = os.MkdirAll(filepath.Join(runtime, "agents"), 0o755)
	state := filepath.Join(runtime, "agents", "s1")
	payload := `{"session_id":"s1","prompt_id":"p","tool_name":"Bash","tool_input":{"command":"date"}}`
	// hook: deck agent claude-ask, in-process: waited on, what it told Claude
	type hook struct {
		done chan struct{}
		out  *strings.Builder
	}
	run := func() (hook, *strings.Builder) {
		h := hook{make(chan struct{}), &strings.Builder{}}
		go func() { defer close(h.done); agents.ClaudeAsk(strings.NewReader(payload), h.out) }()
		return h, h.out
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for range 100 {
			if ok() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("no %s", what)
	}
	_ = os.WriteFile(state, []byte("attention 1 2\n"), 0o644)
	cmd, out := run() // no deck running: for one started later
	request := filepath.Join(runtime, "agent-requests", "s1")
	var r agentRequest
	waitFor("request", func() bool { data, _ := os.ReadFile(request); return json.Unmarshal(data, &r) == nil && r.ID != "" })
	if r.Tool != "Bash" || !strings.Contains(string(r.Input), "date") {
		t.Errorf("request: %+v", r)
	}
	_ = os.WriteFile(request+".answer", []byte(`{"id":"`+r.ID+`","decision":{"behavior":"allow"}}`), 0o644)
	<-cmd.done
	if got := strings.TrimSpace(out.String()); got != `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` {
		t.Errorf("told Claude %q", got)
	}
	if _, err := os.Stat(request); err == nil {
		t.Error("its request left behind")
	}
	cmd, out = run()
	waitFor("request", func() bool { _, err := os.Stat(request); return err == nil })
	_ = os.WriteFile(state, []byte("running 1 2\n"), 0o644)
	<-cmd.done
	if out.Len() != 0 {
		t.Errorf("answered elsewhere: told %q", out)
	}
	// Stepping aside as the next one's asked: that one's request kept
	_ = os.WriteFile(state, []byte("attention 1 2\n"), 0o644)
	cmd, _ = run()
	waitFor("request", func() bool { _, err := os.Stat(request); return err == nil })
	_ = os.WriteFile(request, []byte(`{"id":"next","tool":"Bash"}`), 0o644)
	_ = os.WriteFile(state, []byte("running 1 2\n"), 0o644)
	<-cmd.done
	if data, _ := os.ReadFile(request); !strings.Contains(string(data), `"next"`) {
		t.Errorf("the next one's request gone: %q", data)
	}
}

// A multi question: a box ticked then unticked, none ticked: the one under the
// cursor taken
func TestAnswerUntick(t *testing.T) {
	m := answerModel(t, `{"id":"p1","tool":"AskUserQuestion","input":{"questions":[`+
		`{"question":"Which ones?","header":"Many","multiSelect":true,"options":[{"label":"X"},{"label":"Y"}]}]}}`)
	press(m, "i", " ", " ", "j", "enter")
	in, _ := answered(t)["updatedInput"].(map[string]any)
	if got := asJSON(in["answers"]); got != `{"Which ones?":"Y"}` {
		t.Errorf("answers: %s", got)
	}
}

// Questions asked without any: nothing to choose (its terminal answers it), esc
// out of it
func TestAnswerNoQuestions(t *testing.T) {
	m := answerModel(t, `{"id":"p1","tool":"AskUserQuestion","input":{"questions":[]}}`)
	press(m, "i", "j", "enter", "1", " ")
	if m.answer == nil {
		t.Fatal("left on a key but esc")
	}
	press(m, "esc")
	if m.answer != nil {
		t.Error("not left on esc")
	}
}

// What it asks is told whole: fields besides the main one, a change's lines
// past the first once unfolded
func TestAnswerToldWhole(t *testing.T) {
	m := answerModel(t, bashAsk)
	card := func(tool, input string) string {
		m.requests["1"] = &agentRequest{ID: "p1", Tool: tool, Input: json.RawMessage(input)}
		return plainText(m.requestCard("1", 60))
	}
	v := card("Bash", `{"command":"make","description":"Build","dangerouslyDisableSandbox":true,"run_in_background":false}`)
	wantIn(t, v, "dangerouslyDisableSandbox: true")
	if strings.Contains(v, "run_in_background") || strings.Contains(v, "description:") || strings.Contains(v, "h to show") {
		t.Errorf("told for nothing:\n%s", v)
	}
	wantIn(t, card("mcp__tracker__request", `{"url":"https://example.com","method":"DELETE","dry_run":false,"body":{"all":true}}`),
		"method: DELETE", "dry_run: false", `body: {"all":true}`)
	wantIn(t, card("Edit", `{"file_path":"a.rb","old_string":"x","new_string":"y","replace_all":true}`), "every occurrence")
	long := `{"file_path":"b.rb","content":"` + strings.Repeat("line\\n", 40) + strings.Repeat("x", 70) + `END"}`
	v = card("Write", long)
	wantIn(t, v, "+21 lines", "h to show it whole")
	press(m, "i", "h")
	v = card("Write", long)
	wantIn(t, v, "END")
	if strings.Contains(v, "h to show") {
		t.Errorf("whole, still told to unfold:\n%s", v)
	}
}
