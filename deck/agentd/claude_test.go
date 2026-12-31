package agentd

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"deck/agentd/wire"
)

// recorded: the events the adapter reads from testdata/claude/<name>, a line
// each, as short as tells them apart; pieces of a message joined.
func recorded(t *testing.T, c *claude, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "claude", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	pieces := ""
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		for _, e := range c.read([]byte(l)) {
			if e.Kind == Delta {
				pieces += e.Text
				continue
			}
			if e.Kind == controlled { // our own requests' answers
				continue
			}
			s := e.Kind
			switch e.Kind {
			case Init:
				s += " " + e.Session
			case Message:
				if e.Parent == "" && pieces != e.Text {
					t.Errorf("%s: its pieces %q, whole %q", name, pieces, e.Text)
				}
				pieces = ""
				s += " " + strings.Join(strings.Fields(e.Text), " ")
			case Tool:
				s += " " + e.Tool + " " + e.ToolID
			case Result:
				s += " " + e.ToolID + " " + cutTo(strings.Join(strings.Fields(e.Text), " "), 30)
			case Asked, Answered:
				s += " " + e.Ask.ID + " " + e.Ask.Tool
			case Over:
				if e.Interrupted {
					s += " interrupted"
				}
				if e.Failed {
					s += " failed: " + e.Text
				}
			}
			if e.Parent != "" {
				s = "(" + e.Parent + ") " + s
			}
			out = append(out, s)
		}
	}
	return out
}

func cutTo(s string, n int) string { return s[:min(n, len(s))] }

func TestClaudeRead(t *testing.T) {
	for name, want := range map[string][]string{
		"turn": {"init session-1", "turn", "message hello", "over", "init session-1", "turn", "message again", "over"},
		"tool": {"init session-1", "turn", "tool Write tool-1", "asked r1 Write", "tool Read tool-2",
			"result tool-1 File created successfully at: ", "result tool-2 1 one", "turn",
			"message Now I'll edit it to change 'one' to 'two':", "tool Edit tool-3", "asked r1 Edit", "result tool-3 The file /work/tool-allow/a.tx",
			"turn", "message Done.", "over"},
		"background": {"init session-1", "turn", "tool Bash tool-1", "result tool-1 Command running in background ", "turn",
			"message Started.", "over", "init session-1", "turn", "message Finished.", "over"},
		"commands": {"init session-1", "turn", "message hello", "over", "init session-1", "turn", "message skill ran", "over",
			"init session-1", "compacted", "over", "init session-2", "over"},
	} {
		if got := recorded(t, &claude{}, name); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	c := &claude{}
	c.interrupt()
	if got, want := recorded(t, c, "pending"), []string{"init session-1", "turn", "tool Bash tool-1", "asked r1 Bash", "answered r1 ",
		"result tool-1 The user doesn't want to proce", "over interrupted", "init session-1", "turn", "message still here", "over"}; !reflect.DeepEqual(got, want) {
		t.Errorf("pending:\n%s", strings.Join(got, "\n"))
	}
	// A subagent's: told by the call running it
	got := recorded(t, &claude{}, "subagent")
	if want := []string{"init session-1", "turn", "tool Agent tool-1", "(tool-1) tool Bash tool-2",
		"(tool-1) result tool-2 from-the-subagent"}; len(got) < 6 || !reflect.DeepEqual(got[:5], want) || !strings.HasPrefix(got[5], "result tool-1 ") {
		t.Errorf("subagent: %q", got)
	}
}

// An interrupt ends its turn as an error does: told apart by our asking
func TestClaudeInterrupted(t *testing.T) {
	file, _ := os.ReadFile("testdata/claude/interrupt.jsonl")
	ends := func(c *claude) []Event {
		var out []Event
		for _, l := range strings.Split(string(file), "\n") {
			for _, e := range c.read([]byte(l)) {
				if e.Kind == Over {
					out = append(out, e)
				}
			}
		}
		return out
	}
	asked := &claude{}
	if b := string(asked.interrupt()); !strings.Contains(b, `"subtype":"interrupt"`) || !strings.Contains(b, `"request_id":"deck-1"`) {
		t.Errorf("asked: %s", b)
	}
	if got := ends(asked); len(got) != 2 || !got[0].Interrupted || got[1].Interrupted || got[1].Failed {
		t.Errorf("asked: %+v", got)
	}
	if got := ends(&claude{}); len(got) != 2 || got[0].Interrupted || !got[0].Failed || got[0].Text == "" {
		t.Errorf("not asked: %+v", got)
	}
}

// Images: in the prompt, before its text; what's not one: refused
func TestClaudePrompt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.png")
	_ = os.WriteFile(file, []byte("png"), 0o644)
	b, err := (&claude{}).prompt("See", []string{file})
	want := `"content":[{"source":{"data":"cG5n","media_type":"image/png","type":"base64"},"type":"image"},{"text":"See","type":"text"}]`
	if err != nil || !strings.Contains(string(b), want) {
		t.Errorf("%s %v", b, err)
	}
	for _, f := range []string{"/nope.png", "/etc/passwd"} {
		if _, err := (&claude{}).prompt("See", []string{f}); err == nil {
			t.Errorf("%s: taken", f)
		}
	}
}

