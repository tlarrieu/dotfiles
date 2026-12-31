package agentd

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"deck/agentd/wire"
	"deck/agents"
	"deck/files"
	"deck/source"
)

// claude: Claude Code's adapter: claude -p, stream-json both ways, what the
// Agent SDK speaks; undocumented, pinned by testdata/claude, recorded from
// 2.1.355
type claude struct {
	asked        atomic.Int64
	noted        atomic.Int64 // notes told: each has a result of its own, no turn's
	interrupting atomic.Bool  // an interrupt asked: its turn's end is told as an error
	over         atomic.Bool  // no turn under way: its last one's end read
}

func (*claude) program() string { return "claude" }

func (c *claude) command(session string, q Request) []string {
	line := []string{c.program(), "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages",
		// "stdio": undocumented, the Agent SDK's. Without it, denied without
		// a word
		"--permission-prompts", "host", "--permission-prompt-tool", "stdio"}
	// the settings fish's claude has, its hooks
	line = append(append(line, claudeSettings()...), q.Args...)
	if q.Context != "" { // kept by its session: resumed, there still
		line = append(line, "--append-system-prompt", q.Context)
	}
	if q.Resume != "" {
		return append(line, "--resume", session)
	}
	return append(line, "--session-id", session)
}

// check: with nobody to ask, what isn't known to only read is refused. No
// settings that may allow more or run hooks: a repository's, nor mine but for
// the rest of them
func (c *claude) check(rules, schema string, allow []string) ([]string, error) {
	mine, err := checkSettings()
	if err != nil {
		return nil, err
	}
	// the first two: how agents tells it from an agent
	line := []string{c.program(), "-p", "--no-session-persistence", "--output-format", "json", "--json-schema", schema,
		"--setting-sources", "", "--strict-mcp-config", "--tools", "Bash,Read",
		"--permission-mode", "manual", "--permission-prompts", "none", "--append-system-prompt", rules}
	if mine != "" {
		line = append(line, "--settings", mine)
	}
	for _, a := range allow {
		line = append(line, "--allowedTools", "Bash("+a+":*)")
	}
	return line, nil
}

// checkSettings: my settings (the provider, the model) without what they
// allow nor run. A file, mine alone to read: their env may hold a token
func checkSettings() (string, error) {
	home, _ := os.UserHomeDir()
	b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return "", fmt.Errorf("claude's settings: %w", err)
	}
	for _, k := range []string{"permissions", "hooks", "autoMode", "enabledPlugins", "statusLine"} {
		delete(all, k)
	}
	if b, err = json.Marshal(all); err != nil {
		return "", err
	}
	file := filepath.Join(source.StateHome(), "deck", "check-claude.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return file, files.Write(file, b, 0o600)
}

