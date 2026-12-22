package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A session's background commands and monitors: sent there, moved there,
// one of several results in a line; their output, events; ended, failed,
// stopped, expired, gone with their process
func TestTasks(t *testing.T) {
	dir := t.TempDir()
	path, out := filepath.Join(dir, "s.jsonl"), filepath.Join(dir, "b1.output")
	now := time.Now().Truncate(time.Second)
	at := func(s int) string { return now.Add(time.Duration(s-1000) * time.Second).UTC().Format(time.RFC3339) }
	add := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_, _ = f.WriteString(strings.Join(lines, "\n") + "\n")
	}
	call := func(s int, id, name, input string) string {
		return `{"type":"assistant","timestamp":"` + at(s) + `","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}]}}`
	}
	result := func(s int, id, how, text string) string {
		return `{"type":"user","timestamp":"` + at(s) + `","toolUseResult":` + how + `,"message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"` + text + `"}]}}`
	}
	queued := func(s int, op, id, rest string) string {
		return `{"type":"queue-operation","operation":"` + op + `","timestamp":"` + at(s) + `","content":"<task-notification>\n<task-id>` + id + `</task-id>\n` + rest + `\n</task-notification>"}`
	}
	var c Crews
	since := now.Add(-time.Hour)
	read := func() map[string]Task {
		t.Helper()
		got := map[string]Task{}
		for _, task := range c.Read(path, since).Tasks {
			got[task.ID] = task
		}
		return got
	}

	add(call(1, "toolu_1", "Bash", `{"command":"serve","description":"Start the server","run_in_background":true}`), call(2, "toolu_2", "Bash", `{"command":"ls"}`))
	if got := read(); len(got) != 0 {
		t.Errorf("their results to come: %+v", got)
	}
	add(result(3, "toolu_1", `{"backgroundTaskId":"b1","backgroundOutputPath":"`+out+`"}`, "Command running in background with ID: b1."),
		result(3, "toolu_2", `{"stdout":"x"}`, "Command running in background with ID: quoted."))
	if got := read(); len(got) != 1 || got["b1"].About != "Start the server" || got["b1"].State != SubRunning || got["b1"].Output != nil || got["b1"].Command != "serve" {
		t.Errorf("one: %+v", got)
	}
	_ = os.WriteFile(out, []byte("one\n\n\x1b[31mtwo\x1b[0m\n10%\r20%\n"), 0o644)
	if got := read()["b1"].Output; !slices.Equal(got, []string{"one", "two", "20%"}) {
		t.Errorf("its output: %q", got)
	}
	long := ""
	for i := range 4000 {
		long += fmt.Sprintf("line %d\n", i)
	}
	_ = os.WriteFile(out, []byte(long), 0o644)
	if got := read()["b1"].Output; len(got) != keepOutput || got[keepOutput-1] != "line 3999" {
		t.Errorf("a long one: %q", got)
	}

	add(call(10, "toolu_3", "Monitor", `{"command":"watch.sh","description":"The run","timeout_ms":1800000}`),
		result(11, "toolu_3", `{"taskId":"m1","timeoutMs":1800000,"persistent":false}`, "Monitor started (task m1, expires in 30m unless"))
	for i := range 10 {
		event := `<summary>Monitor event: \"The run\"</summary>\n<event>a -&gt; ` + fmt.Sprint(i) + `</event>`
		add(queued(12+i, "enqueue", "m1", event), queued(12+i, "remove", "m1", event))
	}
	m := read()["m1"]
	if !m.Monitor || m.State != SubRunning || m.Told != 10 || len(m.Events) != keepEvents || m.Events[keepEvents-1].Text != "a -> 9" || m.Until.Sub(m.Started) != 30*time.Minute {
		t.Errorf("a monitor: %+v", m)
	}
	add(queued(40, "enqueue", "m1", `<event>[Monitor expired after 30m with 10 events delivered.]</event>`))
	if m = read()["m1"]; m.How != "expired" || m.State != SubStopped || m.Told != 10 || m.Ended.IsZero() {
		t.Errorf("expired: %+v", m)
	}

	// Two results in one line, one moved there; one stopped by a call
	add(call(50, "toolu_4", "Bash", `{"command":"slow"}`), call(50, "toolu_5", "Bash", `{"command":"false","run_in_background":true}`),
		`{"type":"user","timestamp":"`+at(51)+`","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_4","content":"x\nCommand did not complete within its 120s timeout and was moved to the background (ID: b4). Output is being written to: /tmp/none/b4.output. You"},{"type":"tool_result","tool_use_id":"toolu_5","content":"Command running in background with ID: b5. Output"}]}}`)
	got := read()
	if got["b4"].About != "slow" || got["b4"].State != SubRunning || got["b5"].State != SubRunning {
		t.Errorf("two in a line: %+v", got)
	}
	add(queued(60, "enqueue", "b5", `<status>failed</status>\n<summary>Background command \"false\" failed with exit code 1</summary>`),
		queued(65, "remove", "b5", `<status>failed</status>\n<summary>Background command \"false\" failed with exit code 1</summary>`),
		call(61, "toolu_6", "TaskStop", `{"task_id":"b4"}`), result(62, "toolu_6", `{"task_id":"b4"}`, "Successfully stopped task"))
	got = read()
	if b := got["b5"]; b.State != SubFailed || b.How != "exit 1" || b.Ended.Sub(b.Started) != 9*time.Second {
		t.Errorf("failed: %+v", b)
	}
	if b := got["b4"]; b.State != SubStopped || b.How != "stopped" {
		t.Errorf("stopped: %+v", b)
	}
	since = now
	if b := read()["b1"]; b.State != SubStopped || !b.Ended.IsZero() || b.Output != nil {
		t.Errorf("its process gone: %+v", b)
	}
}
