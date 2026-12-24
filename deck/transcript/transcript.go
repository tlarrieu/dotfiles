// Package transcript reads what an agent's session said and did, from its
// transcript (Claude Code's: JSON lines, see Read): its prompts, its
// answers, the tools it ran and what they returned
package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"deck/clean"
)

type Kind int

const (
	Prompt      Kind = iota // what I asked
	Text                    // what it answered
	Tool                    // a tool it ran: Name, and Text, a summary of its input
	Result                  // what that returned (its first lines)
	Output                  // what a command of mine printed (!…, /usage)
	Compacted               // the context got summarized there
	Retry                   // its request failed, tried again: why; Name: which try ("7 of 10"), At: when it's due
	Interrupted             // I stopped it there (see Cancelled)
)

type Entry struct {
	Kind  Kind
	Name  string // the tool's
	Text  string
	Lines int       // a result's, in all
	Error bool      // a result's
	Input string    // a tool's, as it's called
	At    time.Time // a prompt's: when Claude Code took it (zero: not said)
}

// Tail: how much of a transcript's end Read reads (they grow to many MB)
const Tail = 2 << 20

// Read: the entries of the transcript at path appended past after (where
// a Read before told its last whole line ended: appended true), else (0,
// or the file now shorter: rewritten) those in its last Tail bytes; and
// where its last whole line ends now (one still being written: read whole
// next time). A running agent's grows by a line or two a poll: read alone
func Read(path string, after int64) (entries []Entry, end int64, appended bool, err error) {
	return read(path, after, Tail)
}

// ReadAll: all of the transcript at path; where its last whole line ends
func ReadAll(path string) (entries []Entry, end int64, err error) {
	entries, end, _, err = read(path, 0, math.MaxInt64)
	return entries, end, err
}

func read(path string, after, tail int64) (entries []Entry, end int64, appended bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, false, err
	}
	from, appended := after, after > 0 && after <= st.Size()
	if !appended {
		from = max(st.Size()-tail, 0)
	}
	data, err := io.ReadAll(io.NewSectionReader(f, from, st.Size()-from))
	if err != nil {
		return nil, 0, false, err
	}
	if !appended && from > 0 { // mid-line: from the next one
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data, from = data[i+1:], from+int64(i)+1
		}
	}
	whole := bytes.LastIndexByte(data, '\n') + 1 // (past it, a line being written)
	return Parse(data[:whole]), from + int64(whole), appended, nil
}

type block struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"is_error"`
}

type line struct {
	Type             string    `json:"type"`
	IsMeta           bool      `json:"isMeta"`
	IsSidechain      bool      `json:"isSidechain"`
	IsCompactSummary bool      `json:"isCompactSummary"`
	Timestamp        time.Time `json:"timestamp"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// A request that failed, to be tried again (see Retry)
	Subtype string `json:"subtype"`
	Error   struct {
		Formatted string `json:"formatted"`
		Message   string `json:"message"`
	} `json:"error"`
	RetryInMs    float64 `json:"retryInMs"`
	RetryAttempt int     `json:"retryAttempt"`
	MaxRetries   int     `json:"maxRetries"`
	// A prompt sent while it was at work, taken in mid-turn (no user
	// message of its own: see Parse)
	Attachment struct {
		Type        string          `json:"type"`
		Prompt      json.RawMessage `json:"prompt"`
		CommandMode string          `json:"commandMode"`
	} `json:"attachment"`
}