func (*claude) checked(out []byte) (json.RawMessage, int, float64, error) {
	var r struct {
		Failed bool            `json:"is_error"`
		Result string          `json:"result"`
		Answer json.RawMessage `json:"structured_output"`
		Cost   float64         `json:"total_cost_usd"`
		Usage  struct {
			Out int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, 0, 0, fmt.Errorf("not claude's JSON: %w", err)
	}
	var err error
	if r.Failed || len(r.Answer) == 0 {
		err = errors.New(cmp.Or(strings.TrimSpace(r.Result), "no answer"))
	}
	return r.Answer, r.Usage.Out, r.Cost, err
}

// resumable: Claude keeps sessions by directory
func (c *claude) resumable(id, dir string) error {
	if !sessionID.MatchString(id) || !exists(c.transcript(id, dir)) {
		return fmt.Errorf("no Claude session %q in %s", id, dir)
	}
	return nil
}

func (*claude) transcript(id, dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return claudeTranscript(dir, id)
}

var sessionID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

func claudeTranscript(dir, id string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects", notName.ReplaceAllString(dir, "-"), id+".jsonl")
}

// claudeWritten: "": none yet. Not always dir's: a cd moves it, not its
// transcript
func claudeWritten(dir, id string) string {
	path := claudeTranscript(dir, id)
	if exists(path) {
		return path
	}
	if found, _ := filepath.Glob(filepath.Join(filepath.Dir(filepath.Dir(path)), "*", id+".jsonl")); len(found) > 0 {
		return found[0]
	}
	return ""
}

var notName = regexp.MustCompile(`[^a-zA-Z0-9]`)

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func (c *claude) control(subtype string, fields ...any) (string, []byte) {
	id, request := fmt.Sprintf("deck-%d", c.asked.Add(1)), map[string]any{"subtype": subtype}
	for i := 0; i+1 < len(fields); i += 2 {
		request[fields[i].(string)] = fields[i+1]
	}
	return id, jsonLine(map[string]any{"type": "control_request", "request_id": id, "request": request})
}

// told: its answer not waited for
func (c *claude) told(subtype string, fields ...any) []byte {
	_, b := c.control(subtype, fields...)
	return b
}

func (c *claude) set(what, value string) (string, []byte) {
	if what == "mode" {
		return c.control("set_permission_mode", "mode", value)
	}
	if what == "effort" {
		return c.control("apply_flag_settings", "settings", map[string]any{"effortLevel": value})
	}
	return c.control("set_model", "model", value)
}

func (c *claude) mcp(what, name string) (string, []byte) {
	switch what {
	case "status":
		return c.control("mcp_status")
	case "reconnect":
		return c.control("mcp_reconnect", "serverName", name)
	case "enable", "disable":
		return c.control("mcp_toggle", "serverName", name, "enabled", what == "enable")
	case "login":
		return c.control("mcp_authenticate", "serverName", name)
	case "logout":
		return c.control("mcp_clear_auth", "serverName", name)
	}
	return "", nil
}

func (c *claude) cost() (string, []byte) { return c.control("get_usage") }

// stopJob: a success too for one over, or not there
func (c *claude) stopJob(id string) (string, []byte) { return c.control("stop_task", "task_id", id) }

func (c *claude) look() []byte { return c.told("get_settings") }

// measure: what /context tells. It may count with the API, so asked only
// when its messages won't do, not each turn
func (c *claude) measure() []byte { return c.told("get_context_usage") }

func claudeSettings() []string {
	if s := filepath.Join(source.ConfigHome(), "claude", "settings.json"); exists(s) {
		return []string{"--settings", s}
	}
	return nil
}

func (c *claude) title(about string) []byte {
	return c.told("generate_session_title", "description", about, "persist", true)
}

func (c *claude) note(text string) []byte {
	c.noted.Add(1)
	return jsonLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}, "parent_tool_use_id": nil,
		"shouldQuery": false})
}

func (*claude) settled(args []string, model, mode, effort string) []string {
	if effort == wire.NoEffort {
		effort = ""
	}
	if mode == "default" { // as its command line names it
		mode = "manual"
	}
	var out []string
	for i := 0; i+1 < len(args); i += 2 {
		if args[i] == "--model" && model != "" || args[i] == "--permission-mode" && mode != "" || args[i] == "--effort" && effort != "" {
			continue
		}
		out = append(out, args[i], args[i+1])
	}
	if model != "" {
		out = append(out, "--model", model)
	}
	if mode != "" {
		out = append(out, "--permission-mode", mode)
	}
	if effort != "" {
		out = append(out, "--effort", effort)
	}
	return out
}

type claudeKept struct {
	Asked, Noted int64
	Interrupting bool
}

func (c *claude) keep() json.RawMessage {
	b, _ := json.Marshal(claudeKept{c.asked.Load(), c.noted.Load(), c.interrupting.Load()})
	return b
}

func (c *claude) keeping(b json.RawMessage) {
	var k claudeKept
	_ = json.Unmarshal(b, &k)
	c.asked.Store(k.Asked)
	c.noted.Store(k.Noted)
	c.interrupting.Store(k.Interrupting)
}

func (c *claude) hello() []byte { return c.told("initialize") }

