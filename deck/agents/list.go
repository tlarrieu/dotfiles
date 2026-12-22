package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"deck/settings"
	"deck/source"
)

// List: agent-list, the live agents, as records of fields started, state,
// since, session, project and pr; ordered by project (deck's
// agents.projects, in order, then their agent worktrees, by slot, then the
// others by name), then by start time. Prunes the sessions gone, those
// continued in another; tells interrupted ones idle, those granted what
// they asked or with subagents at work running, those whose turn left
// something running monitoring
//
// Its usage: deck help agent-list (help/text/agent-list.txt)
func List(out io.Writer) int {
	var rows []string
	files, _ := filepath.Glob(filepath.Join(source.AgentsDir(), "*"))
	sort.Strings(files)
	for _, f := range files {
		base := filepath.Base(f)
		if strings.HasPrefix(base, ".") {
			continue // (dot files: no session's)
		}
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		if info.IsDir() {
			if s, err := os.Stat(strings.TrimSuffix(f, ".subagents")); err != nil || !s.Mode().IsRegular() {
				_ = os.RemoveAll(f) // (its session gone)
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if row, ok := listed1(f); ok {
			rows = append(rows, row)
		}
	}
	fmt.Fprint(out, "#started\tstate\tsince\tsession\tproject\tpr\n")
	for _, r := range order(rows) {
		fmt.Fprintln(out, r)
	}
	return 0
}

// listed1: an agent's row, from its state file (false: none)
func listed1(f string) (string, bool) {
	session := filepath.Base(f)
	a, ok := readFile(f)
	if !ok {
		return "", false
	}
	h := a["harness"]
	// (never half written: no pid means none)
	if !aliveAs(a["pid"], h) {
		_ = os.RemoveAll(f)
		_ = os.RemoveAll(f + ".subagents")
		_ = os.Remove(notification(session))
		return "", false
	}
	state := a["state"]
	// Continued in another session, it shows that one: a view on it, kept
	// as such, no agent of its own
	if state == "view" {
		return "", false
	}
	if _, over := do(h, "handed_over", a["transcript"]); over {
		a["state"] = "view"
		_ = writeFile(f, a)
		_ = os.RemoveAll(f + ".subagents")
		unnotify(session)
		return "", false
	}
	// No transcript, waiting on me: a view that handed its first prompt
	// over to a background session; no agent to show
	if t, err := os.Stat(a["transcript"]); (err != nil || !t.Mode().IsRegular()) && state == "attention" && a["daemon"] != "yes" {
		return "", false
	}
	switch {
	case a["daemon"] == "yes": // (its states: known, not guessed)
	case state == "running":
		if _, ok := do(h, "interrupted", a["transcript"]); ok {
			state = "idle"
		}
	case state == "attention":
		if _, ok := do(h, "interrupted", a["transcript"]); ok {
			state = "idle"
		}
	case state == "done":
		if Displayed(a["window"], a["listen_on"], a["kitty_window"]) {
			// Read again: a hook may have written it while we looked, or
			// removed it (the session ending)
			again, ok := readFile(f)
			if !ok || again["pid"] == "" {
				return "", false
			}
			a, state = again, again["state"]
			if state == "done" {
				state = "idle"
				a["state"] = "idle"
				_ = writeFile(f, a)
				unnotify(session) // (seen)
			}
		}
	}
	subs := f + ".subagents"
	if info, err := os.Stat(subs); err == nil && info.IsDir() {
		markers, _ := os.ReadDir(subs)
		for _, m := range markers {
			if i, err := m.Info(); err == nil && i.Mode().IsRegular() && time.Since(i.ModTime()) > 10*time.Minute {
				_ = os.Remove(filepath.Join(subs, m.Name()))
			}
		}
		_ = os.Remove(subs) // (empty: gone)
		if _, err := os.Stat(subs); err == nil && (state == "done" || state == "idle") {
			state = "running"
		}
	}
	// Waiting on me, running a tool it didn't as it asked: I granted it (a
	// permission, which no hook tells), at work again. Unless a subagent
	// asks: another's tool proves nothing
	if state == "attention" && a["daemon"] != "yes" && !subagentAsks(subs) && granted(h, a["pid"], a["tools"]) {
		state = "running"
		unnotify(session)
	}
	if state == "done" || state == "idle" {
		if _, busy := do(h, "busy", a["pid"]); busy {
			state = "monitoring"
		}
	}
	// None as of its last hook: its branch may have got a pull request
	// since, its prompt may name one (the first hooks run before it lands)
	pr := a["pr"]
	if pr == "" || pr == "-" {
		pr = sessionPR(h, a["transcript"], a["root"])
	}
	return strings.Join([]string{a["started"], state, orElse(a["since"], "-"), session, a["project"], orElse(pr, "-")}, "\t"), true
}

// subagentAsks: whether one of a session's subagents waits on me
func subagentAsks(dir string) bool {
	markers, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, m := range markers {
		if b, err := os.ReadFile(m); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if l == "attention" {
					return true
				}
			}
		}
	}
	return false
}

// granted: whether agent pid runs a tool it didn't run as it asked (tools:
// those it did, comma separated); never, its harness telling no tools
func granted(h, pid, tools string) bool {
	out, _ := do(h, "tools", pid)
	for _, t := range strings.Split(out, "\n") {
		if t != "" && !strings.Contains(","+tools+",", ","+t+",") {
			return true
		}
	}
	return false
}

var slotted = regexp.MustCompile(`-[0-9]+$`)