// What it suggests to stop asking: its rules alone, else its mode; an answer:
// its input sent back when not changed
func TestClaudeAnswer(t *testing.T) {
	rule, dir, mode := `{"type":"addRules","rules":[]}`, `{"type":"addDirectories","directories":["/"]}`, `{"type":"setMode","mode":"acceptEdits"}`
	for _, c := range [][]string{{rule + "," + dir + "," + mode, "[" + rule + "]"}, {dir + "," + mode, "[" + mode + "]"}, {dir, "null"}, {"", "null"}} {
		e := (&claude{}).read([]byte(`{"type":"control_request","request_id":"r","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"},"permission_suggestions":[` + c[0] + `]}}`))
		if len(e) != 1 || string(e[0].Ask.Rules) != c[1] {
			t.Errorf("%s: %+v", c[0], e)
		}
	}
	ask := wire.Ask{ID: "r", Tool: "Bash", Input: []byte(`{"command":"ls"}`)}
	for _, c := range [][]string{
		{`{"behavior":"allow"}`, `"response":{"behavior":"allow","updatedInput":{"command":"ls"}}`},
		{`{"behavior":"allow","updatedInput":{"command":"pwd"}}`, `"updatedInput":{"command":"pwd"}`},
		{`{"behavior":"deny","message":"no"}`, `"response":{"behavior":"deny","message":"no"}`},
	} {
		if b, err := (&claude{}).answer(ask, []byte(c[0])); err != nil || !strings.Contains(string(b), c[1]) || !strings.Contains(string(b), `"request_id":"r"`) {
			t.Errorf("%s: %s %v", c[0], b, err)
		}
	}
	for _, bad := range []string{"", "{}", `{"behavior":"maybe"}`} {
		if _, err := (&claude{}).answer(ask, []byte(bad)); err == nil {
			t.Errorf("%q: taken", bad)
		}
	}
}

func TestClaudeCommand(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	line := strings.Join((&claude{}).command("id", Request{}), " ")
	if !strings.HasSuffix(line, "--session-id id") || strings.Contains(line, "--settings") {
		t.Error(line)
	}
	_ = os.MkdirAll(filepath.Join(config, "claude"), 0o755)
	_ = os.WriteFile(filepath.Join(config, "claude", "settings.json"), []byte("{}"), 0o644)
	line = strings.Join((&claude{}).command("id", Request{Resume: "id", Context: "Mind this", Args: []string{"--model", "opus"}}), " ")
	if !strings.HasSuffix(line, "--settings "+config+"/claude/settings.json --model opus --append-system-prompt Mind this --resume id") {
		t.Error(line)
	}
}

