package transcript

import (
	"bytes"
	"cmp"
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

// A subagent's end is told by what started it, in its transcript: a
// <task-notification> (mostly, as they run in the background), or the result
// of the call that ran it. Its transcript is <session>/subagents/agent-<id>.jsonl,
// what it was started on in agent-<id>.meta.json.

type SubState int

const (
	SubRunning SubState = iota
	SubDone
	SubFailed
	SubStopped // cut short: told to stop, or the process it ran in gone, no end told
)

type Subagent struct {
	ID      string
	About   string
	Started time.Time
	Last    time.Time
	State   SubState
	Tool    string // the last tool it called, its input in a line
	On      string
	Said    string // the first line of its report, else of what it last wrote
	Tokens  int
	Steps   []Step
	Stepped int // how many in all
}

type Step struct{ Tool, Text string }

const keepSteps = 8

// Crew: the first started first
type Crew struct {
	Subagents []Subagent
	Tasks     []Task
	Prompted  time.Time
}

// Crews reads only what was written since the last read. One read at a time.
type Crews struct {
	path     string
	read     int64
	prompted time.Time
	kids     map[string]*kid
	ends     map[string]end  // by subagent (its id, or the call that ran it), by task
	calls    map[string]call // the calls that may start a task, or stop one, their results to come
	tasks    map[string]*Task
}

type kid struct {
	Subagent
	read int64
	call string
}

type end struct {
	first, at time.Time // told first, last: again as its session takes it in, once more after it went on
	state     SubState
	how       string
}

// since: when its process started (zero: not known)
func (c *Crews) Read(path string, since time.Time) Crew {
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	files, _ := filepath.Glob(filepath.Join(dir, "agent-*.jsonl"))
	if c.path != path {
		*c = Crews{path: path, kids: map[string]*kid{}, ends: map[string]end{}, calls: map[string]call{}, tasks: map[string]*Task{}}
	}
	for _, f := range files {
		id := kidID(f)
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
	}
	// All known first: one's end may be told in another's transcript
	for _, f := range files {
		k := c.kids[kidID(f)]
		for _, l := range newLines(f, &k.read) {
			k.line(l)
			c.task(l) // one it started itself
			c.ended(l)
		}
	}
	for _, l := range newLines(path, &c.read) {
		c.task(l)
		c.ended(l)
		if bytes.Contains(l, []byte(`"tool_result"`)) || !bytes.Contains(l, []byte(`"user"`)) { // no prompt: what's read, printed
			continue
		}
		for _, e := range Parse(l) {
			if e.Kind == Prompt && e.At.After(c.prompted) {
				c.prompted = e.At
			}
		}
	}
	crew := Crew{Prompted: c.prompted, Tasks: c.told(since)}
	for _, k := range c.kids {
		s := k.Subagent
		if s.Started.IsZero() { // nothing written yet
			continue
		}
		e, ok := c.ends[k.ID]
		if !ok {
			e, ok = c.ends[k.call]
		}
		switch { // it wrote since: told to go on
		case ok && !e.at.Before(s.Last):
			s.State = e.state
		case s.Last.Before(since):
			s.State = SubStopped
		}
		crew.Subagents = append(crew.Subagents, s)
	}
	slices.SortFunc(crew.Subagents, func(a, b Subagent) int {
		return cmp.Or(a.Started.Compare(b.Started), strings.Compare(a.ID, b.ID))
	})
	return crew
}

func kidID(file string) string {
	return strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "agent-"), ".jsonl")
}

// newLines: the file shorter: rewritten, read anew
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
			k.step(Step{Text: k.Said})
		case b.Type == "tool_use" && b.Name == "SubagentHandback":
			var in struct{ Message string }
			if json.Unmarshal(b.Input, &in) == nil && strings.TrimSpace(in.Message) != "" {
				k.Said = firstLine(clean.String(in.Message))
			}
		case b.Type == "tool_use":
			k.Tool, k.On = clean.String(b.Name), clean.String(summary(b.Input))
			k.step(Step{k.Tool, k.On})
		}
	}
}

func (k *kid) step(s Step) {
	k.Stepped++
	k.Steps = append(k.Steps, s)
	k.Steps = k.Steps[max(len(k.Steps)-keepSteps, 0):]
}

var (
	taskID     = regexp.MustCompile(`<task-id>([^<]+)</task-id>`)
	taskStatus = regexp.MustCompile(`<status>([^<]+)</status>`)
	taskExit   = regexp.MustCompile(`exit code (\d+)`) // in its <summary>
)

// ended: the end raw tells, of a subagent or a task, if it does
func (c *Crews) ended(raw []byte) {
	notified, result := bytes.Contains(raw, []byte("<task-notification>")), bytes.Contains(raw, []byte(`"tool_result"`))
	if result && !slices.ContainsFunc(c.kidCalls(), func(call string) bool { return bytes.Contains(raw, []byte(call)) }) {
		result = false
	}
	if !notified && !result {
		return
	}
	var l struct {
		Timestamp  time.Time
		Content    json.RawMessage // a prompt queued
		Message    struct{ Content json.RawMessage }
		Result     json.RawMessage                  `json:"toolUseResult"`
		Attachment struct{ Prompt json.RawMessage } // one taken in as it worked
	}
	if json.Unmarshal(raw, &l) != nil {
		return
	}
	for _, content := range []json.RawMessage{l.Content, l.Message.Content, l.Attachment.Prompt} {
		var s string // a notification itself, not one quoted by a tool's result
		if json.Unmarshal(content, &s) != nil || !strings.HasPrefix(strings.TrimSpace(s), "<task-notification>") {
			continue
		}
		id, status := taskID.FindStringSubmatch(s), taskStatus.FindStringSubmatch(s)
		if id == nil || status == nil {
			continue
		}
		state, how := SubFailed, ""
		switch status[1] {
		case "completed":
			state = SubDone
		case "killed", "stopped":
			state, how = SubStopped, "stopped"
		}
		if exit := taskExit.FindStringSubmatch(s); exit != nil && state == SubFailed {
			how = "exit " + exit[1]
		}
		c.end(id[1], l.Timestamp, state, how)
	}
	if !result {
		return
	}
	var how struct{ Status string }
	if json.Unmarshal(l.Result, &how) == nil && how.Status == "async_launched" { // gone to the background: to come
		return
	}
	var results []struct {
		ID     string `json:"tool_use_id"`
		Failed bool   `json:"is_error"`
	}
	if json.Unmarshal(l.Message.Content, &results) == nil {
		for _, r := range results {
			state := SubDone
			if r.Failed {
				state = SubFailed
			}
			if r.ID != "" {
				c.end(r.ID, l.Timestamp, state, "")
			}
		}
	}
}

func (c *Crews) kidCalls() []string {
	var out []string
	for _, k := range c.kids {
		if k.call != "" {
			out = append(out, k.call)
		}
	}
	return out
}

func (c *Crews) end(id string, at time.Time, state SubState, how string) {
	e, ok := c.ends[id]
	if !at.After(e.at) {
		return
	}
	if !ok {
		e.first = at
	}
	e.at, e.state, e.how = at, state, how
	c.ends[id] = e
}