// order: rows by project (deck's agents.projects, in order, then their
// agent worktrees, <project>-<slot>, by slot, then the others by name),
// then by start time, as sort(1) has it
func order(rows []string) []string {
	if len(rows) == 0 {
		return nil
	}
	rank := map[string]int{}
	n := 0
	for _, p := range settings.Load().Agents.Projects {
		w := strings.Fields(p.Name)
		if len(w) == 0 || strings.HasPrefix(w[0], "#") {
			continue
		}
		n++
		rank[w[0]] = n
	}
	var keyed bytes.Buffer
	for _, r := range rows {
		project := strings.Split(r, "\t")[4]
		k, slot := 2*n+1, "0"
		if o, ok := rank[project]; ok {
			k = o
		} else if loc := slotted.FindStringIndex(project); loc != nil {
			if o, ok := rank[project[:loc[0]]]; ok {
				k, slot = n+o, project[loc[0]+1:]
			}
		}
		fmt.Fprintf(&keyed, "%d\t%s\t%s\t%s\n", k, slot, project, r)
	}
	cmd := exec.Command("sort", "-t\t", "-k1,1n", "-k2,2n", "-k3,3", "-k4,4n")
	cmd.Stdin = &keyed
	sorted, err := cmd.Output()
	if err != nil {
		return rows
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSuffix(string(sorted), "\n"), "\n") {
		if f := strings.SplitN(l, "\t", 4); len(f) == 4 {
			out = append(out, f[3])
		}
	}
	return out
}

// ClaudeHook: deck agent claude-hook, Claude Code's hooks told agent-state:
// what one says (its payload on stdin), as <idle|running|done|attention|
// end|subagent>. Idle reminders' and auth notices' notifications aside;
// what an attention is for; a turn's last words; new turns; subagents
//
// Its usage: deck help claude-hook (help/text/claude-hook.txt)
func ClaudeHook(args []string, in io.Reader, errs io.Writer) int {
	if len(args) == 0 {
		return 0
	}
	state := args[0]
	var p struct {
		SessionID            string `json:"session_id"`
		TranscriptPath       string `json:"transcript_path"`
		Cwd                  string
		HookEventName        string `json:"hook_event_name"`
		AgentID              string `json:"agent_id"`
		Message              *string
		NotificationType     string `json:"notification_type"`
		ToolName             string `json:"tool_name"`
		LastAssistantMessage string `json:"last_assistant_message"`
		ToolInput            struct {
			Questions []struct{ Question *string }
		} `json:"tool_input"`
	}
	data, _ := io.ReadAll(in)
	if json.Unmarshal(data, &p) != nil {
		var loose map[string]any // (a tool_input not as questions have it: the rest still read)
		if json.Unmarshal(data, &loose) != nil {
			return 0
		}
		s := func(k string) string { v, _ := loose[k].(string); return v }
		p.SessionID, p.TranscriptPath, p.Cwd, p.HookEventName = s("session_id"), s("transcript_path"), s("cwd"), s("hook_event_name")
		p.AgentID, p.NotificationType, p.ToolName, p.LastAssistantMessage = s("agent_id"), s("notification_type"), s("tool_name"), s("last_assistant_message")
		if m, ok := loose["message"].(string); ok {
			p.Message = &m
		}
	}
	if state == "attention" && (p.NotificationType == "idle_prompt" || p.NotificationType == "auth_success") {
		return 0
	}
	if p.SessionID == "" {
		return 0
	}
	// A spawn's phases (see spawnMark): its harness up, its first prompt,
	// its first tool used
	for _, phase := range [][2]string{{"SessionStart", "claude-up"}, {"UserPromptSubmit", "prompt"}, {"PostToolUse", "first-tool"}} {
		if p.HookEventName == phase[0] && p.AgentID == "" && !spawnMarked(phase[1]) {
			spawnMark(phase[1])
		}
	}
	// One deck's daemon runs (see deck/agentd): its state is the daemon's to
	// tell; its subagents aren't, on it (its session may have changed)
	if id := os.Getenv("DECK_AGENT"); id != "" {
		if p.AgentID == "" || state != "subagent" && state != "running" {
			return 0
		}
		p.SessionID = id
	}
	// The message: what an attention is for, else a turn's last words
	// (their first line, cut by character)
	message := ""
	switch {
	case p.Message != nil:
		message = *p.Message
	case len(p.ToolInput.Questions) > 0 && p.ToolInput.Questions[0].Question != nil:
		message = *p.ToolInput.Questions[0].Question
	case p.ToolName != "":
		message = "Wants to use " + p.ToolName
	default:
		for _, l := range strings.Split(p.LastAssistantMessage, "\n") {
			if strings.TrimSpace(l) != "" {
				message = cut(l, 200)
				break
			}
		}
	}
	a := []string{state, "--harness", "claude", "--session", p.SessionID}
	if p.TranscriptPath != "" {
		a = append(a, "--transcript", p.TranscriptPath)
	}
	if p.Cwd != "" {
		a = append(a, "--cwd", p.Cwd)
	}
	if p.HookEventName == "UserPromptSubmit" {
		a = append(a, "--turn")
	}
	if p.AgentID != "" {
		a = append(a, "--subagent", p.AgentID)
	}
	if p.HookEventName == "SubagentStop" {
		a = append(a, "--subagent-done")
	}
	if (state == "attention" || state == "done") && message != "" {
		a = append(a, "--message", message)
	}
	return State(a, errs)
}