// On a claude stub, each prompt answered by the recorded turn. Its hooks not
// heard, its subagents' are
func TestClaudeRun(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	b, _ := os.ReadFile("testdata/claude/turn.jsonl")
	lines := strings.SplitAfter(string(b), "\n")
	turn := ""
	for _, l := range lines[1:] { // the greeting's answer first; then two turns
		turn += l
		if strings.Contains(l, `"type": "result"`) {
			break
		}
	}
	_ = os.WriteFile(filepath.Join(w.dir, "turn"), []byte(turn), 0o644)
	w.fakeClaude(`#!/bin/bash
echo "$*" >>"$HOME/args"
while read -r l; do
  echo "$l" >>"$HOME/told"
  hook() { echo "$2" | "$DECK_BIN" agent claude-hook "$1"; }
  case $l in
  *'"type":"user"'*) cat "$HOME/turn" ;;
  esac
  case $l in
  *HOOKS*) hook attention '{"session_id":"other","tool_name":"Bash"}'; hook end '{"session_id":"'$DECK_AGENT'"}'
    hook subagent '{"session_id":"other","agent_id":"sub","hook_event_name":"SubagentStart"}'; touch "$HOME/hooked" ;;
  esac
done
`)
	w.daemon()
	id, err := w.cli("spawn", "--harness", "claude", "Say hello")
	if err != nil {
		t.Fatal(id)
	}
	w.until("listed done", func() bool { return w.listed() == "done project" })
	args, _ := os.ReadFile(filepath.Join(w.dir, "args"))
	told, _ := os.ReadFile(filepath.Join(w.dir, "told"))
	if !strings.Contains(string(args), "--session-id "+id) {
		t.Errorf("run as %s", args)
	}
	if l := strings.Split(string(told), "\n"); !strings.Contains(l[0], "initialize") || !strings.Contains(l[1], "Say hello") {
		t.Errorf("told %s", told)
	}
	c := w.client()
	r := w.ask(c, Request{Do: "watch", Agent: id})
	if len(r.Turn) != 2 || r.Turn[1].Text != "hello" || r.Agents[0].Session != "session-1" {
		t.Errorf("its turn: %+v", r)
	}

	// its transcript: its session's, where it was started.
	b, _ = os.ReadFile(filepath.Join(w.dir, "run", "agents", id))
	if f := strings.Fields(string(b)); len(f) != 15 || f[7] != claudeTranscript(w.project, "session-1") || f[14] != "yes" {
		t.Errorf("its state file: %s", b)
	}

	w.ask(w.client(), Request{Do: "prompt", Agent: id, Prompt: "HOOKS"})
	w.until("its hooks run", func() bool { return exists(filepath.Join(w.dir, "hooked")) })
	// its turn over, a subagent at work: running
	w.until("listed running", func() bool { return w.listed() == "running project" })
	files, _ := filepath.Glob(filepath.Join(w.dir, "run", "agents", "[^.]*"))
	if len(files) != 2 { // its state file, its subagents'
		t.Errorf("state files: %q", files)
	}
	w.ask(c, Request{Do: "stop", Agent: id})

	// Resumed: from its transcript, in its directory
	const old = "01234567-89ab-cdef-0123-456789abcdef"
	if out, err := w.cli("spawn", "--harness", "claude", "--resume", old); err == nil || !strings.Contains(out, "no Claude session") {
		t.Errorf("no transcript: %q", out)
	}
	transcript := claudeTranscript(w.project, old)
	_ = os.MkdirAll(filepath.Dir(transcript), 0o755)
	_ = os.WriteFile(transcript, []byte("{}\n"), 0o644)
	if out, err := w.cli("spawn", "--harness", "claude", "--resume", old); err != nil || out != old {
		t.Errorf("resumed: %q %v", out, err)
	}
	w.until("run with --resume", func() bool {
		b, _ := os.ReadFile(filepath.Join(w.dir, "args"))
		return strings.Contains(string(b), "--resume "+old)
	})
	for range 2 {
		if out, err := w.cli("spawn", "--harness", "claude", "--resume", old); err == nil || !strings.Contains(out, "running already") {
			t.Errorf("resumed twice: %q", out)
		}
	}
	w.ask(c, Request{Do: "stop", Agent: old})
	if out, err := w.cli("spawn", "--harness", "claude", "--resume", old); err != nil {
		t.Errorf("resumed again, stopped: %q", out)
	}
	_ = exec.Command(w.deck, "agentd", "stop", old).Run()
}

