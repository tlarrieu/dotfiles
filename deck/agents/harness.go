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

func harnesses() []string { return []string{"claude", "fake"} }

// do: harness h's what, output without trailing line breaks; ok: it has it
// and it worked. A missing optional one: what needs it goes without. of: a pid
// or a transcript, as what takes it.
func do(h, what string, of ...string) (string, bool) {
	var out string
	var ok bool
	switch h {
	case "claude":
		out, ok = claudeDo(what, strings.Join(of, ""))
	case "fake":
		out, ok = fakeDo(what, strings.Join(of, ""))
	}
	return strings.TrimRight(out, "\n"), ok
}

// brand: harness h's label, icon or sound; "": when it has none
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

// iconOf: notify-send's option for harness h's icon, if it has one
func iconOf(h string) []string { return iconArg(brand(h, "icon")) }

func iconArg(icon string) []string {
	if icon != "" {
		return []string{"--icon=" + icon}
	}
	return nil
}

// Runs: h "": any harness
func Runs(pid, h string) bool {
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

func claudeDo(what, of string) (string, bool) {
	switch what {
	case "alive":
		return "", claudeAlive(of)
	case "background":
		return "", claudeBackground(of)
	case "busy":
		return "", len(claudeTools(of)) > 0
	case "tools":
		return strings.Join(claudeTools(of), "\n"), true
	case "title":
		return claudeTitle(of), true
	case "last_words":
		return claudeLastWords(of), true
	case "first_prompt":
		return claudeFirstPrompt(of), true
	case "interrupted":
		return "", claudeInterrupted(of)
	case "handed_over":
		return "", claudeHandedOver(of)
	case "watch":
		return "in the background (Monitor, or Bash with run_in_background and an until loop), not with sleep in the foreground", true
	case "skills":
		return strings.Join(claudeSkills(of), "\n"), true
	}
	return "", false
}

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
	f := strings.Fields(s[i+2:])
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

// claudeBackground: a background session, under claude's daemon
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

func children(pid string) []string {
	tasks, _ := filepath.Glob("/proc/" + pid + "/task/*/children")
	var out []string
	for _, t := range tasks {
		b, _ := os.ReadFile(t)
		out = append(out, strings.Fields(string(b))...)
	}
	return out
}

// claudeTools: pid's tools, by their shells' pids: those that source claude's
// shell snapshot, not its own hooks (our callers).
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

const tailFirst = 256 << 10

// lastLines: a file's last n lines as JSON objects, reading only its end
// (transcripts grow to many MB)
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
		if len(lines) > n {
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

func cut(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

// claudeLastWords: the first line of its last text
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

// claudeFirstPrompt: read only up to it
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
