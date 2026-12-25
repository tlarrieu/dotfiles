package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
)

// The fake harness: deck agent fake (fakeagent.go) answers each prompt by
// echoing it, so that TestFakeHarness checks the scripts need nothing of
// Claude's. The smallest adapter to start a real one from: only what the
// contract requires (alive; its state told by FakeAgent itself) and the
// transcript readers. No background sessions, interrupts, handovers, busy
// turns, nor branding but its label. Its transcripts: JSON lines, {"kind":
// "prompt", "said" or "title", "text"}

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

// fakeAlive: by its command line: its process goes by deck's name
func fakeAlive(pid string) bool {
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return false
	}
	argv := args(pid, 3)
	return len(argv) == 3 && argv[1] == "agent" && argv[2] == "fake"
}

// fakeTools: the tools a fake agent runs are its sleeps
func fakeTools(pid string) []string {
	var out []string
	for _, c := range children(pid) {
		if comm, err := os.ReadFile("/proc/" + c + "/comm"); err == nil && strings.TrimSpace(string(comm)) == "sleep" {
			out = append(out, c)
		}
	}
	return out
}

// fakeRead: kind's last text in transcript, or the first; each is one line:
// titles and words said hold no line break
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

// jqRaw: as jq -r prints a JSON value: a string as is, null as null
func jqRaw(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
