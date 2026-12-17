package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"deck/source"
)

// ClaudeAsk: Claude Code's PermissionRequest hook (deck agent claude-ask):
// lets deck answer what an agent asks, as its terminal can meanwhile,
// whichever answers first. The request written to <requests>/<session>
// (its id, the tool, its input, Claude's rules to stop asking), its answer
// awaited in <requests>/<session>.answer (the id, Claude's decision), then
// told Claude. Steps aside (no decision) once the agent no longer waits
// (answered in its terminal), or after 10 minutes
//
// Its usage: deck help claude-ask (help/text/claude-ask.txt)
func ClaudeAsk(in io.Reader, out io.Writer) int {
	var payload struct {
		Session     string          `json:"session_id"`
		Prompt      string          `json:"prompt_id"`
		Tool        json.RawMessage `json:"tool_name"`
		Input       json.RawMessage `json:"tool_input"`
		Suggestions json.RawMessage `json:"permission_suggestions"`
	}
	data, _ := io.ReadAll(in)
	if json.Unmarshal(data, &payload) != nil || payload.Session == "" {
		return 0
	}
	requests := filepath.Join(source.RuntimeHome(), "agent-requests")
	request := filepath.Join(requests, payload.Session)
	answer := request + ".answer"
	stateFile := filepath.Join(source.AgentsDir(), payload.Session)
	id := payload.Prompt + "-" + strconv.Itoa(os.Getpid())
	_ = os.MkdirAll(requests, 0o755)
	_ = os.Remove(answer)
	rules := payload.Suggestions
	if t := bytes.TrimSpace(rules); len(t) == 0 || string(t) == "null" || string(t) == "false" {
		rules = json.RawMessage("[]")
	}
	body, err := json.Marshal(struct {
		ID    string          `json:"id"`
		Tool  json.RawMessage `json:"tool"`
		Input json.RawMessage `json:"input"`
		Rules json.RawMessage `json:"rules"`
	}{id, orNull(payload.Tool), orNull(payload.Input), rules})
	if err != nil {
		return 0
	}
	temp := request + "." + strconv.Itoa(os.Getpid())
	if os.WriteFile(temp, append(body, '\n'), 0o644) != nil || os.Rename(temp, request) != nil {
		_ = os.Remove(temp)
		return 0 // (no request written: nothing to wait for)
	}
	// Gone with it: its request, unless another's since (the next one
	// asked, right as this one steps aside)
	idOf := func(file string) (string, json.RawMessage) {
		var r struct {
			ID       any             `json:"id"`
			Decision json.RawMessage `json:"decision"`
		}
		data, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(data, &r) != nil || r.ID == nil {
			return "", nil
		}
		return fmt.Sprint(r.ID), r.Decision
	}
	cleanup := func() {
		if got, _ := idOf(request); got == id {
			_ = os.Remove(request)
		}
		_ = os.Remove(temp)
	}
	defer cleanup()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() { <-signals; cleanup(); os.Exit(1) }()

	// Its state: attention once the hook beside this one told it (see
	// claude-hook); after, anything else: answered in its terminal
	waited := false
	for range 2000 { // (0.3s each: 10 minutes)
		if info, err := os.Stat(answer); err == nil && info.Size() > 0 {
			if got, decision := idOf(answer); got == id {
				var compact bytes.Buffer
				if json.Compact(&compact, decision) != nil {
					compact.Reset()
					compact.WriteString("null")
				}
				fmt.Fprintf(out, `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":%s}}`+"\n", compact.Bytes())
				_ = os.Remove(answer)
				return 0
			}
		}
		state := ""
		if data, err := os.ReadFile(stateFile); err == nil {
			if f := strings.Fields(string(data)); len(f) > 0 {
				state = f[0]
			}
		}
		if state == "attention" {
			waited = true
		} else if waited {
			return 0
		}
		time.Sleep(300 * time.Millisecond)
	}
	return 0
}

// orNull: a JSON value missing as null
func orNull(v json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(v)) == 0 {
		return json.RawMessage("null")
	}
	return v
}

