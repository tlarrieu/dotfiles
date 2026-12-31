package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = `{"type":"permission-mode","mode":"default"}
{"type":"user","message":{"role":"user","content":"Fix the flaky spec"}}
{"type":"user","isMeta":true,"message":{"content":[{"type":"text","text":"[Image: source: /tmp/x.png]"}]}}
{"type":"user","message":{"content":"<command-name>/fix</command-name>\n<command-args>acme/api#1</command-args>"}}
{"type":"user","message":{"content":"<system-reminder>noise</system-reminder>"}}
{"type":"user","message":{"content":"<task-notification>done</task-notification>"}}
{"type":"user","message":{"content":"<local-command-stdout>out</local-command-stdout>"}}
{"type":"user","message":{"content":"<esc> drops my input"}}
{"type":"user","message":{"content":"\n\n<pasted_content id=\"e6\">\nYou work on #1\n</pasted_content id=\"e6\">\n"}}
{"type":"user","message":{"content":"<bash-input>git status</bash-input>"}}
{"type":"user","message":{"content":"<bash-stdout>clean</bash-stdout><bash-stderr></bash-stderr>"}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"Looking."}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"rspec\nmore","description":"Run it"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"1 failure\nline 2","is_error":true}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"read ok"}]}]}}
{"type":"queue-operation","operation":"enqueue","content":"and this too"}
{"type":"attachment","timestamp":"2026-12-14T14:52:32.580Z","attachment":{"type":"queued_command","prompt":"and this too","commandMode":"prompt"}}
{"type":"attachment","attachment":{"type":"queued_command","prompt":[{"type":"text","text":"with an image"},{"type":"image"}],"commandMode":"prompt"}}
{"type":"attachment","attachment":{"type":"queued_command","prompt":"ls","commandMode":"bash"}}
{"type":"attachment","attachment":{"type":"skill_listing","prompt":"x"}}
{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"a subagent's"}]}}
{"type":"user","isCompactSummary":true,"message":{"content":"summary"}}
not json
`

func TestParse(t *testing.T) {
	got := Parse([]byte(sample))
	want := []Entry{
		{Kind: Prompt, Text: "Fix the flaky spec"},
		{Kind: Prompt, Text: "/fix acme/api#1"},
		{Kind: Woken},
		{Kind: Output, Text: "out"},
		{Kind: Prompt, Text: "<esc> drops my input"}, // mine, opening with <
		{Kind: Prompt, Text: "You work on #1"},       // a paste, out of its tags
		{Kind: Prompt, Text: "! git status"},
		{Kind: Output, Text: "clean"},
		{Kind: Text, Text: "Looking."},
		{Kind: Tool, Name: "Bash", Text: "rspec …", Input: `{"command":"rspec\nmore","description":"Run it"}`},
		{Kind: Result, Text: "1 failure\nline 2", Lines: 2, Error: true},
		{Kind: Result, Text: "read ok", Lines: 1},
		{Kind: Prompt, Text: "and this too", At: time.Date(2026, 12, 14, 14, 52, 32, 580_000_000, time.UTC)}, // taken in mid-turn
		{Kind: Prompt, Text: "with an image"},
		{Kind: Compacted},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Past Tail, from the first whole line after it
func TestReadTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	filler := `{"type":"user","message":{"content":"old ` + strings.Repeat("x", 1000) + `"}}` + "\n"
	data := strings.Repeat(filler, Tail/len(filler)+2) + `{"type":"user","message":{"content":"last"}}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, end, appended, err := Read(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got); n == 0 || got[n-1].Text != "last" || n > Tail/len(filler)+1 || appended || end != int64(len(data)) {
		t.Fatalf("%d entries, last %+v, end %d of %d", n, got[n-1], end, len(data))
	}
}

// Past where it ended before: what was appended since alone; a line being
// written, read once whole; the file shorter (rewritten), its tail again
func TestReadAppended(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	line := func(s string) string { return `{"type":"user","message":{"content":"` + s + `"}}` + "\n" }
	write := func(s string, flag int) {
		f, err := os.OpenFile(path, flag|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(s)
		_ = f.Close()
	}
	write(line("one"), os.O_TRUNC)
	_, end, _, _ := Read(path, 0)
	full := line("two")
	write(line("two")[:10], os.O_APPEND) // being written
	got, end2, appended, _ := Read(path, end)
	if len(got) != 0 || end2 != end || !appended {
		t.Fatalf("half a line: %+v, end %d (was %d)", got, end2, end)
	}
	write(full[10:]+line("three"), os.O_APPEND)
	got, end3, appended, _ := Read(path, end2)
	if len(got) != 2 || got[0].Text != "two" || got[1].Text != "three" || !appended {
		t.Fatalf("appended: %+v", got)
	}
	write(line("anew"), os.O_TRUNC)
	got, _, appended, _ = Read(path, end3)
	if len(got) != 1 || got[0].Text != "anew" || appended {
		t.Errorf("rewritten: %+v, appended %v", got, appended)
	}
}

// Failing: the last FailingRuns tool results of the turn, all failed
func TestFailing(t *testing.T) {
	res := func(failed bool) string {
		if failed {
			return `{"type":"user","message":{"content":[{"type":"tool_result","content":"boom","is_error":true}]}}` + "\n"
		}
		return `{"type":"user","message":{"content":[{"type":"tool_result","content":"ok"}]}}` + "\n"
	}
	tool := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"x"}}]}}` + "\n"
	prompt := `{"type":"user","message":{"role":"user","content":"Fix it"}}` + "\n"
	cases := []struct {
		name, text string
		want       bool
	}{
		{"three failed", prompt + tool + res(false) + tool + res(true) + tool + res(true) + tool + res(true), true},
		{"two failed", prompt + tool + res(true) + tool + res(true), false},
		{"one passed since", prompt + tool + res(true) + tool + res(true) + tool + res(true) + tool + res(false), false},
		{"a prompt since", tool + res(true) + tool + res(true) + prompt + tool + res(true), false},
		{"text between", prompt + tool + res(true) + `{"type":"assistant","message":{"content":[{"type":"text","text":"Retrying."}]}}` + "\n" +
			tool + res(true) + tool + res(true), true},
	}
	dir := t.TempDir()
	for _, c := range cases {
		path := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "-")+".jsonl")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Failing(path); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if Failing(filepath.Join(dir, "missing")) {
		t.Error("a missing transcript failing")
	}
}