// Parse: the entries in a transcript's lines (those it can't read, or
// about nothing to show, skipped: thinking, hooks' output, subagents')
func Parse(data []byte) []Entry {
	var out []Entry
	for _, raw := range bytes.Split(data, []byte("\n")) {
		var l line
		if len(raw) == 0 || json.Unmarshal(raw, &l) != nil || l.IsMeta || l.IsSidechain {
			continue
		}
		if a := l.Attachment; l.Type == "attachment" && a.Type == "queued_command" && a.CommandMode == "prompt" {
			if p, ok := queued(a.Prompt); ok {
				out = append(out, Entry{Kind: Prompt, Text: p, At: l.Timestamp})
			}
			continue
		}
		if l.Type == "system" && l.Subtype == "api_error" && l.RetryAttempt > 0 {
			why := strings.TrimSpace(l.Error.Formatted)
			if why == "" {
				why = strings.TrimSpace(l.Error.Message)
			}
			out = append(out, Entry{Kind: Retry, Name: fmt.Sprintf("%d of %d", l.RetryAttempt, l.MaxRetries), Text: why,
				At: l.Timestamp.Add(time.Duration(l.RetryInMs) * time.Millisecond)})
			continue
		}
		if l.Type != "user" && l.Type != "assistant" {
			continue
		}
		if l.IsCompactSummary {
			out = append(out, Entry{Kind: Compacted})
			continue
		}
		var s string
		if json.Unmarshal(l.Message.Content, &s) == nil {
			if p, ok := prompt(s); ok {
				out = append(out, Entry{Kind: Prompt, Text: p, At: l.Timestamp})
			}
			if o := printed(s); o != "" {
				out = append(out, Entry{Kind: Output, Text: o})
			}
			continue
		}
		var blocks []block
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch {
			case b.Type == "text" && l.Type == "user" && strings.HasPrefix(b.Text, interrupted):
				out = append(out, Entry{Kind: Interrupted})
			case b.Type == "text" && l.Type == "user":
				if p, ok := prompt(b.Text); ok {
					out = append(out, Entry{Kind: Prompt, Text: p, At: l.Timestamp})
				}
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				out = append(out, Entry{Kind: Text, Text: strings.TrimSpace(b.Text)})
			case b.Type == "tool_use":
				out = append(out, Entry{Kind: Tool, Name: b.Name, Text: summary(b.Input), Input: string(b.Input)})
			case b.Type == "tool_result":
				text := resultText(b.Content)
				out = append(out, Entry{Kind: Result, Text: text, Lines: strings.Count(text, "\n") + 1, Error: b.IsError})
			}
		}
	}
	for i := range out { // (what it quotes, reads: others' text, maybe)
		out[i].Name, out[i].Text = clean.String(out[i].Name), clean.String(out[i].Text)
	}
	return out
}

// prompt: what I typed, out of a user message; slash commands by their
// name, shell ones (!) by theirs; a paste out of its tags; what the
// harness adds (reminders, notifications, commands' output) skipped. One
// of mine opening with < (<esc>, some markup): a prompt still
func prompt(s string) (string, bool) {
	s = strings.TrimSpace(pasted.ReplaceAllString(s, ""))
	if name, ok := between(s, "<command-name>", "</command-name>"); ok {
		args, _ := between(s, "<command-args>", "</command-args>")
		return strings.TrimSpace(name + " " + args), true
	}
	if cmd, ok := between(s, "<bash-input>", "</bash-input>"); ok && strings.HasPrefix(s, "<bash-input>") {
		return "! " + cmd, true
	}
	if s == "" || strings.HasPrefix(s, interrupted) || slices.ContainsFunc(harness, func(t string) bool { return strings.HasPrefix(s, t) }) {
		return "", false
	}
	return s, true
}

// interrupted: how Claude Code tells a turn I stopped, a user message
// alone ("… by user]", "… by user for tool use]")
const interrupted = "[Request interrupted"

// Cancelled: whether the turn of entries' prompt at i ended on an
// interrupt (gone on since, a task of its done, say: no)
func Cancelled(entries []Entry, i int) bool {
	cut := false
	for _, e := range entries[i+1:] {
		switch e.Kind {
		case Prompt:
			return cut
		case Interrupted:
			cut = true
		case Text, Tool:
			cut = false
		}
	}
	return cut
}

