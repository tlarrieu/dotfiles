package transcript

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"deck/clean"
)

// The subagents a session of Claude Code's started: a transcript each, in
// <session>/subagents beside its own (agent-<id>.jsonl, what it was
// started on in agent-<id>.meta.json). Their own end tells nothing (a tool
// call's result, most often): the one that started it's told, in its
// transcript, a <task-notification> (in the background, as they mostly
// run), or the result of the call that ran it

type SubState int

const (
	SubRunning SubState = iota
	SubDone
	SubFailed
	SubStopped // cut short: the process it ran in is gone, no end told
)

// Subagent: one of them, as its transcript has it
type Subagent struct {
	ID      string
	About   string // what it's for, in a few words
	Started time.Time
	Last    time.Time // when it last wrote
	State   SubState
	Tool    string // the last tool it called, its input in a line
	On      string
	Said    string // the first line of its report, else of what it last wrote
	Tokens  int    // its context's
}

// Crew: a session's subagents, the first started first; when its latest
// prompt was taken
type Crew struct {
	Subagents []Subagent
	Prompted  time.Time
}

// Crews reads a session's Crew, again and again: each time, what was
// written since alone. One read at a time
type Crews struct {
	path     string // the session's transcript
	read     int64
	prompted time.Time
	kids     map[string]*kid
	ends     map[string]end // by subagent (its id, or the call that ran it)
}

type kid struct {
	Subagent
	read int64
	call string // the tool call that ran it
}

type end struct {
	at     time.Time
	failed bool
}

// Read: the crew of the session whose transcript is at path, run by a
// process started at since (zero: not known)
func (c *Crews) Read(path string, since time.Time) Crew {
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	files, _ := filepath.Glob(filepath.Join(dir, "agent-*.jsonl"))
	if len(files) == 0 { // (its own transcript not read for nothing)
		return Crew{}
	}
	if c.path != path {
		*c = Crews{path: path, kids: map[string]*kid{}, ends: map[string]end{}}
	}
	for _, f := range files {
		id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "agent-"), ".jsonl")
		k := c.kids[id]
		if k == nil {
			k = &kid{Subagent: Subagent{ID: id}}
			c.kids[id] = k
		}
		if k.call == "" {
			var meta struct{ Description, ToolUseID string }
			if b, err := os.ReadFile(strings.TrimSuffix(f, ".jsonl") + ".meta.json"); err == nil && json.Unmarshal(b, &meta) == nil {
				k.call, k.About = meta.ToolUseID, firstLine(clean.String(meta.Description))
			}
		}
		for _, l := range newLines(f, &k.read) {
			k.line(l)
			c.ended(l) // (one it started itself)
		}
	}
	for _, l := range newLines(path, &c.read) {
		c.ended(l)
		if bytes.Contains(l, []byte(`"tool_result"`)) { // (no prompt: what's read, printed)
			continue
		}
		for _, e := range Parse(l) {
			if e.Kind == Prompt && e.At.After(c.prompted) {
				c.prompted = e.At
			}
		}
	}
	crew := Crew{Prompted: c.prompted}
	for _, k := range c.kids {
		s := k.Subagent
		if s.Started.IsZero() { // (nothing written yet)
			continue
		}
		e, ok := c.ends[k.ID]
		if !ok {
			e, ok = c.ends[k.call]
		}
		switch { // (it wrote since: told to go on)
		case ok && !e.at.Before(s.Last) && e.failed:
			s.State = SubFailed
		case ok && !e.at.Before(s.Last):
			s.State = SubDone
		case s.Last.Before(since):
			s.State = SubStopped
		}
		crew.Subagents = append(crew.Subagents, s)
	}
	slices.SortFunc(crew.Subagents, func(a, b Subagent) int {
		if d := a.Started.Compare(b.Started); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return crew
}

// newLines: the whole lines of the file at path past *read, moved on (the
// file shorter: rewritten, read anew)
func newLines(path string, read *int64) [][]byte {
	st, err := os.Stat(path)
	if err != nil || st.Size() == *read {
		return nil
	}
	if st.Size() < *read {
		*read = 0
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.NewSectionReader(f, *read, st.Size()-*read))
	if err != nil {
		return nil
	}
	whole := bytes.LastIndexByte(data, '\n') + 1
	*read += int64(whole)
	return bytes.Split(data[:whole], []byte("\n"))
}

// line: what a line of its transcript adds
func (k *kid) line(raw []byte) {
	var l struct {
		Type      string
		Timestamp time.Time
		Message   struct {
			Content json.RawMessage
			Usage   struct {
				Input   int `json:"input_tokens"`
				Written int `json:"cache_creation_input_tokens"`
				Read    int `json:"cache_read_input_tokens"`
			}
		}
	}
	if len(raw) == 0 || json.Unmarshal(raw, &l) != nil || l.Timestamp.IsZero() {
		return
	}
	if k.Started.IsZero() {
		k.Started = l.Timestamp
	}
	if l.Timestamp.After(k.Last) {
		k.Last = l.Timestamp
	}
	if l.Type != "assistant" {
		return
	}
	if u := l.Message.Usage; u.Input+u.Written+u.Read > 0 {
		k.Tokens = u.Input + u.Written + u.Read
	}
	var blocks []block
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case b.Type == "text" && strings.TrimSpace(b.Text) != "":
			k.Said = firstLine(clean.String(b.Text))
		case b.Type == "tool_use" && b.Name == "SubagentHandback": // (its report)
			var in struct{ Message string }
			if json.Unmarshal(b.Input, &in) == nil && strings.TrimSpace(in.Message) != "" {
				k.Said = firstLine(clean.String(in.Message))
			}
		case b.Type == "tool_use":
			k.Tool, k.On = clean.String(b.Name), clean.String(summary(b.Input))
		}
	}
}

