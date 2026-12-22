package transcript

import (
	"bytes"
	"encoding/json"
	"html"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/clean"
)

// What a session runs in the background besides its subagents: its
// commands (started there, or moved there once too long), its monitors
// (a command, each line it prints an event told to the session). Started
// by a tool's call, its result telling the task's id; their events, their
// ends told as a subagent's is (see Crews.ended); a command's output in a
// file of its own

// Task: one of them
type Task struct {
	ID      string
	About   string // what it's for, in a few words (none given: its command)
	Command string
	Monitor bool
	Started time.Time
	Ended   time.Time // (zero: it runs, or not known)
	Until   time.Time // a monitor's: when it expires (zero: never)
	State   SubState
	How     string   // how it ended, but done: "exit 1", "stopped", "expired"
	Events  []Event  // a monitor's, the last ones (see keepEvents)
	Told    int      // how many in all
	Output  []string // a command's last lines, while it runs (see tail)
	file    string   // where they're read
}

// Event: one a monitor told
type Event struct {
	At   time.Time
	Text string
}

const (
	keepEvents = 8
	keepOutput = 8         // lines
	tailBytes  = 16 * 1024 // read for them, at most
	// lateExpiry: a monitor's end not told, how long past its time it's over
	lateExpiry = time.Minute
)

// call: a tool's call, its result to come
type call struct {
	about, command string
	monitor        bool
	stops          string // the task it stops (none: it may start one)
}

var (
	// (what a call that sent its command to the background says, several
	// calls' results in one line: no toolUseResult, then)
	taskSent    = regexp.MustCompile(`(?m)^Command (?:running in background with ID: |did not complete within .* \(ID: )(\w+)`)
	taskOutput  = regexp.MustCompile(`Output is being written to: (/\S+\.output)`)
	monitorSent = regexp.MustCompile(`^Monitor started \(task (\w+)(?:, expires in (\w+))?`)
	taskEvent   = regexp.MustCompile(`(?s)<event>(.*?)</event>`)
)

// task: what raw tells of the tasks: a call that may start one (or stop
// it), its result, a monitor's event
func (c *Crews) task(raw []byte) {
	switch {
	case bytes.Contains(raw, []byte(`"tool_use"`)) && slices.ContainsFunc([]string{"Bash", "Monitor", "TaskStop"}, func(n string) bool { return bytes.Contains(raw, []byte(`"name":"`+n+`"`)) }):
		c.called(raw)
	case bytes.Contains(raw, []byte(`"tool_result"`)):
		for id := range c.calls {
			if bytes.Contains(raw, []byte(id)) {
				c.returned(raw)
				return
			}
		}
	case bytes.Contains(raw, []byte(`"enqueue"`)) && bytes.Contains(raw, []byte("<event>")):
		c.event(raw)
	}
}

func (c *Crews) called(raw []byte) {
	var l struct {
		Type    string
		Message struct{ Content []block }
	}
	if json.Unmarshal(raw, &l) != nil || l.Type != "assistant" {
		return
	}
	for _, b := range l.Message.Content {
		if b.Type != "tool_use" || b.ID == "" || b.Name != "Bash" && b.Name != "Monitor" && b.Name != "TaskStop" {
			continue
		}
		var in struct {
			Command, Description string
			TaskID               string `json:"task_id"`
		}
		if json.Unmarshal(b.Input, &in) != nil {
			continue
		}
		about := in.Description
		if strings.TrimSpace(about) == "" {
			about = in.Command
		}
		c.calls[b.ID] = call{about: firstLine(clean.String(about)), command: clean.String(in.Command), monitor: b.Name == "Monitor", stops: in.TaskID}
	}
}