// printed: what a command of mine printed, as a user message tells it:
// its output, then its errors ("": none, or nothing)
func printed(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "<bash-") && !strings.HasPrefix(s, "<local-command-std") {
		return ""
	}
	var out []string
	for _, tag := range []string{"bash-stdout", "bash-stderr", "local-command-stdout", "local-command-stderr"} {
		// (to its last closing tag: it may print one itself)
		_, rest, ok := strings.Cut(s, "<"+tag+">")
		if i := strings.LastIndex(rest, "</"+tag+">"); ok && i >= 0 {
			if text := strings.Trim(escapes.ReplaceAllString(rest[:i], ""), "\n"); strings.TrimSpace(text) != "" {
				out = append(out, text)
			}
		}
	}
	return strings.Join(out, "\n")
}

// escapes: a terminal's sequences (colors)
var escapes = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// pasted: a paste's tags, around it in what I typed
var pasted = regexp.MustCompile(`</?pasted_content[^>]*>`)

// harness: how what Claude Code adds to user messages opens
var harness = []string{"<system-reminder", "<task-notification", "<agent-message", "<local-command-", "<command-message",
	"<command-stdout", "<command-stderr", "<bash-stdout", "<bash-stderr", "<user-prompt-submit-hook"}

// queued: a prompt taken in mid-turn: its text (images with it: its
// blocks', joined)
func queued(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return prompt(s)
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return prompt(strings.Join(texts, "\n"))
}

func between(s, open, close string) (string, bool) {
	_, rest, ok := strings.Cut(s, open)
	if !ok {
		return "", false
	}
	in, _, ok := strings.Cut(rest, close)
	return strings.TrimSpace(in), ok
}

// summary: a tool's input, in a line: the field telling the most (the
// command, the file, the pattern…), else the first text one
func summary(input json.RawMessage) string {
	var fields map[string]any
	if json.Unmarshal(input, &fields) != nil {
		return ""
	}
	for _, k := range []string{"command", "file_path", "pattern", "description", "url", "query", "prompt", "skill"} {
		if v, ok := fields[k].(string); ok && v != "" {
			return firstLine(v)
		}
	}
	keys := slices.Sorted(maps.Keys(fields)) // (in a map's order: another each parse)
	for _, k := range keys {
		if s, ok := fields[k].(string); ok && s != "" {
			return firstLine(s)
		}
	}
	return ""
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if l, _, cut := strings.Cut(s, "\n"); cut {
		return l + " …"
	}
	return s
}

// resultText: a tool result's content, a string or text blocks
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// FailingRuns: how many tool results in a row, all failing, tell an agent
// failing over and over (see Failing)
const FailingRuns = 3

// failingTail: how much of a transcript's end Failing reads (its last tool
// results: a running agent's, each board load)
const failingTail = 256 << 10

// Failing: whether the agent's last FailingRuns tool results, in its
// current turn (since my last prompt), all failed, by its transcript at
// path's end (unreadable: no)
func Failing(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	from := max(st.Size()-failingTail, 0)
	data, err := io.ReadAll(io.NewSectionReader(f, from, st.Size()-from))
	if err != nil {
		return false
	}
	if from > 0 { // mid-line: from the next one
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	entries := Parse(data[:bytes.LastIndexByte(data, '\n')+1])
	failed := 0
	for i := len(entries) - 1; i >= 0 && failed < FailingRuns; i-- {
		switch e := entries[i]; e.Kind {
		case Prompt:
			return false
		case Result:
			if !e.Error {
				return false
			}
			failed++
		}
	}
	return failed == FailingRuns
}

// Retrying: entries without their Retry ones; the last of those, nothing
// come after it (else nil: whatever failed got through)
func Retrying(entries []Entry) ([]Entry, *Entry) {
	var last *Entry
	if n := len(entries); n > 0 && entries[n-1].Kind == Retry {
		e := entries[n-1]
		last = &e
	}
	return slices.DeleteFunc(entries, func(e Entry) bool { return e.Kind == Retry }), last
}