// Its transcript, once it has cd'd: where it's written all the same
func TestClaudeWritten(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	said := func() string {
		t.Helper()
		e := (&claude{}).read([]byte(`{"type":"system","subtype":"init","session_id":"s","cwd":"/work/project/sub"}`))
		if len(e) != 1 {
			t.Fatalf("%+v", e)
		}
		return e[0].Transcript
	}
	if got := said(); got != "" {
		t.Errorf("not written yet: %q", got)
	}
	for _, dir := range []string{"/work/project", "/work/project/sub"} { // its own directory's first
		want := claudeTranscript(dir, "s")
		_ = os.MkdirAll(filepath.Dir(want), 0o755)
		_ = os.WriteFile(want, nil, 0o644)
		if got := said(); got != want {
			t.Errorf("written in %s: %q", dir, got)
		}
	}
}

// Its answers to ours, its settings as they change, a note's result: no turn's
func TestClaudeSettings(t *testing.T) {
	c := &claude{}
	read := func(l string) Event {
		t.Helper()
		e := c.read([]byte(l))
		if len(e) != 1 {
			t.Fatalf("%s: %+v", l, e)
		}
		return e[0]
	}
	e := read(`{"type":"control_response","response":{"subtype":"success","request_id":"deck-1","response":{"current_permission_mode":"default",
		"commands":[{"name":"compact","description":"Free up","argumentHint":"[what to keep]","aliases":["shrink"]},{"name":"__x"},{"name":"agents","description":"(removed) y"},{"name":"color"}],
		"models":[{"value":"default","displayName":"Default","resolvedModel":"m1"}]}}}`)
	if e.Kind != controlled || e.Mode != "default" || len(e.Options.Commands) != 1 || e.Options.Commands[0].Hint != "[what to keep]" || strings.Join(e.Options.Commands[0].Aliases, " ") != "shrink" || e.Options.Models[0].Is != "m1" {
		t.Errorf("greeted: %+v %+v", e, e.Options)
	}
	if e := read(`{"type":"control_response","response":{"subtype":"error","request_id":"deck-2","error":"no such model"}}`); !e.Failed || e.Text != "no such model" || e.ToolID != "deck-2" {
		t.Errorf("refused: %+v", e)
	}
	if e := read(`{"type":"system","subtype":"status","permissionMode":"acceptEdits"}`); e.Kind != wire.Set || e.Mode != "acceptEdits" {
		t.Errorf("changed: %+v", e)
	}
	if e := read(`{"type":"control_response","response":{"subtype":"success","request_id":"deck-3","response":{"effective":{"effortLevel":"medium"},"applied":{"model":"m1","effort":"high"}}}}`); e.Model != "m1" || e.Effort != "high" {
		t.Errorf("looked: %+v", e)
	}
	if e := read(`{"type":"control_response","response":{"subtype":"success","request_id":"deck-4","response":{"applied":{"model":"m2","effort":null}}}}`); e.Effort != wire.NoEffort {
		t.Errorf("a model without: %+v", e)
	}
	c.note("x")
	const none = `{"type":"result","subtype":"success","num_turns":0}`
	if e := c.read([]byte(none)); len(e) != 0 {
		t.Errorf("a note's result: %+v", e)
	}
	if e := read(none); e.Kind != Over { // /clear's
		t.Errorf("a command's: %+v", e)
	}
	got := strings.Join(c.settled([]string{"--model", "a", "--permission-mode", "plan", "--effort", "low"}, "b", "default", wire.NoEffort), " ")
	if got != "--effort low --model b --permission-mode manual" {
		t.Errorf("settled: %q", got)
	}
	if got := strings.Join(c.settled([]string{"--effort", "low"}, "", "", "max"), " "); got != "--effort max" {
		t.Errorf("settled, its effort set: %q", got)
	}
	o := wire.Options{Models: []wire.Choice{{Value: "big", Is: "m1", Efforts: []string{"low", "high"}}, {Value: "small", Is: "m2"}}}
	for model, want := range map[string]int{"m1": 2, "big": 2, "m2": 0, "": 5, "m3": 5} {
		if got := o.EffortsOf(model); len(got) != want {
			t.Errorf("%q takes %q", model, got)
		}
	}
}

