package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func appendLines(t *testing.T, file string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = f.WriteString(strings.Join(lines, "\n") + "\n")
}

// Told over by a notification (queued), told to go on since, failed, run by
// a call that returned, started itself, left by a process gone
func TestCrews(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	at := func(s int) string { return time.Unix(1_800_000_000+int64(s), 0).UTC().Format(time.RFC3339) }
	add := func(file string, lines ...string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		appendLines(t, file, lines...)
	}
	kid := func(id string) string { return filepath.Join(dir, "s", "subagents", "agent-"+id+".jsonl") }
	start := func(id string, s int) {
		add(strings.TrimSuffix(kid(id), ".jsonl")+".meta.json", `{"description":"Look at `+id+`","toolUseId":"toolu_`+id+`"}`)
		add(kid(id), `{"type":"user","isSidechain":true,"timestamp":"`+at(s)+`","message":{"content":"Go"}}`)
	}
	tool := func(id string, s int, name, input string) {
		add(kid(id), `{"type":"assistant","isSidechain":true,"timestamp":"`+at(s)+`","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":`+"4000"+`},"content":[{"type":"tool_use","name":"`+name+`","input":`+input+`}]}}`)
	}
	told := func(id, status string) string {
		return `<task-notification>\n<task-id>` + id + `</task-id>\n<status>` + status + `</status>\n</task-notification>`
	}
	queued := func(s int, id, status string) string {
		return `{"type":"queue-operation","operation":"enqueue","timestamp":"` + at(s) + `","content":"` + told(id, status) + `"}`
	}
	var c Crews
	read := func() map[string]Subagent {
		t.Helper()
		out := map[string]Subagent{}
		for _, s := range c.Read(path, time.Unix(1_800_000_000, 0)).Subagents {
			out[s.ID] = s
		}
		return out
	}

	add(path, `{"type":"user","timestamp":"`+at(1)+`","message":{"content":"Review it"}}`)
	if got := c.Read(path, time.Time{}); len(got.Subagents) != 0 {
		t.Errorf("none: %+v", got)
	}
	for i, id := range []string{"aa", "bb", "cc", "dd"} {
		start(id, 10+i)
	}
	tool("aa", 20, "Grep", `{"pattern":"round("}`)
	got := read()
	if a := got["aa"]; len(got) != 4 || a.State != SubRunning || a.About != "Look at aa" || a.Tool != "Grep" || a.On != "round(" || a.Tokens != 4001 ||
		a.Last.Sub(a.Started) != 10*time.Second {
		t.Errorf("running: %+v", a)
	}

	tool("aa", 30, "SubagentHandback", `{"message":"All fine\nin detail"}`)
	add(path, queued(31, "aa", "completed"), queued(32, "bb", "failed"),
		`{"type":"user","timestamp":"`+at(33)+`","toolUseResult":{"status":"async_launched"},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_dd","content":"started"}]}}`,
		`{"type":"user","timestamp":"`+at(33)+`","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_xx","content":"`+told("dd", "completed")+`"}]}}`,
		`{"type":"user","timestamp":"`+at(34)+`","toolUseResult":{"status":"completed"},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_cc","content":"ok"}]}}`)
	got = read()
	if a := got["aa"]; a.State != SubDone || a.Said != "All fine …" || a.Tool != "Grep" {
		t.Errorf("over: %+v", a)
	}
	if got["bb"].State != SubFailed || got["cc"].State != SubDone || got["dd"].State != SubRunning {
		t.Errorf("failed, returned, launched (one quoted): %+v", got)
	}

	tool("aa", 40, "Read", `{"file_path":"x.rb"}`)
	start("ee", 41)
	add(kid("dd"), queued(42, "ee", "completed"))
	if got = read(); got["aa"].State != SubRunning || got["ee"].State != SubDone {
		t.Errorf("gone on, one of its own: %+v", got)
	}
	add(path, queued(43, "aa", "completed"), `{"type":"user","timestamp":"`+at(44)+`","message":{"content":"And now?"}}`)
	crew := c.Read(path, time.Unix(1_800_000_000+100, 0))
	if crew.Subagents[0].ID != "aa" || crew.Subagents[0].State != SubDone || crew.Subagents[3].State != SubStopped {
		t.Errorf("another process: %+v", crew)
	}
	if other := c.Read(filepath.Join(dir, "other.jsonl"), time.Time{}); len(other.Subagents) != 0 {
		t.Errorf("another session's: %+v", other)
	}
}

// A subagent's own, their ends told in its transcript: known whichever file
// comes first, read for the first time after they're over (deck restarted)
func TestCrewsNested(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	kids := filepath.Join(dir, "s", "subagents")
	_ = os.MkdirAll(kids, 0o755)
	at := func(s int) string { return time.Unix(1_800_000_000+int64(s), 0).UTC().Format(time.RFC3339) }
	for _, id := range []string{"aa", "mm", "zz"} {
		appendLines(t, filepath.Join(kids, "agent-"+id+".meta.json"), `{"description":"Look at `+id+`","toolUseId":"toolu_`+id+`"}`)
		appendLines(t, filepath.Join(kids, "agent-"+id+".jsonl"), `{"type":"user","isSidechain":true,"timestamp":"`+at(1)+`","message":{"content":"Go"}}`)
	}
	for _, id := range []string{"aa", "zz"} { // mm's
		appendLines(t, filepath.Join(kids, "agent-mm.jsonl"),
			`{"type":"user","isSidechain":true,"timestamp":"`+at(5)+`","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_`+id+`","content":"Done"}]}}`)
	}
	appendLines(t, path, `{"type":"queue-operation","operation":"enqueue","timestamp":"`+at(9)+`","content":"<task-notification>\\n<task-id>mm</task-id>\\n<status>completed</status>\\n</task-notification>"}`)
	var c Crews
	for _, s := range c.Read(path, time.Time{}).Subagents {
		if s.State != SubDone {
			t.Errorf("%s: state %d, want done", s.ID, s.State)
		}
	}
}

// A skill's: no call told in its .meta.json, its result has its id; sent to
// the background, that's its start
func TestCrewsSkill(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	kids := filepath.Join(dir, "s", "subagents")
	_ = os.MkdirAll(kids, 0o755)
	at := func(s int) string { return time.Unix(1_800_000_000+int64(s), 0).UTC().Format(time.RFC3339) }
	for _, id := range []string{"aa", "bb", "cc"} {
		appendLines(t, filepath.Join(kids, "agent-"+id+".meta.json"), `{"agentType":"general-purpose"}`)
		appendLines(t, filepath.Join(kids, "agent-"+id+".jsonl"), `{"type":"user","isSidechain":true,"timestamp":"`+at(1)+`","message":{"content":"Go"}}`)
	}
	result := func(id, more string) string {
		return `{"type":"user","timestamp":"` + at(5) + `","toolUseResult":{"success":true,"status":"forked","agentId":"` + id + `"` + more + `},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_` + id + `","content":"ok"}]}}`
	}
	appendLines(t, path, result("aa", ""), result("bb", `,"background":true`))
	var c Crews
	want := map[string]SubState{"aa": SubDone, "bb": SubRunning, "cc": SubRunning}
	for _, s := range c.Read(path, time.Time{}).Subagents {
		if s.State != want[s.ID] {
			t.Errorf("%s: state %d, want %d", s.ID, s.State, want[s.ID])
		}
	}
}
