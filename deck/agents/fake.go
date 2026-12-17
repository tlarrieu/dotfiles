package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"deck/source"
)

// The fake harness: its agent, scripts/harness/fake-agent, answers each
// prompt by echoing it, so that TestFakeHarness checks the agent scripts
// need nothing Claude's; the smallest adapter to start a real one from:
// only what the contract requires (launch, alive; its state told by
// fake-agent itself), and the transcript readers. No background sessions,
// interrupts, handovers, busy turns, nor branding but its label: what
// needs them goes without. Tools, for its permissions (see fake-agent).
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
	case "launch":
		return fakeLaunch(args), true
	case "title":
		return fakeRead(arg(0), "title", false), true
	case "last_words":
		return fakeRead(arg(0), "said", false), true
	case "first_prompt":
		return fakeRead(arg(0), "prompt", true), true
	}
	return "", false
}

// fakeAlive: whether pid is a fake agent: bash running harness/fake-agent
// (by its command line: its process goes by bash's name)
func fakeAlive(pid string) bool {
	if pid == "" || strings.Trim(pid, "0123456789") != "" {
		return false
	}
	argv := args(pid, 2)
	return len(argv) == 2 && strings.HasSuffix(argv[0], "bash") && strings.HasSuffix(argv[1], "/harness/fake-agent")
}

// fakeTools: the tools fake agent pid runs: its sleeps (see fake-agent)
func fakeTools(pid string) []string {
	var out []string
	for _, c := range children(pid) {
		if comm, err := os.ReadFile("/proc/" + c + "/comm"); err == nil && strings.TrimSpace(string(comm)) == "sleep" {
			out = append(out, c)
		}
	}
	return out
}

// fakeLaunch: the fish command running a fake agent (see launch in the
// contract): its first prompt in $prompt with --prompt, more instructions
// in $context with --context
func fakeLaunch(flags []string) string {
	command := filepath.Join(source.Scripts(), "harness", "fake-agent")
	prompt := false
	for _, f := range flags {
		switch f {
		case "--context":
			command += " --context $context"
		case "--prompt":
			prompt = true
		}
	}
	if prompt {
		command += " -- $prompt"
	}
	return command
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