// On the session since /clear, not the one it began with; nothing said in
// it, a new one, by its name
func TestClaudeClearedResumed(t *testing.T) {
	if apart(t) {
		return
	}
	const began, cleared, empty = "01234567-89ab-cdef-0123-456789abcdef", "11234567-89ab-cdef-0123-456789abcdef", "21234567-89ab-cdef-0123-456789abcdef"
	w := newWorld(t)
	w.fakeClaude("#!/bin/sh\necho \"$*\" >>\"$HOME/args\"\nexec cat >/dev/null\n")
	for _, id := range []string{began, cleared} {
		transcript := claudeTranscript(w.project, id)
		_ = os.MkdirAll(filepath.Dir(transcript), 0o755)
		_ = os.WriteFile(transcript, []byte("{}\n"), 0o644)
	}
	for _, k := range []wire.Kept{{ID: began, Session: cleared}, {ID: "31234567-89ab-cdef-0123-456789abcdef", Session: empty}} {
		k.Harness, k.Dir, k.State = "claude", w.project, "idle"
		if err := k.Keep(); err != nil {
			t.Fatal(err)
		}
	}
	w.daemon()
	args := ""
	w.until("both resumed", func() bool {
		b, _ := os.ReadFile(filepath.Join(w.dir, "args"))
		args = string(b)
		return strings.Count(args, "\n") == 2
	})
	if !strings.Contains(args, "--resume "+cleared+"\n") || !strings.Contains(args, "--session-id "+empty+"\n") {
		t.Errorf("run as:\n%s", args)
	}
	r := w.ask(w.client(), Request{Do: "list"})
	if len(r.Agents) != 2 {
		t.Fatalf("listed: %+v", r.Agents)
	}
	for _, a := range r.Agents {
		if a.ID == began && a.Session != cleared || a.ID != began && a.Session != empty {
			t.Errorf("listed: %+v", a)
		}
	}
}

// Handed over, its options are asked again: a new build may read more of them.
func TestClaudeGreetedAgain(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.fakeClaude(`#!/bin/bash
n=0
while read -r l; do
  id=$(grep -o 'deck-[0-9]*' <<<"$l" | head -1)
  case $l in
  *initialize*) n=$((n+1))
    echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'","response":{"commands":[{"name":"clear","aliases":["greeting'$n'"]}]}}}' ;;
  esac
done
`)
	w.daemon()
	id, err := w.cli("spawn", "--harness", "claude")
	if err != nil {
		t.Fatal(id)
	}
	told := func(alias string) {
		t.Helper()
		c := w.client()
		w.until(alias, func() bool {
			o := w.ask(c, Request{Do: "options", Agent: id}).Options
			return o != nil && len(o.Commands) == 1 && strings.Join(o.Commands[0].Aliases, " ") == alias
		})
	}
	told("greeting1")
	if out, err := w.cli("upgrade"); err != nil {
		t.Fatalf("upgrade: %s", out)
	}
	told("greeting2")
}