func (c *Crews) returned(raw []byte) {
	var l struct {
		Timestamp time.Time
		Message   struct{ Content json.RawMessage }
		Result    json.RawMessage `json:"toolUseResult"`
	}
	var results []struct {
		ID      string `json:"tool_use_id"`
		Failed  bool   `json:"is_error"`
		Content json.RawMessage
	}
	if json.Unmarshal(raw, &l) != nil || json.Unmarshal(l.Message.Content, &results) != nil {
		return
	}
	for _, r := range results {
		from, ok := c.calls[r.ID]
		if !ok {
			continue
		}
		delete(c.calls, r.ID)
		if from.stops != "" {
			if !r.Failed {
				c.end(from.stops, l.Timestamp, SubStopped, "stopped")
			}
			continue
		}
		var how struct {
			BackgroundTaskID, BackgroundOutputPath, TaskID string
			TimeoutMs                                      int64
			Persistent                                     bool
		}
		if len(results) == 1 { // (a string, or none: as if)
			_ = json.Unmarshal(l.Result, &how)
		}
		text := resultText(r.Content)
		t := &Task{About: from.about, Command: from.command, Monitor: from.monitor, Started: l.Timestamp}
		if from.monitor {
			t.ID = how.TaskID
			if how.TimeoutMs > 0 && !how.Persistent {
				t.Until = t.Started.Add(time.Duration(how.TimeoutMs) * time.Millisecond)
			}
			if sent := monitorSent.FindStringSubmatch(text); t.ID == "" && sent != nil {
				t.ID = sent[1]
				if d, err := time.ParseDuration(sent[2]); err == nil {
					t.Until = t.Started.Add(d)
				}
			}
		} else {
			t.ID, t.file = how.BackgroundTaskID, how.BackgroundOutputPath
			if sent := taskSent.FindStringSubmatch(text); t.ID == "" && len(results) > 1 && sent != nil {
				t.ID = sent[1]
			}
			if out := taskOutput.FindStringSubmatch(text); t.file == "" && out != nil {
				t.file = out[1]
			}
		}
		if t.ID != "" {
			c.tasks[t.ID] = t
		}
	}
}

func (c *Crews) event(raw []byte) {
	var l struct {
		Operation string
		Timestamp time.Time
		Content   string
	}
	if json.Unmarshal(raw, &l) != nil || l.Operation != "enqueue" || !strings.HasPrefix(strings.TrimSpace(l.Content), "<task-notification>") {
		return
	}
	id, told := taskID.FindStringSubmatch(l.Content), taskEvent.FindStringSubmatch(l.Content)
	if id == nil || told == nil || c.tasks[id[1]] == nil {
		return
	}
	t := c.tasks[id[1]]
	text := strings.TrimSpace(html.UnescapeString(told[1]))
	switch {
	case strings.HasPrefix(text, "[Monitor expired"):
		c.end(t.ID, l.Timestamp, SubStopped, "expired")
		return
	case text == "":
		return
	}
	t.Told++
	t.Events = append(t.Events, Event{l.Timestamp, clean.String(flat(text))})
	t.Events = t.Events[max(len(t.Events)-keepEvents, 0):]
}

// told: the tasks, as Crews.Read tells them, run by a process started at
// since
func (c *Crews) told(since time.Time) []Task {
	var out []Task
	for _, t := range c.tasks {
		t := *t
		e, ended := c.ends[t.ID]
		switch {
		case ended:
			t.State, t.How, t.Ended = e.state, e.how, e.first
		case t.Started.Before(since): // (gone with its process: when, not known)
			t.State, t.How = SubStopped, "stopped"
		case !t.Until.IsZero() && time.Since(t.Until) > lateExpiry:
			t.State, t.How, t.Ended = SubStopped, "expired", t.Until
		case !t.Monitor:
			t.Output = tail(t.file)
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Task) int {
		if d := a.Started.Compare(b.Started); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// tail: the last lines of a command's output, at path: their text alone,
// the blank ones left out (none: nothing printed, or its file gone)
func tail(path string) []string {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	from := max(st.Size()-tailBytes, 0)
	data, err := io.ReadAll(io.NewSectionReader(f, from, tailBytes))
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	if from > 0 && len(lines) > 1 { // (its first: cut)
		lines = lines[1:]
	}
	var out []string
	for _, l := range slices.Backward(lines) {
		l = strings.TrimRight(l, "\r ")
		l = l[strings.LastIndexByte(l, '\r')+1:] // (a progress bar's: as last drawn)
		if l = clean.String(flat(ansi.Strip(l))); strings.TrimSpace(l) == "" {
			continue
		}
		if out = append(out, l); len(out) == keepOutput {
			break
		}
	}
	slices.Reverse(out)
	return out
}

// flat: s, its tabs as spaces (their width: known)
func flat(s string) string { return strings.ReplaceAll(s, "\t", "    ") }
