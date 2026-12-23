package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The harnesses' adapters, filling the contract (see the package's doc):
// Claude's (here and claude.go), the fake one's (fake.go)

// harnesses: the harnesses there are
func harnesses() []string { return []string{"claude", "fake"} }

// do: harness h's part what, its output (its trailing line breaks
// trimmed); ok: it has it, and it succeeded (an optional one missing:
// what needs it goes without)
func do(h, what string, args ...string) (string, bool) {
	var out string
	var ok bool
	switch h {
	case "claude":
		out, ok = claudeDo(what, args...)
	case "fake":
		out, ok = fakeDo(what, args...)
	}
	return strings.TrimRight(out, "\n"), ok
}

// brand: harness h's label, icon (a notification's) or sound (its "Done"
// notifications'): "" when it has none
func brand(h, what string) string {
	switch h {
	case "claude":
		switch what {
		case "label":
			return "Claude"
		case "icon":
			return asset("claude.png")
		case "sound":
			return asset("claude.ogg")
		}
	case "fake":
		return map[string]string{"label": "Fake"}[what]
	}
	return ""
}

// aliveAs: whether pid is a live session of harness h (of any, h ""):
// alive
func aliveAs(pid, h string) bool {
	if h != "" {
		_, ok := do(h, "alive", pid)
		return ok
	}
	for _, h := range harnesses() {
		if _, ok := do(h, "alive", pid); ok {
			return true
		}
	}
	return false
}

// claudeDo: Claude's part what (claude_<what>)
func claudeDo(what string, args ...string) (string, bool) {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch what {
	case "alive":
		return "", claudeAlive(arg(0))
	case "background":
		return "", claudeBackground(arg(0))
	case "busy":
		return "", len(claudeTools(arg(0))) > 0
	case "tools":
		return strings.Join(claudeTools(arg(0)), "\n"), true
	case "title":
		return claudeTitle(arg(0)), true
	case "last_words":
		return claudeLastWords(arg(0)), true
	case "first_prompt":
		return claudeFirstPrompt(arg(0)), true
	case "interrupted":
		return "", claudeInterrupted(arg(0))
	case "handed_over":
		return "", claudeHandedOver(arg(0))
	case "watch":
		return "in the background (Monitor, or Bash with run_in_background and an until loop), not with sleep in the foreground", true
	case "skills":
		return strings.Join(claudeSkills(arg(0)), "\n"), true
	}
	return "", false
}

// ppid: a process's parent (0: unknown)
func ppid(pid int) int {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndex(s, ") ")
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+2:]) // <state> <ppid> …
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// claudeBackground: whether claude process pid runs a background session:
// under claude's daemon
func claudeBackground(pid string) bool {
	p, _ := strconv.Atoi(pid)
	for p > 1 {
		if a := args(strconv.Itoa(p), 2); len(a) > 1 && a[1] == "daemon" {
			return true
		}
		if p = ppid(p); p == 0 {
			return false
		}
	}
	return false
}

// children: a process's children
func children(pid string) []string {
	tasks, _ := filepath.Glob("/proc/" + pid + "/task/*/children")
	var out []string
	for _, t := range tasks {
		b, _ := os.ReadFile(t)
		out = append(out, strings.Fields(string(b))...)
	}
	return out
}

// claudeTools: the tools claude process pid runs, their pids: its tools'
// shells (they source claude's shell snapshot), but its own hooks (our
// callers)
func claudeTools(pid string) []string {
	ancestors := map[string]bool{}
	for p := os.Getpid(); p > 1; p = ppid(p) {
		ancestors[strconv.Itoa(p)] = true
	}
	var out []string
	for _, c := range children(pid) {
		if !ancestors[c] && strings.Contains(strings.Join(args(c, 0), " "), "/.claude/shell-snapshots/") {
			out = append(out, c)
		}
	}
	return out
}

// tailFirst: how much of a file's end lastLines reads first
const tailFirst = 256 << 10

// lastLines: a file's last n lines, those JSON objects decoded: its end
// read alone (transcripts grow to many MB), as far back as they start
func lastLines(file string, n int) []map[string]any {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	var lines [][]byte
	for size := int64(tailFirst); ; size *= 4 {
		from := max(st.Size()-size, 0)
		b, err := io.ReadAll(io.NewSectionReader(f, from, st.Size()-from))
		if err != nil {
			return nil
		}
		lines = bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
		if from == 0 {
			break
		}
		if len(lines) > n { // (its first one cut, maybe: one more)
			break
		}
	}
	lines = lines[max(0, len(lines)-n):]
	var out []map[string]any
	for _, l := range lines {
		var m map[string]any
		if json.Unmarshal(l, &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// contentText: a message's content as text: its first part's, an array's
func contentText(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		if len(c) > 0 {
			if m, ok := c[0].(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					return s
				}
			}
		}
	}
	return ""
}

func message(m map[string]any) map[string]any {
	msg, _ := m["message"].(map[string]any)
	return msg
}

// cut: s's first n characters
func cut(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

// claudeLastWords: what it said last (the first line of its last text),
// cut to 200 characters
func claudeLastWords(transcript string) string {
	last := ""
	for _, m := range lastLines(transcript, 200) {
		if m["type"] != "assistant" {
			continue
		}
		parts, _ := message(m)["content"].([]any)
		for _, p := range parts {
			if pm, ok := p.(map[string]any); ok && pm["type"] == "text" {
				if s, ok := pm["text"].(string); ok {
					last = s
				}
			}
		}
	}
	for _, l := range strings.Split(last, "\n") {
		if strings.TrimSpace(l) != "" {
			return cut(l, 200)
		}
	}
	return ""
}

// claudeFirstPrompt: the prompt it started on (reading up to it)
func claudeFirstPrompt(transcript string) string {
	f, err := os.Open(transcript)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) != nil || m["type"] != "user" {
			continue
		}
		if s := contentText(message(m)["content"]); s != "" {
			return s
		}
	}
	return ""
}

// claudeInterrupted: whether its turn ended on an interrupt (rejected
// question or permission, Esc), which fires no hook
func claudeInterrupted(transcript string) bool {
	var last map[string]any
	for _, m := range lastLines(transcript, 50) {
		if m["type"] == "user" || m["type"] == "assistant" {
			last = m
		}
	}
	return last != nil && strings.HasPrefix(contentText(message(last)["content"]), "[Request interrupted by user")
}

// claudeHandedOver: whether it continued in another session (backgrounded),
// not resumed since
func claudeHandedOver(transcript string) bool {
	last := ""
	for _, m := range lastLines(transcript, 200) {
		if t, _ := m["type"].(string); t == "user" || t == "assistant" || t == "continued-in" {
			last = t
		}
	}
	return last == "continued-in"
}