// Its context, asked once it's up, then as its messages tell (a subagent's
// aside), again once compacted or cleared.
func TestClaudeContext(t *testing.T) {
	if apart(t) {
		return
	}
	w := newWorld(t)
	w.fakeClaude(`#!/bin/bash
total=1000
use() { echo '{"type":"assistant","session_id":"s","parent_tool_use_id":'$2',"message":{"usage":{"input_tokens":1,"cache_creation_input_tokens":9,"cache_read_input_tokens":'$1',"output_tokens":7},"content":[]}}'; }
while read -r l; do
  id=$(grep -o 'deck-[0-9]*' <<<"$l" | head -1)
  case $l in
  *initialize*) echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'","response":{"models":[{"value":"big"}]}}}' ;;
  *get_context_usage*) echo asked >>"$HOME/asked"
    echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$id'","response":{"model":"other","totalTokens":'$total',"maxTokens":200000}}}' ;;
  *COMPACT*) total=500; use 90000 null; echo '{"type":"system","subtype":"compact_boundary","session_id":"s"}'; echo '{"type":"result","subtype":"success"}' ;;
  *'"type":"user"'*) use 49990 null; use 7000 '"tool"'; echo '{"type":"result","subtype":"success"}' ;;
  esac
done
`)
	w.daemon()
	id, err := w.cli("spawn", "--harness", "claude")
	if err != nil {
		t.Fatal(id)
	}
	c := w.client()
	told := func(tokens int) {
		t.Helper()
		var a Info
		w.until("told", func() bool {
			a = w.ask(c, Request{Do: "list"}).Agents[0]
			return a.Tokens == tokens
		})
		if a.Window != 200000 || a.Model == "other" {
			t.Errorf("told %+v", a)
		}
	}
	asked := func() int {
		b, _ := os.ReadFile(filepath.Join(w.dir, "asked"))
		return strings.Count(string(b), "asked")
	}
	told(1000)
	w.ask(c, Request{Do: "prompt", Agent: id, Prompt: "Go"})
	told(50000)
	if n := asked(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	w.ask(c, Request{Do: "prompt", Agent: id, Prompt: "COMPACT"})
	told(500)
	if n := asked(); n != 2 {
		t.Errorf("compacted: asked %d times", n)
	}
}

// Its MCP servers, asked and told (as 2.1.356 says it)
func TestClaudeMCP(t *testing.T) {
	c := &claude{}
	for what, want := range map[string]string{"status": `{"subtype":"mcp_status"}`, "reconnect": `{"serverName":"plum","subtype":"mcp_reconnect"}`,
		"enable": `{"enabled":true,"serverName":"plum","subtype":"mcp_toggle"}`, "disable": `{"enabled":false,"serverName":"plum","subtype":"mcp_toggle"}`,
		"login": `{"serverName":"plum","subtype":"mcp_authenticate"}`, "logout": `{"serverName":"plum","subtype":"mcp_clear_auth"}`} {
		if _, b := c.mcp(what, "plum"); !strings.Contains(string(b), want) {
			t.Errorf("%s: %s", what, b)
		}
	}
	if _, b := c.mcp("eat", "plum"); b != nil {
		t.Errorf("anything: %s", b)
	}
	e := c.read([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"deck-1","response":{"mcpServers":[{"name":"fake","status":"connected","transport":"stdio","scope":"user","tools":[{"name":"look","annotations":{}},{"name":"write"}]},{"name":"broken","status":"failed","error":"ENOENT"}]}}}`))[0]
	if len(e.Servers) != 2 || strings.Join(e.Servers[0].Tools, " ") != "look write" || e.Servers[1].Error != "ENOENT" || e.ToolID != "deck-1" {
		t.Errorf("told %+v", e)
	}
	e = c.read([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"deck-2","response":{"authUrl":"https://x.y/authorize"}}}`))[0]
	if e.URL != "https://x.y/authorize" {
		t.Errorf("its page: %+v", e)
	}
}

