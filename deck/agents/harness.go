package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"deck/source"
)

// The harnesses' adapters (see the contract in scripts/lib/agents.sh):
// Claude's in Go (here and claude.go), another's through its shell adapter,
// lib/harness/<name>.sh

// errNone: a harness without the part asked (an optional one: what needs
// it goes without)
var errNone = errors.New("no such part")

// do: harness h's part what, its output (its trailing line breaks
// trimmed); ok: it has it, and it succeeded (harness_do)
func do(h, what string, args ...string) (string, bool) {
	if h == "claude" {
		return claudeDo(what, args...)
	}
	out, err := adapter(h, what, args...)
	return out, err == nil
}

// adapter: harness h's part what, through its shell adapter: errNone when
// it has none
func adapter(h, what string, args ...string) (string, error) {
	script := `. "$0/lib/agents.sh"; declare -F "$1_$2" >/dev/null || exit 3; harness_do "$@"`
	cmd := exec.Command("bash", append([]string{"-c", script, source.Scripts(), h, what}, args...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 {
		return "", errNone
	}
	return strings.TrimRight(out.String(), "\n"), err
}

// harnesses: the harnesses there are, by their adapters (lib/harness/*.sh)
func harnesses() []string {
	files, _ := filepath.Glob(filepath.Join(source.Scripts(), "lib", "harness", "*.sh"))
	sort.Strings(files)
	var out []string
	for _, f := range files {
		if !strings.HasPrefix(filepath.Base(f), ".") {
			out = append(out, strings.TrimSuffix(filepath.Base(f), ".sh"))
		}
	}
	return out
}

var (
	brandsMu sync.Mutex
	brands   = map[string]string{}
)

// brand: harness h's label, icon or sound ("": none): harness_brand
func brand(h, what string) string {
	if h == "claude" {
		return map[string]string{"label": "Claude", "icon": filepath.Join(source.Scripts(), "claude.png"),
			"sound": filepath.Join(source.Scripts(), "claude.ogg")}[what]
	}
	brandsMu.Lock()
	defer brandsMu.Unlock()
	k := h + "_" + what
	if v, ok := brands[k]; ok {
		return v
	}
	out, _ := exec.Command("bash", "-c", `. "$0/lib/agents.sh"; harness_brand "$@"`, source.Scripts(), h, what).Output()
	brands[k] = strings.TrimRight(string(out), "\n")
	return brands[k]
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
	case "idle_shown":
		return "", claudeIdleShown(arg(0), arg(1), arg(2))
	case "handed_over":
		return "", claudeHandedOver(arg(0))
	case "terminals":
		return strings.Join(claudeTerminals(arg(0), arg(1)), "\n"), true
	case "attach":
		return "claude attach " + claudeShortID(arg(0)), true
	case "launch":
		return claudeLaunch(args), true
	case "watch":
		return "in the background (Monitor, or Bash with run_in_background and an until loop), not with sleep in the foreground", true
	case "skills":
		return strings.Join(claudeSkills(arg(0)), "\n"), true
	}
	return "", false
}

// ppid: a process's parent (0: unknown): read_ppid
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
// under claude's daemon (claude_background)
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
// callers): claude_tools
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

// lastLines: a file's last n lines, those JSON objects decoded
func lastLines(file string, n int) []map[string]any {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	lines = lines[max(0, len(lines)-n):]
	var out []map[string]any
	for _, l := range lines {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil {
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
// cut to 200 characters: claude_last_words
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

// claudeFirstPrompt: the prompt it started on (reading up to it):
// claude_first_prompt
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
// question or permission, Esc), which fires no hook: claude_interrupted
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
// not resumed since: claude_handed_over
func claudeHandedOver(transcript string) bool {
	last := ""
	for _, m := range lastLines(transcript, 200) {
		if t, _ := m["type"].(string); t == "user" || t == "assistant" || t == "continued-in" {
			last = t
		}
	}
	return last == "continued-in"
}

// claudeIdleShown: whether its terminal shows it idle (claude titles it
// with a ✳ once its turn is over), a turn it started over 5 seconds ago
// (since): an interrupt before any answer leaves no trace in the
// transcript. Kitty's answer kept 3 seconds, for that turn:
// claude_idle_shown
func claudeIdleShown(socket, id, since string) bool {
	if socket == "-" || id == "-" || id == "" || since == "" || since == "-" || strings.Trim(since, "0123456789") != "" {
		return false
	}
	s, _ := strconv.ParseInt(since, 10, 64)
	now := time.Now().Unix()
	if now-s <= 5 {
		return false
	}
	dir := filepath.Join(source.RuntimeHome(), "agents-shown")
	key := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, socket) + "." + id
	if b, err := os.ReadFile(filepath.Join(dir, key)); err == nil {
		if f := strings.Fields(string(b)); len(f) >= 3 && f[0] == since {
			if at, _ := strconv.ParseInt(f[1], 10, 64); now-at < 3 {
				return f[2] == "yes"
			}
		}
	}
	kept := "no"
	if strings.HasPrefix(kittyTitle(socket, id), "✳ ") {
		kept = "yes"
	}
	if os.MkdirAll(dir, 0o755) == nil {
		tmp := filepath.Join(dir, key+"."+strconv.Itoa(os.Getpid()))
		if os.WriteFile(tmp, []byte(since+" "+strconv.FormatInt(now, 10)+" "+kept+"\n"), 0o644) == nil {
			_ = os.Rename(tmp, filepath.Join(dir, key))
		}
	}
	return kept == "yes"
}

// claudeLaunch: the fish command running an agent in the current
// directory (its first prompt in $prompt with --prompt, instructions in
// $context with --context): claude_launch
func claudeLaunch(args []string) string {
	command, prompt := "claude", false
	for _, a := range args {
		switch a {
		case "--context":
			command += " --append-system-prompt $context"
		case "--prompt":
			prompt = true
		}
	}
	if prompt {
		command += " -- $prompt"
	}
	return command
}