func (c *claude) prompt(text string, images []string) ([]byte, error) {
	c.over.Store(false)
	var content any = text
	if len(images) > 0 {
		var parts []map[string]any
		for _, file := range images {
			kind := agents.ImageType(file)
			if kind == "" {
				return nil, errors.New("not an image: " + file)
			}
			b, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			parts = append(parts, map[string]any{"type": "image", "source": map[string]any{
				"type": "base64", "media_type": kind, "data": base64.StdEncoding.EncodeToString(b)}})
		}
		if text != "" {
			parts = append(parts, map[string]any{"type": "text", "text": text})
		}
		content = parts
	}
	return jsonLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}, "parent_tool_use_id": nil}), nil
}

func (c *claude) interrupt() []byte {
	c.interrupting.Store(true)
	if c.over.Load() { // too late: kept, the next turn's failure would pass for it
		c.interrupting.Store(false)
	}
	return c.told("interrupt")
}

// claudeTerminal: its commands about its terminal, none here
var claudeTerminal = []string{"color", "focus", "heapdump", "reload-plugins"}

type claudeLine struct {
	Type, Subtype string
	Status        string
	Session       string `json:"session_id"`
	Parent        string `json:"parent_tool_use_id"` // a subagent's: the tool call that runs it
	Cwd           string
	Model         string   // init
	Mode          string   `json:"permissionMode"` // system's
	Turns         *int     `json:"num_turns"`      // result
	Cost          float64  `json:"total_cost_usd"` // result: its session's, so far
	Limits        struct { // rate_limit_event's
		Windows map[string]struct {
			Utilization float64
			ResetsAt    int64
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
	Response struct { // control_response: to one of ours
		Subtype   string
		RequestID string `json:"request_id"`
		Error     string
		Response  struct {
			Mode, Model string
			CurrentMode string `json:"current_permission_mode"`
			Commands    []struct {
				Name, Description, ArgumentHint string
				Aliases                         []string
			}
			Models []struct {
				Value, DisplayName, Description, ResolvedModel string
				SupportedEffortLevels                          []string
			}
			Applied *struct{ Model, Effort string } // get_settings's
			// get_context_usage's
			TotalTokens, MaxTokens int
			McpServers             []struct { // mcp_status's
				Name, Status, Error, Transport, Scope string
				Tools                                 []struct{ Name string }
			}
			AuthURL string          // mcp_authenticate's
			Session json.RawMessage // get_usage's
		}
	}
	IsError   bool `json:"is_error"`
	Result    string
	Errors    []string
	RequestID string `json:"request_id"` // control_request, control_cancel_request
	Request   struct {
		Subtype     string
		ToolName    string `json:"tool_name"`
		Input       json.RawMessage
		Suggestions []json.RawMessage `json:"permission_suggestions"`
	}
	Message struct {
		Content json.RawMessage
		Usage   struct { // assistant: what it was told, all of it
			Input   int `json:"input_tokens"`
			Written int `json:"cache_creation_input_tokens"`
			Read    int `json:"cache_read_input_tokens"`
		}
	}
	Event struct {
		Type  string
		Delta struct{ Type, Text string }
	}
}

type claudePart struct {
	Type, Text string
	ID, Name   string // tool_use
	Input      json.RawMessage
	ToolUseID  string `json:"tool_use_id"` // tool_result
	IsError    bool   `json:"is_error"`
	Content    json.RawMessage
}

func (c *claude) read(line []byte) []Event {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	switch l.Type {
	case "system":
		switch {
		case l.Subtype == "init": // each turn's, and /clear's: another session
			c.over.Store(false)
			return []Event{{Kind: Init, Session: l.Session, Transcript: claudeWritten(l.Cwd, l.Session), Model: l.Model, Mode: l.Mode}}
		case l.Subtype == "compact_boundary":
			return []Event{{Kind: compacted}}
		case l.Subtype == "status" && l.Status == "requesting": // woken by what it left running, say: no prompt of ours
			c.over.Store(false)
			return []Event{{Kind: Turn}}
		case l.Mode != "": // changed: a plan approved, say
			return []Event{{Kind: wire.Set, Mode: l.Mode}}
		}
	case "control_response":
		r := l.Response
		e := Event{Kind: controlled, ToolID: r.RequestID, Failed: r.Subtype != "success", Text: r.Error, Model: r.Response.Model,
			Mode: cmp.Or(r.Response.Mode, r.Response.CurrentMode)}
		if len(r.Response.Commands) > 0 || len(r.Response.Models) > 0 {
			e.Options = &wire.Options{}
			for _, c := range r.Response.Commands {
				// not its own: hidden, gone, its terminal's alone
				if !strings.HasPrefix(c.Name, "_") && !strings.HasPrefix(c.Description, "(removed)") && !slices.Contains(claudeTerminal, c.Name) {
					e.Options.Commands = append(e.Options.Commands, wire.Choice{Value: c.Name, About: c.Description, Hint: c.ArgumentHint, Aliases: c.Aliases})
				}
			}
			for _, m := range r.Response.Models {
				e.Options.Models = append(e.Options.Models, wire.Choice{Value: m.Value, Name: m.DisplayName, About: m.Description, Is: m.ResolvedModel,
					Efforts: m.SupportedEffortLevels})
			}
		}
		e.URL, e.Spent = r.Response.AuthURL, claudeSpent(r.Response.Session)
		for _, s := range r.Response.McpServers {
			server := wire.Server{Name: s.Name, Status: s.Status, Error: s.Error, Transport: s.Transport, Scope: s.Scope}
			for _, t := range s.Tools {
				server.Tools = append(server.Tools, t.Name)
			}
			e.Servers = append(e.Servers, server)
		}
		if on := r.Response.Applied; on != nil {
			e.Model, e.Effort = on.Model, cmp.Or(on.Effort, wire.NoEffort)
		}
		if r.Response.MaxTokens > 0 { // its model: get_settings's to tell
			e.Model, e.Tokens, e.Window = "", r.Response.TotalTokens, r.Response.MaxTokens
		}
		return []Event{e}
	case "control_request":
		if l.Request.Subtype == "can_use_tool" {
			return []Event{{Kind: Asked, Ask: &wire.Ask{ID: l.RequestID, Tool: l.Request.ToolName, Input: l.Request.Input,
				Rules: rules(l.Request.Suggestions)}}}
		}
	case "control_cancel_request":
		return []Event{{Kind: Answered, Ask: &wire.Ask{ID: l.RequestID}}}
	case "rate_limit_event":
		session, week, ok := l.Limits.Windows["five_hour"], l.Limits.Windows["seven_day"], len(l.Limits.Windows) > 0
		if !ok {
			return nil
		}
		return []Event{{Kind: limited, Limits: &wire.Limits{Session: wire.Limit{Used: session.Utilization, Resets: session.ResetsAt},
			Week: wire.Limit{Used: week.Utilization, Resets: week.ResetsAt}, At: time.Now().Unix()}}}
	case "stream_event":
		if l.Event.Type == "content_block_delta" && l.Event.Delta.Type == "text_delta" {
			return []Event{{Kind: Delta, Text: l.Event.Delta.Text, Parent: l.Parent}}
		}
	case "assistant", "user":
		var out []Event
		// a subagent's: its own context's
		if u := l.Message.Usage; l.Parent == "" && u.Input+u.Written+u.Read > 0 {
			out = append(out, Event{Kind: used, Tokens: u.Input + u.Written + u.Read})
		}
		var parts []claudePart
		if json.Unmarshal(l.Message.Content, &parts) != nil {
			return out // a user's as text: a command's output, a summary, not theirs
		}
		for _, p := range parts {
			switch {
			case p.Type == "text" && l.Type == "assistant" && strings.TrimSpace(p.Text) != "":
				out = append(out, Event{Kind: Message, Text: p.Text, Parent: l.Parent})
			case p.Type == "tool_use":
				out = append(out, Event{Kind: Tool, Tool: p.Name, ToolID: p.ID, Input: p.Input, Parent: l.Parent})
			case p.Type == "tool_result":
				out = append(out, Event{Kind: Result, ToolID: p.ToolUseID, Text: resultText(p.Content), Failed: p.IsError, Parent: l.Parent})
			}
		}
		return out
	case "result":
		if l.Turns != nil && *l.Turns == 0 && c.noted.Load() > 0 && !l.IsError { // a note's
			c.noted.Add(-1)
			return nil
		}
		c.over.Store(true)
		asked := c.interrupting.Swap(false)
		switch {
		case asked && l.Subtype == "error_during_execution":
			return []Event{{Kind: Over, Interrupted: true, Cost: l.Cost}}
		case l.IsError:
			why := strings.Join(l.Errors, "\n")
			if why == "" {
				why = l.Result
			}
			if why == "" {
				why = l.Subtype
			}
			return []Event{{Kind: Over, Failed: true, Text: why, Cost: l.Cost}}
		}
		return []Event{{Kind: Over, Cost: l.Cost}}
	}
	return nil
}

// claudeSpent: nil: raw isn't get_usage's
func claudeSpent(raw json.RawMessage) *wire.Spent {
	var s struct {
		Cost     *float64 `json:"total_cost_usd"`
		Requests int64    `json:"total_api_duration_ms"`
		Wall     int64    `json:"total_duration_ms"`
		Added    int      `json:"total_lines_added"`
		Removed  int      `json:"total_lines_removed"`
		Models   map[string]struct {
			CostUSD                                                                   float64
			InputTokens, OutputTokens, CacheReadInputTokens, CacheCreationInputTokens int64
		} `json:"model_usage"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil || s.Cost == nil {
		return nil
	}
	out := &wire.Spent{Cost: *s.Cost, Requests: s.Requests, Wall: s.Wall, Added: s.Added, Removed: s.Removed}
	for name, m := range s.Models {
		out.Models = append(out.Models, wire.ModelSpent{Model: name, Cost: m.CostUSD, In: m.InputTokens + m.CacheCreationInputTokens,
			Out: m.OutputTokens, Cached: m.CacheReadInputTokens})
	}
	slices.SortFunc(out.Models, func(a, b wire.ModelSpent) int { // the dearest first
		return cmp.Or(cmp.Compare(b.Cost, a.Cost), strings.Compare(a.Model, b.Model))
	})
	return out
}

// rules: of what Claude suggests, its rules for good, or none: its mode for
// the session. Not the directories it'd open
func rules(suggested []json.RawMessage) json.RawMessage {
	of := func(kind string) []json.RawMessage {
		var out []json.RawMessage
		for _, s := range suggested {
			var u struct{ Type string }
			if json.Unmarshal(s, &u) == nil && u.Type == kind {
				out = append(out, s)
			}
		}
		return out
	}
	kept := of("addRules")
	if len(kept) == 0 {
		kept = of("setMode")
	}
	b, _ := json.Marshal(kept)
	return b
}

func (*claude) answer(ask wire.Ask, decision json.RawMessage) ([]byte, error) {
	var d map[string]any
	if err := json.Unmarshal(decision, &d); err != nil {
		return nil, err
	}
	switch d["behavior"] {
	case "allow":
		if d["updatedInput"] == nil { // nil: wanted, as it was
			d["updatedInput"] = ask.Input
		}
	case "deny":
	default:
		return nil, fmt.Errorf("no such behavior: %v", d["behavior"])
	}
	return jsonLine(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": ask.ID, "response": d}}), nil
}

// resultText: its images are told there are
func resultText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []claudePart
	if json.Unmarshal(content, &parts) != nil {
		return ""
	}
	var out []string
	for _, p := range parts {
		if p.Type == "text" {
			out = append(out, p.Text)
		} else {
			out = append(out, "["+p.Type+"]")
		}
	}
	return strings.Join(out, "\n")
}

// find: a harness's program as env's PATH has it, else in ~/.local/bin: the
// daemon's PATH, from systemd, lacks it
func find(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	path := ""
	for _, e := range env {
		if p, ok := strings.CutPrefix(e, "PATH="); ok {
			path = p
		}
	}
	home, _ := os.UserHomeDir()
	for _, dir := range append(filepath.SplitList(path), filepath.Join(home, ".local", "bin")) {
		file := filepath.Join(dir, name)
		if info, err := os.Stat(file); filepath.IsAbs(dir) && err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return file, nil
		}
	}
	return "", errors.New(name + " not found (PATH, ~/.local/bin)")
}
