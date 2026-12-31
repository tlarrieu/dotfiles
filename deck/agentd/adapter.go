package agentd

import (
	"encoding/json"
	"errors"
	"fmt"

	"deck/agentd/wire"
	"deck/agents"
	"deck/source"
)

type (
	Event   = wire.Event
	Info    = wire.Info
	Request = wire.Request
	Reply   = wire.Reply
)

const (
	Init     = wire.Init
	Turn     = wire.Turn
	Delta    = wire.Delta
	Message  = wire.Message
	Tool     = wire.Tool
	Result   = wire.Result
	Over     = wire.Over
	Prompt   = wire.Prompt
	State    = wire.State
	Ended    = wire.Ended
	Asked    = wire.Asked
	Answered = wire.Answered

	// controlled: an answer to a set or a title, by its id (ToolID), or what
	// it can be told (Options). used: Tokens. compacted: how much isn't
	// told. limited: Limits
	controlled = "controlled"
	limited    = "limited"
	used       = "used"
	compacted  = "compacted"
)

var (
	Socket   = wire.Socket
	Dial     = wire.Dial
	jsonLine = wire.Line
)

// adapter: a harness's side of the daemon: a line of its stdin or stdout
// each
type adapter interface {
	program() string
	// command: session is the agent's id, but after a /clear, a new one
	command(session string, q Request) []string
	// resumable: nil: it can be, else the reason
	resumable(id, dir string) error
	// transcript: "": dir not known
	transcript(id, dir string) string
	// hello: nil: nothing told first
	hello() []byte
	// read: none: nothing deck shows
	read(line []byte) []Event
	prompt(text string, images []string) ([]byte, error)
	interrupt() []byte
	answer(ask wire.Ask, decision json.RawMessage) ([]byte, error)
	// title: nil: it can't
	title(about string) []byte
	// set: nil: it can't. Each answer is a controlled event, by its id
	set(what, value string) (string, []byte)
	mcp(what, name string) (string, []byte)
	cost() (string, []byte)
	// stopJob: one it runs in the background
	stopJob(id string) (string, []byte)
	// note: no turn for it. nil: it can't
	note(text string) []byte
	// look: nil: it tells it all itself
	look() []byte
	// measure: nil: it can't
	measure() []byte
	// settled: "": theirs
	settled(args []string, model, mode, effort string) []string
	// keep: what the daemon's next program takes up from
	keep() json.RawMessage
	keeping(json.RawMessage)
	// check: a one-off run's command line, its prompt read from stdin: it
	// can only read, asks nothing, leaves no session, and answers as schema
	// has it. allow: commands it may run too, by how they start
	check(rules, schema string, allow []string) ([]string, error)
	// checked: what it printed: its answer, the tokens it wrote, its cost
	checked(out []byte) (answer json.RawMessage, tokens int, cost float64, err error)
}

func adapterOf(h string) (adapter, error) {
	switch h {
	case "fake":
		return fake{}, nil
	case "claude":
		return &claude{}, nil
	}
	return nil, fmt.Errorf("deck can't drive the %s harness", h)
}

type fake struct{}

func (fake) program() string { return source.Bin() }

func (f fake) command(session string, _ Request) []string {
	return []string{f.program(), "agent", "fake", "--stream", "--session", session}
}

func (fake) resumable(string, string) error { return nil }

func (fake) transcript(string, string) string { return "" }

func (fake) hello() []byte { return nil }

func (fake) set(what, value string) (string, []byte) {
	return "set", jsonLine(agents.FakeIn{Type: "set", ID: what, Text: value})
}

func (fake) title(string) []byte { return nil }

func (fake) mcp(what, name string) (string, []byte) {
	return "mcp", jsonLine(agents.FakeIn{Type: "mcp", ID: what, Text: name})
}

func (fake) cost() (string, []byte) { return "cost", jsonLine(agents.FakeIn{Type: "cost"}) }

func (fake) stopJob(id string) (string, []byte) {
	return "job", jsonLine(agents.FakeIn{Type: "job", ID: id})
}

func (fake) note(text string) []byte { return jsonLine(agents.FakeIn{Type: "note", Text: text}) }

func (fake) settled(args []string, _, _, _ string) []string { return args }

func (fake) look() []byte { return nil }

func (fake) measure() []byte { return nil }

func (fake) keep() json.RawMessage { return nil }

func (fake) keeping(json.RawMessage) {}

func (f fake) check(rules, _ string, _ []string) ([]string, error) {
	return []string{f.program(), "agent", "fake", "--check", rules}, nil
}

func (fake) checked(out []byte) (json.RawMessage, int, float64, error) {
	if !json.Valid(out) {
		return nil, 0, 0, errors.New("the fake harness failed")
	}
	return out, 1000, 0.1, nil
}

func (fake) read(line []byte) []Event {
	var o agents.FakeOut
	if json.Unmarshal(line, &o) != nil {
		return nil
	}
	switch o.Type {
	case "init":
		return []Event{{Kind: Init, Session: o.Session, Transcript: o.Transcript}}
	case "turn":
		return []Event{{Kind: Turn}}
	case "delta":
		return []Event{{Kind: Delta, Text: o.Text}}
	case "said":
		return []Event{{Kind: Message, Text: o.Text}}
	case "asked":
		return []Event{{Kind: Asked, Ask: &wire.Ask{ID: o.ID, Tool: o.Tool, Input: o.Input}}}
	case "answered": // interrupted
		return []Event{{Kind: Answered, Ask: &wire.Ask{ID: o.ID}}}
	case "set": // nope: refused, as a model it doesn't know
		if o.Text == "nope" {
			return []Event{{Kind: controlled, ToolID: "set", Failed: true, Text: "no such " + o.ID}}
		}
		e := Event{Kind: controlled, ToolID: "set"}
		switch o.ID {
		case "model":
			e.Model = o.Text
		case "effort":
			e.Effort = o.Text
		default:
			e.Mode = o.Text
		}
		return []Event{e}
	case "cost":
		return []Event{{Kind: controlled, ToolID: "cost", Spent: &wire.Spent{Cost: 1.5}}}
	case "job": // nope: refused
		return []Event{{Kind: controlled, ToolID: "job", Failed: o.ID == "nope", Text: "no such job"}}
	case "mcp": // one server, plum; login: its page
		e := Event{Kind: controlled, ToolID: "mcp"}
		switch {
		case o.ID == "status":
			e.Servers = []wire.Server{{Name: "plum", Status: "needs-auth"}}
		case o.Text != "plum":
			e.Failed, e.Text = true, "Server not found: "+o.Text
		case o.ID == "login":
			e.URL = "https://plum.example/authorize"
		}
		return []Event{e}
	case "over":
		return []Event{{Kind: Over, Interrupted: o.Interrupted}}
	}
	return nil
}

func (fake) prompt(text string, _ []string) ([]byte, error) {
	return jsonLine(agents.FakeIn{Type: "prompt", Text: text}), nil
}

func (fake) interrupt() []byte { return jsonLine(agents.FakeIn{Type: "interrupt"}) }

func (fake) answer(ask wire.Ask, decision json.RawMessage) ([]byte, error) {
	return jsonLine(agents.FakeIn{Type: "answer", ID: ask.ID, Decision: decision}), nil
}
