// Package transcript reads an agent's session from its transcript (Claude
// Code's JSON lines): its prompts, answers, the tools it ran and what they
// returned.
package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"deck/clean"
)

type Kind int

const (
	Prompt Kind = iota
	Text
	Tool        // a tool it ran: Name, and Text, a summary of its input
	Result      // what that returned (its first lines)
	Output      // what a command of mine printed (!…, /usage)
	Compacted   // the context got summarized there
	Retry       // its request failed, tried again: why; Name: which try ("7 of 10"), At: when it's due
	Interrupted // I stopped it there
	Usage       // an answer's Tokens, by its id (Name): on each of its lines
	Woken       // what it ran in the background ended: it goes on, by itself if its turn was over
)

type Entry struct {
	Kind   Kind
	Name   string
	Text   string
	Lines  int
	Error  bool
	Input  string    // a tool's, as it's called
	At     time.Time // a prompt's: when Claude Code took it; what came of it: when it did (zero: not said)
	Tokens int       // past Spending: what its turn took, up to it
	Woken  time.Time // past Spending: when it was, just before it
}

// how much of a transcript's end Read reads (they grow to many MB)
const Tail = 2 << 20

// Read: the entries of the transcript at path past after, where the last Read
// ended (appended true). After 0, or past a shorter file (rewritten), the
// entries in its last Tail bytes. The end returned is the last whole line's:
// one still being written is read whole next time. A running agent's grows a
// line or two a poll, so this reads only what's new.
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
	whole := bytes.LastIndexByte(data, '\n') + 1 // past it, a line being written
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
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
		Usage   struct {
			Output int `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
	Subtype string `json:"subtype"`
	Error   struct {
		Formatted string `json:"formatted"`
		Message   string `json:"message"`
	} `json:"error"`
	RetryInMs    float64 `json:"retryInMs"`
	RetryAttempt int     `json:"retryAttempt"`
	MaxRetries   int     `json:"maxRetries"`
	// a prompt taken in mid-turn, with no user message of its own
	Attachment struct {
		Type        string          `json:"type"`
		Prompt      json.RawMessage `json:"prompt"`
		CommandMode string          `json:"commandMode"`
	} `json:"attachment"`
}

// Parse: the entries in a transcript's lines; thinking, hooks' output and
// subagents' lines skipped.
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
			if strings.HasPrefix(strings.TrimSpace(s), "<task-notification") {
				out = append(out, Entry{Kind: Woken, At: l.Timestamp})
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
		if n := l.Message.Usage.Output; n > 0 {
			out = append(out, Entry{Kind: Usage, Name: l.Message.ID, Tokens: n})
		}
		for _, b := range blocks {
			switch {
			case b.Type == "text" && l.Type == "user" && strings.HasPrefix(b.Text, interrupted):
				out = append(out, Entry{Kind: Interrupted, At: l.Timestamp})
			case b.Type == "text" && l.Type == "user":
				if p, ok := prompt(b.Text); ok {
					out = append(out, Entry{Kind: Prompt, Text: p, At: l.Timestamp})
				}
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				out = append(out, Entry{Kind: Text, Text: strings.TrimSpace(b.Text), At: l.Timestamp})
			case b.Type == "tool_use":
				out = append(out, Entry{Kind: Tool, Name: b.Name, Text: summary(b.Input), Input: string(b.Input), At: l.Timestamp})
			case b.Type == "tool_result":
				text := resultText(b.Content)
				out = append(out, Entry{Kind: Result, Text: text, Lines: strings.Count(text, "\n") + 1, Error: b.IsError, At: l.Timestamp})
			}
		}
	}
	for i := range out { // what it quotes, reads: others' text, maybe
		out[i].Name, out[i].Text = clean.String(out[i].Name), clean.String(out[i].Text)
	}
	return out
}

// prompt: what I typed, out of a user message. One opening with < (<esc>,
// some markup) is still mine: only the harness's own tags are skipped.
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

// Cancelled: whether the turn of the prompt at i ended on an interrupt
// (any text or tool after it: no)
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

// printed: what a command of mine printed: its output, then its errors
// ("": none).
func printed(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "<bash-") && !strings.HasPrefix(s, "<local-command-std") {
		return ""
	}
	var out []string
	for _, tag := range []string{"bash-stdout", "bash-stderr", "local-command-stdout", "local-command-stderr"} {
		// To its last closing tag: it may print one itself.
		_, rest, ok := strings.Cut(s, "<"+tag+">")
		if i := strings.LastIndex(rest, "</"+tag+">"); ok && i >= 0 {
			if text := strings.Trim(escapes.ReplaceAllString(rest[:i], ""), "\n"); strings.TrimSpace(text) != "" {
				out = append(out, text)
			}
		}
	}
	return strings.Join(out, "\n")
}

var escapes = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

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

// summary: a tool's input in a line: its most telling field, else the first
// text one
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
	keys := slices.Sorted(maps.Keys(fields)) // in a map's order: another each parse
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
// failing over and over
const FailingRuns = 3

// failingTail: how much of a transcript's end Failing reads (its last tool
// results: a running agent's, each board load)
const failingTail = 256 << 10

// Failing: whether the last FailingRuns tool results of the current turn
// (since my last prompt) all failed. Unreadable: no.
func Failing(path string) bool {
	entries, _, _, err := read(path, 0, failingTail)
	if err != nil {
		return false
	}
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

// LastWritten: when the transcript at path was last added to, or one of its
// subagents' (its own says nothing while they work). Zero: unreadable.
func LastWritten(path string) time.Time {
	files, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-*.jsonl"))
	var last time.Time
	for _, f := range append(files, path) {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(last) {
			last = st.ModTime()
		}
	}
	return last
}

// Retrying: entries without their Retry ones; the last of those, if nothing
// came after it. Else nil: whatever failed got through.
func Retrying(entries []Entry) ([]Entry, *Entry) {
	var last *Entry
	if n := len(entries); n > 0 && entries[n-1].Kind == Retry {
		e := entries[n-1]
		last = &e
	}
	return slices.DeleteFunc(entries, func(e Entry) bool { return e.Kind == Retry }), last
}

// Spent: the tokens a turn's answers took so far, its subagents' aside
type Spent struct {
	Tokens int
	id     string // the last answer counted, and for how many
	last   int
	woken  time.Time // nothing came of it yet
}

// Spending: entries without their Usage and Woken ones, counted on from so
// far; each prompt starts anew
func Spending(entries []Entry, sofar Spent) ([]Entry, Spent) {
	for i, e := range entries {
		switch e.Kind {
		case Prompt:
			sofar.Tokens, sofar.woken = 0, time.Time{}
		default:
			entries[i].Tokens, entries[i].Woken = sofar.Tokens, sofar.woken
			sofar.woken = time.Time{}
		case Woken:
			if sofar.woken.IsZero() {
				sofar.woken = e.At
			}
		case Usage:
			if e.Name == sofar.id {
				sofar.Tokens += e.Tokens - sofar.last
			} else {
				sofar.Tokens += e.Tokens
			}
			sofar.id, sofar.last = e.Name, e.Tokens
		}
	}
	return slices.DeleteFunc(entries, func(e Entry) bool { return e.Kind == Usage || e.Kind == Woken }), sofar
}
