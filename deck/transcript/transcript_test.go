package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `{"type":"permission-mode","mode":"default"}
{"type":"user","message":{"role":"user","content":"Fix the flaky spec"}}
{"type":"user","isMeta":true,"message":{"content":[{"type":"text","text":"[Image: source: /tmp/x.png]"}]}}
{"type":"user","message":{"content":"<command-name>/fix</command-name>\n<command-args>acme/api#1</command-args>"}}
{"type":"user","message":{"content":"<system-reminder>noise</system-reminder>"}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"Looking."}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"rspec\nmore","description":"Run it"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"1 failure\nline 2","is_error":true}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"read ok"}]}]}}
{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"a subagent's"}]}}
{"type":"user","isCompactSummary":true,"message":{"content":"summary"}}
not json
`

func TestParse(t *testing.T) {
	got := Parse([]byte(sample))
	want := []Entry{
		{Kind: Prompt, Text: "Fix the flaky spec"},
		{Kind: Prompt, Text: "/fix acme/api#1"},
		{Kind: Text, Text: "Looking."},
		{Kind: Tool, Name: "Bash", Text: "rspec …"},
		{Kind: Result, Text: "1 failure\nline 2", Lines: 2, Error: true},
		{Kind: Result, Text: "read ok", Lines: 1},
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
	got, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got); n == 0 || got[n-1].Text != "last" || n > Tail/len(filler)+1 {
		t.Fatalf("%d entries, last %+v", n, got[n-1])
	}
}
