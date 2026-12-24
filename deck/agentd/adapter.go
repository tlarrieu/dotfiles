package agentd

import (
	"encoding/json"
	"fmt"

	"deck/agentd/wire"
	"deck/agents"
	"deck/source"
)

// The wire's, as said here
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

	// controlled: what an adapter tells its agent alone: its harness's
	// answer to a set, a title, by its id (ToolID); what it can be told
	// (Options). used: how much of its context is (Tokens); compacted: less
	// is now, how much isn't told; limited: how much of the account's
	// usage limits is used (Limits)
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

// adapter: a harness's side of the daemon: how to launch it, read it and
// tell it things, a line of its stdin or stdout each
type adapter interface {
	// program: what it's launched with, as command names it
	program() string
	// command: the command line running session (its agent's id, but after a
	// /clear), on what q says: resumed or a new one, its context, its options
	command(session string, q Request) []string
	// resumable: whether session id, of dir, can be (nil), else why not
	resumable(id, dir string) error
	// transcript: session id's, started in dir ("": not known)
	transcript(id, dir string) string
	// hello: what it's told first (nil: nothing)
	hello() []byte
	// read: the events a line of its says (none: nothing deck shows)
	read(line []byte) []Event
	prompt(text string, images []string) ([]byte, error)
	interrupt() []byte
	// answer: decision on what it asked (see wire.Ask)
	answer(ask wire.Ask, decision json.RawMessage) ([]byte, error)
	// set: its model, its mode, its effort (what) now value; title: a title made for
	// its session, about what I asked: each with the id its answer has (a
	// controlled event; nil: it can't)
	set(what, value string) (string, []byte)
	title(about string) (string, []byte)
	// mcp: what (see wire.Request) asked about its MCP server name: as set
	mcp(what, name string) (string, []byte)
	// cost: asked what its session cost: as set
	cost() (string, []byte)
	// note: text told it, no turn for it (nil: it can't)
	note(text string) []byte
	// look: asked what it runs on, as it is (its answer a controlled event;
	// nil: it can't be, it tells it all itself)
	look() []byte
	// measure: asked how much of its context is used, how much it holds
	// (its answer a controlled event; nil: it can't be)
	measure() []byte
	// settled: args, with that model, mode and effort in place of theirs ("": theirs)
	settled(args []string, model, mode, effort string) []string
	// keep: what it knows of its harness's so far, for keeping, the
	// daemon's next program's, to take up from
	keep() json.RawMessage
	keeping(json.RawMessage)
}

// adapterOf: harness h's
func adapterOf(h string) (adapter, error) {
	switch h {
	case "fake":
		return fake{}, nil
	case "claude":
		return &claude{}, nil
	}
	return nil, fmt.Errorf("deck can't drive the %s harness", h)
}

// fake: the fake harness's (see fakeStream in deck/agents)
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

func (fake) title(string) (string, []byte) { return "", nil }

func (fake) mcp(what, name string) (string, []byte) {
	return "mcp", jsonLine(agents.FakeIn{Type: "mcp", ID: what, Text: name})
}

func (fake) cost() (string, []byte) { return "cost", jsonLine(agents.FakeIn{Type: "cost"}) }

func (fake) note(text string) []byte { return jsonLine(agents.FakeIn{Type: "note", Text: text}) }

func (fake) settled(args []string, _, _, _ string) []string { return args }

func (fake) look() []byte { return nil }

func (fake) measure() []byte { return nil }

func (fake) keep() json.RawMessage { return nil }

func (fake) keeping(json.RawMessage) {}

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
	case "answered": // (interrupted)
		return []Event{{Kind: Answered, Ask: &wire.Ask{ID: o.ID}}}
	case "set": // (nope: refused, as a model it doesn't know)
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
	case "mcp": // (one server, plum; login: its page)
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
