package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
)

// The fake harness: its agent, deck agent fake (fakeagent.go), answers each
// prompt by echoing it, so that TestFakeHarness checks the agent scripts
// need nothing Claude's; the smallest adapter to start a real one from:
// only what the contract requires (alive; its state told by
// FakeAgent itself), and the transcript readers. No background sessions,
// interrupts, handovers, busy turns, nor branding but its label: what
// needs them goes without. Tools, for its permissions (see FakeAgent).
// Its transcripts: JSON lines, {"kind": "prompt", "said" or "title", "text"}

// fakeDo: the fake harness's part what
func fakeDo(what string, args ...string) (string, bool) {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch what {
	case "alive":
		return "", fakeAlive(arg(0))
	case "tools":
		return strings.Join(fakeTools(arg(0)), "\n"), true
	case "title":
		return fakeRead(arg(0), "title", false), true
	case "last_words":
		return fakeRead(arg(0), "said", false), true
	case "first_prompt":
		return fakeRead(arg(0), "prompt", true), true
	}
	return "", false
}

// fakeAlive: whether pid is a fake agent: deck running agent fake (by its
// command line: its process goes by deck's name)
func fakeAlive(pid string) bool {
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return false
	}
	argv := args(pid, 3)
	return len(argv) == 3 && argv[1] == "agent" && argv[2] == "fake"
}

// fakeTools: the tools fake agent pid runs: its sleeps (see FakeAgent)
func fakeTools(pid string) []string {
	var out []string
	for _, c := range children(pid) {
		if comm, err := os.ReadFile("/proc/" + c + "/comm"); err == nil && strings.TrimSpace(string(comm)) == "sleep" {
			out = append(out, c)
		}
	}
	return out
}

// fakeRead: the last (first: the first) of kind's texts in transcript
// (one line each: titles and words said hold no line break)
func fakeRead(transcript, kind string, first bool) string {
	f, err := os.Open(transcript)
	if err != nil {
		return ""
	}
	defer f.Close()
	found := ""
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 16<<20)
	for lines.Scan() {
		var line struct {
			Kind string `json:"kind"`
			Text any    `json:"text"`
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil || line.Kind != kind {
			continue
		}
		found = jqRaw(line.Text)
		if first {
			break
		}
	}
	return found
}

// jqRaw: a JSON value as jq -r prints it (a string as is, null as null)
func jqRaw(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