// What its session cost: each turn's end tells it; asked, by model
func TestClaudeCost(t *testing.T) {
	c := &claude{}
	if e := c.read([]byte(`{"type":"result","subtype":"success","num_turns":2,"total_cost_usd":0.25}`)); len(e) != 1 || e[0].Kind != Over || e[0].Cost != 0.25 {
		t.Errorf("a turn's: %+v", e)
	}
	if _, b := c.cost(); !strings.Contains(string(b), `{"subtype":"get_usage"}`) {
		t.Errorf("asked %s", b)
	}
	e := c.read([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"u","response":{"session":{"total_cost_usd":1.5,
"total_api_duration_ms":9000,"total_duration_ms":4000,"total_lines_added":3,"total_lines_removed":1,"model_usage":{
"small":{"costUSD":0.5,"inputTokens":1,"outputTokens":2},"big":{"costUSD":1,"inputTokens":10,"outputTokens":20,"cacheReadInputTokens":30,"cacheCreationInputTokens":5}}},"subscription_type":null}}}`))
	s := e[0].Spent
	if s == nil || s.Cost != 1.5 || s.Requests != 9000 || s.Wall != 4000 || s.Added != 3 || len(s.Models) != 2 || s.Models[0] != (wire.ModelSpent{Model: "big", Cost: 1, In: 15, Out: 20, Cached: 30}) {
		t.Errorf("told %+v", s)
	}
	if e := c.read([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"x","response":{"session":"s"}}}`)); e[0].Spent != nil {
		t.Errorf("another's: %+v", e[0].Spent)
	}
}

// The account's usage limits, as Claude tells them: its session's, its week's;
// none told, nothing
func TestClaudeLimits(t *testing.T) {
	c := &claude{}
	e := c.read([]byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1798121400,"rateLimitType":"five_hour",
"unifiedWindows":{"five_hour":{"utilization":0.04,"resetsAt":1798121400,"status":"allowed"},"seven_day":{"utilization":0.5,"resetsAt":1798426800,"status":"allowed"}}},"session_id":"s"}`))
	if len(e) != 1 || e[0].Kind != limited || e[0].Limits == nil || e[0].Limits.At == 0 ||
		e[0].Limits.Session != (wire.Limit{Used: 0.04, Resets: 1798121400}) || e[0].Limits.Week != (wire.Limit{Used: 0.5, Resets: 1798426800}) {
		t.Errorf("told %+v", e)
	}
	if e := c.read([]byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"}}`)); len(e) != 0 {
		t.Errorf("none told: %+v", e)
	}
}

// fakeClaude: script, the claude found in w
func (w *world) fakeClaude(script string) {
	bin := filepath.Join(w.dir, ".local", "bin")
	_ = os.MkdirAll(bin, 0o755)
	_ = os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755)
}

// An interrupt as its turn just ended: not the next one's
func TestClaudeInterruptedLate(t *testing.T) {
	c := &claude{}
	end := func(result string) Event { return c.read([]byte(`{"type":"result",` + result + `}`))[0] }
	failure := `"subtype":"error_during_execution","is_error":true,"errors":["API down"]`
	end(`"subtype":"success"`)
	c.interrupt()
	c.read([]byte(`{"type":"system","subtype":"init","session_id":"s"}`))
	if e := end(failure); e.Interrupted || !e.Failed || e.Text != "API down" {
		t.Errorf("the next one's failure: %+v", e)
	}
	if _, err := c.prompt("Go on", nil); err != nil {
		t.Fatal(err)
	}
	c.interrupt() // before its turn's told
	c.read([]byte(`{"type":"system","subtype":"init","session_id":"s"}`))
	if e := end(failure); !e.Interrupted {
		t.Errorf("interrupted as it began: %+v", e)
	}
}
