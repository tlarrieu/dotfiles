package agentd

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"deck/agentd/wire"
	"deck/agents"
	"deck/source"
)

// claude: Claude Code's adapter: claude -p, stream-json both ways (what the
// Agent SDK speaks; undocumented for others: pinned by testdata/claude,
// recorded from 2.1.355, see its README.md)
type claude struct {
	asked        atomic.Int64 // (its control requests' ids)
	noted        atomic.Int64 // (notes told: each has a result of its own, no turn's)
	interrupting atomic.Bool  // (an interrupt asked: its turn's end tells it as an error, as any)
}

func (*claude) program() string { return "claude" }

func (c *claude) command(session string, q Request) []string {
	line := []string{c.program(), "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages",
		// (what it asks, asked here: "stdio", undocumented, is the Agent
		// SDK's; without it, denied without a word)
		"--permission-prompts", "host", "--permission-prompt-tool", "stdio"}
	// My settings, as fish's claude has them (its hooks)
	if s := filepath.Join(source.ConfigHome(), "claude", "settings.json"); exists(s) {
		line = append(line, "--settings", s)
	}
	line = append(line, q.Args...)
	if q.Context != "" { // (kept by its session: resumed, there still)
		line = append(line, "--append-system-prompt", q.Context)
	}
	if q.Resume != "" {
		return append(line, "--resume", session)
	}
	return append(line, "--session-id", session)
}

// resumable: whether session id can be, in dir: Claude keeps them by
// directory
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

// claudeTranscript: session id's, started in dir
func claudeTranscript(dir, id string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects", notName.ReplaceAllString(dir, "-"), id+".jsonl")
}

// claudeWritten: session id's, where it's written (none yet: ""). Not
// always dir's, where it says it is: a cd moves it, not its transcript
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

// notName: what Claude writes as - in a directory's name
var notName = regexp.MustCompile(`[^a-zA-Z0-9]`)

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// control: a control request, with fields (name, value…); its id
func (c *claude) control(subtype string, fields ...any) (string, []byte) {
	id, request := fmt.Sprintf("deck-%d", c.asked.Add(1)), map[string]any{"subtype": subtype}
	for i := 0; i+1 < len(fields); i += 2 {
		request[fields[i].(string)] = fields[i+1]
	}
	return id, jsonLine(map[string]any{"type": "control_request", "request_id": id, "request": request})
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

func (c *claude) look() []byte {
	_, b := c.control("get_settings")
	return b
}

// measure: what /context tells. It may count with the API: asked when what
// its messages tell (see used) won't do, not each turn
func (c *claude) measure() []byte {
	_, b := c.control("get_context_usage")
	return b
}

func (c *claude) title(about string) (string, []byte) {
	return c.control("generate_session_title", "description", about, "persist", true)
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
	if mode == "default" { // (as its command line names it)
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

// claudeKept: what keep keeps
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

func (c *claude) hello() []byte {
	_, b := c.control("initialize")
	return b
}

func (*claude) prompt(text string, images []string) ([]byte, error) {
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
	_, b := c.control("interrupt")
	return b
}

// claudeTerminal: its commands about its terminal, none here
var claudeTerminal = []string{"color", "focus", "heapdump", "reload-plugins"}

// claudeLine: what we read of a line of its
type claudeLine struct {
	Type, Subtype string
	Status        string
	Session       string `json:"session_id"`
	Parent        string `json:"parent_tool_use_id"` // (a subagent's: the tool call that runs it)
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
			Commands    []struct{ Name, Description, ArgumentHint string }
			Models      []struct {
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
			Session json.RawMessage // get_usage's (see claudeSpent)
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

// claudePart: a part of a message's content
type claudePart struct {
	Type, Text string
	ID, Name   string          // tool_use
	Input      json.RawMessage //
	ToolUseID  string          `json:"tool_use_id"` // tool_result
	IsError    bool            `json:"is_error"`    //
	Content    json.RawMessage //
}

func (c *claude) read(line []byte) []Event {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	switch l.Type {
	case "system":
		switch {
		case l.Subtype == "init": // (each turn's, and /clear's: another session)
			return []Event{{Kind: Init, Session: l.Session, Transcript: claudeWritten(l.Cwd, l.Session), Model: l.Model, Mode: l.Mode}}
		case l.Subtype == "compact_boundary":
			return []Event{{Kind: compacted}}
		case l.Subtype == "status" && l.Status == "requesting": // (woken by what it left running, say: no prompt of ours)
			return []Event{{Kind: Turn}}
		case l.Mode != "": // (changed: a plan approved, say)
			return []Event{{Kind: wire.Set, Mode: l.Mode}}
		}
	case "control_response":
		r := l.Response
		e := Event{Kind: controlled, ToolID: r.RequestID, Failed: r.Subtype != "success", Text: r.Error, Model: r.Response.Model,
			Mode: cmp.Or(r.Response.Mode, r.Response.CurrentMode)}
		if len(r.Response.Commands) > 0 || len(r.Response.Models) > 0 {
			e.Options = &wire.Options{}
			for _, c := range r.Response.Commands {
				// (not its own: hidden, gone, its terminal's alone)
				if !strings.HasPrefix(c.Name, "_") && !strings.HasPrefix(c.Description, "(removed)") && !slices.Contains(claudeTerminal, c.Name) {
					e.Options.Commands = append(e.Options.Commands, wire.Choice{Value: c.Name, About: c.Description, Hint: c.ArgumentHint})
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
		if r.Response.MaxTokens > 0 { // (its model: get_settings's to tell)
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
		// (a subagent's: its own context's)
		if u := l.Message.Usage; l.Parent == "" && u.Input+u.Written+u.Read > 0 {
			out = append(out, Event{Kind: used, Tokens: u.Input + u.Written + u.Read})
		}
		var parts []claudePart
		if json.Unmarshal(l.Message.Content, &parts) != nil {
			return out // (a user's as text: a command's output, a summary, not theirs)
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
		if l.Turns != nil && *l.Turns == 0 && c.noted.Load() > 0 && !l.IsError { // (a note's)
			c.noted.Add(-1)
			return nil
		}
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

// claudeSpent: what its session cost, as get_usage tells it (nil: raw isn't
// that)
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
	slices.SortFunc(out.Models, func(a, b wire.ModelSpent) int { // (the dearest first)
		return cmp.Or(cmp.Compare(b.Cost, a.Cost), strings.Compare(a.Model, b.Model))
	})
	return out
}

// rules: of what Claude suggests to stop asking, what to: its rules, for
// good; none, its mode for the session. Not both, nor the directories it'd
// open: more than what the choice says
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
		if d["updatedInput"] == nil { // (wanted, as it was)
			d["updatedInput"] = ask.Input
		}
	case "deny":
	default:
		return nil, fmt.Errorf("no such behavior: %v", d["behavior"])
	}
	return jsonLine(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": ask.ID, "response": d}}), nil
}

// resultText: a tool's result as text: its text parts', an array's (its
// images: told there are)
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

// find: a harness's program as env's PATH has it, else in ~/.local/bin
// (systemd's PATH, the daemon's, lacks it)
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