// A subagent's writing counts as its agent's
func TestLastWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if at := LastWritten(path); !at.IsZero() {
		t.Errorf("missing: %v", at)
	}
	kid := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(kid), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, f := range []string{path, kid} {
		at := time.Unix(1_800_000_000+int64(i)*60, 0)
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
		if got := LastWritten(path); !got.Equal(at) {
			t.Errorf("%s: %v, want %v", filepath.Base(f), got, at)
		}
	}
}

// What my commands printed: a shell one's (!), as its message or one
// after it, colors out; a harness's own (/usage); nothing printed: nothing
func TestPrinted(t *testing.T) {
	line := func(s string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": s}})
		return string(b)
	}
	got := Parse([]byte(strings.Join([]string{
		line("<bash-input>ls</bash-input>\n<bash-stdout>a </bash-stdout> b</bash-stdout><bash-stderr>oops</bash-stderr>"),
		line("<bash-stdout>\x1b[31mred\x1b[0m</bash-stdout><bash-stderr></bash-stderr>"),
		line("<command-name>/usage</command-name><command-args></command-args>"),
		line("<local-command-stdout>$1</local-command-stdout>"),
		line("<bash-stdout></bash-stdout><bash-stderr></bash-stderr>"),
		line("Say <bash-stdout>x</bash-stdout>"),
	}, "\n")))
	var said []string
	for _, e := range got {
		said = append(said, map[Kind]string{Prompt: "> ", Output: "= "}[e.Kind]+e.Text)
	}
	want := "> ! ls|= a </bash-stdout> b\noops|= red|> /usage|= $1|> Say <bash-stdout>x</bash-stdout>"
	if strings.Join(said, "|") != want {
		t.Errorf("%q, want %q", strings.Join(said, "|"), want)
	}
}

// A request failing, tried again: the last failure, while nothing came
// since
func TestRetrying(t *testing.T) {
	failed := func(n, in string) string {
		return `{"type":"system","subtype":"api_error","error":{"message":"Longer","formatted":"The token is expired"},"retryInMs":` + in + `,"retryAttempt":` + n + `,"maxRetries":10,"timestamp":"2026-01-02T10:00:00Z"}`
	}
	prompt := `{"type":"user","message":{"content":"Go"}}`
	got, retry := Retrying(Parse([]byte(strings.Join([]string{prompt, failed("1", "596.5"), failed("2", "2000")}, "\n"))))
	if len(got) != 1 || retry == nil || retry.Name != "2 of 10" || retry.Text != "The token is expired" || retry.At.Second() != 2 {
		t.Errorf("%+v, %+v", got, retry)
	}
	got, retry = Retrying(Parse([]byte(failed("1", "5") + "\n" + `{"type":"assistant","message":{"content":[{"type":"text","text":"Done"}]}}`)))
	if len(got) != 1 || retry != nil {
		t.Errorf("got through: %+v, %+v", got, retry)
	}
}

// An answer's tokens are on each of its lines: counted once, over several
// reads too; a prompt starts anew
func TestSpending(t *testing.T) {
	said := func(id, tokens, block string) string {
		return `{"type":"assistant","message":{"id":"` + id + `","usage":{"output_tokens":` + tokens + `},"content":[` + block + `]}}`
	}
	prompt, thinking, text := `{"type":"user","message":{"content":"Go"}}`, `{"type":"thinking","thinking":"Hm"}`, `{"type":"text","text":"Done"}`
	var spent Spent
	for _, c := range []struct {
		lines []string
		want  int
	}{
		{[]string{said("a", "900", text), prompt, said("b", "100", thinking), said("b", "100", text)}, 100},
		{[]string{said("b", "120", text), said("c", "30", thinking)}, 150},
		{nil, 150},
		{[]string{prompt}, 0},
		{[]string{said("d", "7", text)}, 7},
	} {
		var entries []Entry
		entries, spent = Spending(Parse([]byte(strings.Join(c.lines, "\n"))), spent)
		if spent.Tokens != c.want {
			t.Errorf("%q: %d tokens, want %d", c.lines, spent.Tokens, c.want)
		}
		for _, e := range entries {
			if e.Kind == Usage || e.Kind == Woken {
				t.Errorf("%q: left in: %+v", c.lines, e)
			}
		}
	}
}