var (
	taskID     = regexp.MustCompile(`<task-id>([^<]+)</task-id>`)
	taskStatus = regexp.MustCompile(`<status>([^<]+)</status>`)
)

// ended: the end of a subagent raw tells, if it does
func (c *Crews) ended(raw []byte) {
	notified, result := bytes.Contains(raw, []byte("<task-notification>")), bytes.Contains(raw, []byte(`"tool_result"`))
	if result && !slices.ContainsFunc(c.calls(), func(call string) bool { return bytes.Contains(raw, []byte(call)) }) {
		result = false
	}
	if !notified && !result {
		return
	}
	var l struct {
		Type      string
		Timestamp time.Time
		Content   json.RawMessage // (a prompt queued)
		Message   struct{ Content json.RawMessage }
		Result    json.RawMessage `json:"toolUseResult"`
	}
	if json.Unmarshal(raw, &l) != nil {
		return
	}
	for _, content := range []json.RawMessage{l.Content, l.Message.Content} {
		var s string // (a notification itself, not one quoted by a tool's result)
		if json.Unmarshal(content, &s) != nil || !strings.HasPrefix(strings.TrimSpace(s), "<task-notification>") {
			continue
		}
		id, status := taskID.FindStringSubmatch(s), taskStatus.FindStringSubmatch(s)
		if id != nil && status != nil {
			c.end(id[1], l.Timestamp, status[1] != "completed")
		}
	}
	if !result {
		return
	}
	var how struct{ Status string }
	if json.Unmarshal(l.Result, &how) == nil && how.Status == "async_launched" { // (gone to the background: to come)
		return
	}
	var results []struct {
		ID     string `json:"tool_use_id"`
		Failed bool   `json:"is_error"`
	}
	if json.Unmarshal(l.Message.Content, &results) == nil {
		for _, r := range results {
			if r.ID != "" {
				c.end(r.ID, l.Timestamp, r.Failed)
			}
		}
	}
}

func (c *Crews) calls() []string {
	var out []string
	for _, k := range c.kids {
		if k.call != "" {
			out = append(out, k.call)
		}
	}
	return out
}

// end: noted, the latest told (again as its session takes it in; once more
// after it went on)
func (c *Crews) end(id string, at time.Time, failed bool) {
	if at.After(c.ends[id].at) {
		c.ends[id] = end{at, failed}
	}
}
