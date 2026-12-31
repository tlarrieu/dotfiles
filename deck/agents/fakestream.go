package agents

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// FakeIn, FakeOut: what fakeStream reads and says, a JSON line each
type FakeIn struct {
	Type     string          `json:"type"` // prompt (Text), interrupt, answer (ID, Decision), set, mcp (ID: what, Text), cost, job (ID), note (Text)
	Text     string          `json:"text,omitempty"`
	ID       string          `json:"id,omitempty"`
	Decision json.RawMessage `json:"decision,omitempty"`
}
type FakeOut struct {
	Type        string          `json:"type"` // init (Session, Transcript), turn, delta, said (Text), asked (ID, Tool, Input), answered (ID), over (Interrupted)
	Session     string          `json:"session,omitempty"`
	Transcript  string          `json:"transcript,omitempty"`
	Text        string          `json:"text,omitempty"`
	Interrupted bool            `json:"interrupted,omitempty"`
	ID          string          `json:"id,omitempty"`
	Tool        string          `json:"tool,omitempty"`
	Input       json.RawMessage `json:"input,omitempty"`
}

// fakeStream: deck agent fake --stream --session <id>, without a terminal,
// run by the daemon: JSON lines in and out. Each prompt is echoed a word at
// a time, over $FAKE_AGENT_DELAY seconds (default 1). "!…" asks to run it
// first; "/crash" exits at once, as a harness failing; in's end ends the
// session
func fakeStream(args []string, in io.Reader, out, errs io.Writer) int {
	if len(args) != 2 || args[0] != "--session" || args[1] == "" {
		fmt.Fprintln(errs, "usage: deck agent fake --stream --session <id>")
		return 2
	}
	transcript, err := fakeTranscript(args[1])
	if err != nil {
		fmt.Fprintln(errs, "fake-agent:", err)
		return 1
	}
	var saying sync.Mutex
	say := func(o FakeOut) { saying.Lock(); defer saying.Unlock(); _ = json.NewEncoder(out).Encode(o) }
	say(FakeOut{Type: "init", Session: args[1], Transcript: transcript})

	heard := make(chan FakeIn)
	said := make(chan string, 16) // notes told, for its next answer
	go func() {
		defer close(heard)
		lines := bufio.NewScanner(in)
		lines.Buffer(nil, 16<<20)
		for lines.Scan() {
			var i FakeIn
			if json.Unmarshal(lines.Bytes(), &i) != nil {
				continue
			}
			switch i.Type {
			case "set", "mcp", "cost", "job":
				say(FakeOut{Type: i.Type, ID: i.ID, Text: i.Text})
			case "note":
				said <- i.Text
			default:
				heard <- i
			}
		}
	}()
	delay, err := time.ParseDuration(cmp.Or(os.Getenv("FAKE_AGENT_DELAY"), "1") + "s")
	if err != nil {
		delay = time.Second
	}
	var queue []string
	titled, asks := false, 0
	for {
		for len(queue) == 0 {
			i, ok := <-heard
			if !ok {
				return 0
			}
			if i.Type == "prompt" {
				queue = append(queue, i.Text)
			}
		}
		prompt := queue[0]
		queue = queue[1:]
		first, _, _ := strings.Cut(prompt, "\n")
		if first == "/crash" {
			fmt.Fprintln(errs, "fake-agent: crashed, as asked")
			return 3
		}
		say(FakeOut{Type: "turn"})
		fakeRecord(transcript, "prompt", prompt)
		if !titled {
			fakeRecord(transcript, "title", cut(first, 60))
			titled = true
		}
		answer, interrupted := "Did: "+first, false
		if tool, ok := strings.CutPrefix(first, "!"); ok {
			asks++
			id := fmt.Sprintf("ask-%d", asks)
			input, _ := json.Marshal(map[string]string{"command": tool})
			say(FakeOut{Type: "asked", ID: id, Tool: "Bash", Input: input})
			for answer = ""; answer == "" && !interrupted; {
				switch i, ok := <-heard; {
				case !ok:
					return 0
				case i.Type == "prompt":
					queue = append(queue, i.Text)
				case i.Type == "interrupt":
					say(FakeOut{Type: "answered", ID: id})
					interrupted = true
				case i.Type == "answer" && i.ID == id:
					answer = "Told: " + string(i.Decision)
				}
			}
		}
		for len(said) > 0 {
			answer += " " + <-said
		}
		words := strings.SplitAfter(answer, " ")
		for n := 0; n < len(words) && !interrupted; {
			select {
			case <-time.After(delay / time.Duration(len(words))):
				say(FakeOut{Type: "delta", Text: words[n]})
				n++
			case i, ok := <-heard:
				switch {
				case !ok:
					return 0
				case i.Type == "prompt":
					queue = append(queue, i.Text)
				case i.Type == "interrupt":
					interrupted = true
				}
			}
		}
		if !interrupted {
			fakeRecord(transcript, "said", answer)
			say(FakeOut{Type: "said", Text: answer})
		}
		say(FakeOut{Type: "over", Interrupted: interrupted})
	}
}

// fakeCheck: finds a problem, titled by the question in rules; FAKE_CHECK:
// none: none, fail: fails
func fakeCheck(rules string, in io.Reader, out, errs io.Writer) int {
	prompt, _ := io.ReadAll(in)
	delay, _ := time.ParseDuration(cmp.Or(os.Getenv("FAKE_AGENT_DELAY"), "1") + "s")
	time.Sleep(delay)
	_, question, _ := strings.Cut(rules, "Your question: ")
	question, _, _ = strings.Cut(question, "\n")
	if question == "" { // which are the same: all
		_, _ = io.WriteString(out, `{"same":[[0,1,2]]}`)
		return 0
	}
	problems := []map[string]any{{"title": question, "file": "a.rb", "line": 1, "steps": []string{cut(string(prompt), 60)},
		"expected": "Better", "sure": true, "older": false}}
	switch os.Getenv("FAKE_CHECK") {
	case "none":
		problems = nil
	case "fail":
		fmt.Fprintln(errs, "failed, as asked")
		return 3
	}
	_ = json.NewEncoder(out).Encode(map[string]any{"problems": problems, "unchecked": []string{}, "right": 1})
	return 0
}