var (
	gitPush      = regexp.MustCompile(`(?m)(^|[^[:alnum:]_-])git +push\b`)
	ghChange     = regexp.MustCompile(`(?m)(^|[^[:alnum:]_-])gh +(pr +(create|edit|ready|merge|close|reopen|comment|review)|run +rerun)\b`)
	ghAPI        = regexp.MustCompile(`(?m)(^|[^[:alnum:]_-])gh +api\b`)
	ghGraphQL    = regexp.MustCompile(`(?m)(^|[^[:alnum:]_-])gh +api +graphql\b`)
	mutation     = regexp.MustCompile(`\bmutation\b`)
	writeMethod  = regexp.MustCompile(`(?i)(-X|--method)[ =]*(POST|PATCH|PUT|DELETE)\b`)
	getMethod    = regexp.MustCompile(`(?i)(-X|--method)[ =]*GET\b`)
	apiFields    = regexp.MustCompile(` (-f|-F|--field|--raw-field|--input)[ =]`)
	linearWrite  = regexp.MustCompile(`linear_mcp_server_(save|create|update|delete)_`)
	ticketID     = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,9}-[0-9]+\b`)
	linearWrites = []string{"mcp__*linear*__save_*", "mcp__*linear*__create_*", "mcp__*linear*__update_*", "mcp__*linear*__delete_*"}
)

// changeKind: what a tool call changed: push (git push), github, linear;
// "" for nothing (see ClaudeChanged). what: its command or code (a Linear
// tool's: its input, for the tickets it names)
func changeKind(tool, what string, input json.RawMessage) (kind, named string) {
	named = what
	switch {
	case tool == "Bash":
		switch {
		case gitPush.MatchString(what):
			kind = "push"
		case ghChange.MatchString(what):
			kind = "github"
		case ghAPI.MatchString(what):
			// GraphQL: a mutation; REST: its method told, but GET (gh's -f,
			// -F alone make it a POST: a GraphQL query's too, told above)
			switch {
			case ghGraphQL.MatchString(what):
				if mutation.MatchString(what) {
					kind = "github"
				}
			case writeMethod.MatchString(what):
				kind = "github"
			case apiFields.MatchString(what) && !getMethod.MatchString(what):
				kind = "github"
			}
		}
	case strings.HasPrefix(tool, "mcp__") && strings.HasSuffix(tool, "codemode_execute"):
		if linearWrite.MatchString(what) {
			kind = "linear"
		}
	default:
		for _, glob := range linearWrites {
			if ok, _ := path.Match(glob, tool); ok {
				kind = "linear"
				var compact bytes.Buffer
				if json.Compact(&compact, input) == nil {
					named = compact.String()
				} else {
					named = ""
				}
				break
			}
		}
	}
	return kind, named
}

// namedTickets: the tickets text names (their identifiers, the first 10,
// sorted), those of teams the caches know (state: the trackers' cache
// files' contents)
func namedTickets(text, caches string) []string {
	teams := map[string]bool{}
	for _, id := range ticketID.FindAllString(caches, -1) {
		teams[id[:strings.LastIndex(id, "-")]] = true
	}
	seen := map[string]bool{}
	var found []string
	for _, id := range ticketID.FindAllString(text, -1) {
		if teams[id[:strings.LastIndex(id, "-")]] && !seen[id] {
			seen[id] = true
			found = append(found, id)
		}
	}
	if len(found) == 0 {
		return nil
	}
	sorted := exec.Command("sort", "-u")
	sorted.Stdin = strings.NewReader(strings.Join(found, "\n") + "\n")
	out, err := sorted.Output()
	if err == nil {
		found = strings.Fields(string(out))
	}
	if len(found) > 10 {
		found = found[:10]
	}
	return found
}

// ClaudeChanged: Claude Code's PostToolUse hook (deck agent claude-changed):
// a tool call that changed something on GitHub or Linear, its trackers
// rerun in the background, at once, and deck told which agent it was
// (source.TouchedDir: a file a session). CLAUDE_CHANGED_DRY set: what it'd
// do printed, not done
//
// Its usage: deck help claude-changed (help/text/claude-changed.txt)
func ClaudeChanged(in io.Reader, out io.Writer) int {
	var payload struct {
		Session string          `json:"session_id"`
		Tool    string          `json:"tool_name"`
		Input   json.RawMessage `json:"tool_input"`
	}
	data, _ := io.ReadAll(in)
	var input map[string]json.RawMessage
	if json.Unmarshal(data, &payload) != nil || json.Unmarshal(orNull(payload.Input), &input) != nil {
		return 0
	}
	what := ""
	for _, key := range []string{"command", "code"} {
		if v, ok := input[key]; ok && string(v) != "null" && string(v) != "false" {
			what = jsonString(v)
			break
		}
	}
	if payload.Session == "" || what == "" {
		return 0
	}
	kind, named := changeKind(payload.Tool, what, payload.Input)
	if kind == "" {
		return 0
	}

	// The tickets named, for linear-projects and deck: those of teams the
	// caches know (one unknown fails linear-projects' --ticket whole)
	linear := filepath.Join(source.StateHome(), "linear")
	issues, _ := os.ReadFile(filepath.Join(linear, "issues", "issues.tsv"))
	projects, _ := os.ReadFile(filepath.Join(linear, "projects", "projects.tsv"))
	tickets := namedTickets(named, string(issues)+string(projects))

	if os.Getenv("CLAUDE_CHANGED_DRY") != "" {
		fmt.Fprintln(out, kind+" "+strings.Join(tickets, " "))
		return 0
	}

	// deck: told, the session's file written anew (renamed into place:
	// read whole), kind and tickets tab separated
	if dir := source.TouchedDir(); os.MkdirAll(dir, 0o755) == nil {
		temp := filepath.Join(dir, "."+payload.Session+"."+strconv.Itoa(os.Getpid()))
		if os.WriteFile(temp, []byte(kind+"\t"+strings.Join(tickets, " ")+"\n"), 0o644) == nil {
			_ = os.Rename(temp, filepath.Join(dir, payload.Session))
		}
	}

	switch kind {
	case "github":
		if line := source.Command("github-refresh", "merge-queue", "review-queue", "local-work"); line != nil {
			_ = syscall.Exec(line[0], line, os.Environ())
		}
	case "linear":
		if bin := source.Bin(); bin != "" {
			setsid(append([]string{"bash", "-c", `
      deck=$1; shift
      [ $# -gt 0 ] && "$deck" track linear-projects --ticket "$@" >/dev/null 2>&1 &
      "$deck" track linear-issues >/dev/null 2>&1 &
      wait`, "bash", bin}, tickets...)...)
		}
	}
	return 0
}

// jsonString: a JSON value as jq's tostring tells it (a string: as is)
func jsonString(v json.RawMessage) string {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var compact bytes.Buffer
	if json.Compact(&compact, v) != nil {
		return ""
	}
	return compact.String()
}

var nvim = regexp.MustCompile(`(^|/)nvim$`)

// CloseWindow: agent-close-window, the kitty OS window holding the
// calling kitty window closed (all its tabs), once an agent stopped, so
// that its neovim tab does not keep it around. Neovim is asked to quit
// rather than killed: with unsaved changes, it asks what to do with them
//
// Its usage: deck help agent-close-window (help/text/agent-close-window.txt)
func CloseWindow() int {
	if os.Getenv("KITTY_LISTEN_ON") == "" || os.Getenv("KITTY_WINDOW_ID") == "" {
		return 1
	}
	self, err := strconv.Atoi(os.Getenv("KITTY_WINDOW_ID"))
	if err != nil {
		return 1 // (jq --argjson failing)
	}
	listing, err := exec.Command("kitty", "@", "ls").Output()
	var windows []struct {
		Tabs []struct {
			Windows []struct {
				ID         int `json:"id"`
				Foreground []struct {
					Cmdline []string `json:"cmdline"`
				} `json:"foreground_processes"`
			} `json:"windows"`
		} `json:"tabs"`
	}
	if err != nil || json.Unmarshal(listing, &windows) != nil {
		return 0
	}
	for _, w := range windows {
		mine := false
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				mine = mine || win.ID == self
			}
		}
		if !mine {
			continue
		}
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if win.ID == self {
					continue
				}
				editor := false
				for _, p := range win.Foreground {
					editor = editor || len(p.Cmdline) > 0 && nvim.MatchString(p.Cmdline[0])
				}
				match := "id:" + strconv.Itoa(win.ID)
				if editor {
					_ = exec.Command("kitty", "@", "send-text", "--match", match, "\x1b:confirm qa\r").Run()
				} else {
					_ = exec.Command("kitty", "@", "close-window", "--match", match).Run()
				}
			}
		}
	}
	// The calling window closes along with the command it runs
	return 0
}
