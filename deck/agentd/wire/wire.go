// Package wire: deck's and the daemon's messages, JSON lines on its socket
package wire

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"deck/source"
)

func Socket() string { return filepath.Join(source.RuntimeHome(), "deck", "agentd.sock") }

// Info: ID is the state file's name; the session may change under it
// (Claude's /clear)
type Info struct {
	ID         string            `json:"id"`
	Harness    string            `json:"harness"`
	Dir        string            `json:"dir"`
	State      string            `json:"state"`
	Session    string            `json:"session"`
	Transcript string            `json:"transcript,omitempty"`
	Started    int64             `json:"started"`
	Model      string            `json:"model,omitempty"` // "": not told yet
	Names      map[string]string `json:"names,omitempty"`
	Mode       string            `json:"mode,omitempty"`
	Effort     string            `json:"effort,omitempty"` // NoEffort: its model has no such thing
	// its context: how much is used, how much it holds; 0: not told
	Tokens int `json:"tokens,omitempty"`
	Window int `json:"window,omitempty"`
	// its session's cost so far, in dollars, as its harness reckons it; 0:
	// nothing, or not told
	Cost float64 `json:"cost,omitempty"`
	// the account's usage limits, as its harness last told them; nil: not
	// told. The same for all agents, the latest the truest
	Limits *Limits `json:"limits,omitempty"`
	// Version: the one it runs; Installed: the one a restart would have it
	// on; "": not told, or the same
	Version   string `json:"version,omitempty"`
	Installed string `json:"installed,omitempty"`
}

// Limits: its session's (five hours) and its week's; when told, unix seconds
type Limits struct {
	Session Limit `json:"session"`
	Week    Limit `json:"week"`
	At      int64 `json:"at"`
}

// Limit: used, 0 to 1; afresh at, unix seconds (0: not told)
type Limit struct {
	Used   float64 `json:"used"`
	Resets int64   `json:"resets,omitempty"`
}

const NoEffort = "none"

var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// EffortsOf: model as an agent on it tells it, or as picked; all, if not
// told
func (o Options) EffortsOf(model string) []string {
	told := false
	for _, m := range o.Models {
		if model != "" && (m.Value == model || m.Is == model) && len(m.Efforts) > 0 {
			return m.Efforts
		}
		told = told || len(m.Efforts) > 0
	}
	if told && slices.ContainsFunc(o.Models, func(m Choice) bool { return model != "" && (m.Value == model || m.Is == model) }) {
		return nil
	}
	return Efforts
}

// Names: by id. The default's is "Default", whichever it is
func (o Options) Names() map[string]string {
	names := map[string]string{}
	for _, m := range o.Models {
		if m.Name == "" || m.Value == "default" {
			continue
		}
		for _, id := range []string{m.Is, m.Value} {
			if id != "" && names[id] == "" {
				names[id] = m.Name
			}
		}
	}
	return names
}

type Options struct {
	Models   []Choice `json:"models,omitempty"`
	Commands []Choice `json:"commands,omitempty"`
}

type Choice struct {
	Value string `json:"value"`
	Name  string `json:"name,omitempty"`
	About string `json:"about,omitempty"`
	Hint  string `json:"hint,omitempty"` // a command's: what it takes ("[pr-number]")
	Is    string `json:"is,omitempty"`
	// a command's other names: sent by one, its transcript has it by Value
	Aliases []string `json:"aliases,omitempty"`
	// a model's: the efforts it takes; none: it has no such thing
	Efforts []string `json:"efforts,omitempty"`
}

type Event struct {
	Kind string `json:"kind"`
	// init: its session and transcript, as of now: they may change
	Session    string `json:"session,omitempty"`
	Transcript string `json:"transcript,omitempty"`
	// prompt: what it was told; delta: a piece of a message; message: one
	// whole, in place of its deltas; result: what a tool said; over, ended:
	// why, if it failed
	Text string `json:"text,omitempty"`
	// tool: one it calls, on Input, by its call's id; result: that call's
	Tool   string          `json:"tool,omitempty"`
	ToolID string          `json:"toolId,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	// delta, message, tool, result: a subagent's, the tool call running it
	Parent string `json:"parent,omitempty"`
	// asked: what it asks of me; answered: its id alone, when answered or
	// taken back
	Ask         *Ask `json:"ask,omitempty"`
	Failed      bool `json:"failed,omitempty"`
	Interrupted bool `json:"interrupted,omitempty"`
	// state: running, attention (it asks something), done, idle
	State string `json:"state,omitempty"`
	// init, set: those it runs on now
	Model  string `json:"model,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Effort string `json:"effort,omitempty"`
	Tokens int    `json:"tokens,omitempty"`
	Window int    `json:"window,omitempty"`
	// not sent: the adapter's, to its agent alone: what it can be told
	Options *Options `json:"-"`
	Servers []Server `json:"-"`
	URL     string   `json:"-"`
	Cost    float64  `json:"-"`
	Spent   *Spent   `json:"-"`
	Limits  *Limits  `json:"-"`
}

// Spent: the session's cost, subagents included, in dollars, by model. Times
// in milliseconds: its requests' (more than went by, several at once), and
// the time that went by.
type Spent struct {
	Cost           float64      `json:"cost"`
	Requests, Wall int64        `json:",omitempty"`
	Added, Removed int          `json:",omitempty"`
	Models         []ModelSpent `json:"models,omitempty"`
}

type ModelSpent struct {
	Model           string  `json:"model"`
	Cost            float64 `json:"cost"`
	In, Out, Cached int64   `json:",omitempty"`
}

// Server: an MCP server, its status as Claude names it (connected,
// needs-auth, failed, disabled, pending); how it's reached (stdio, http,
// sse)
type Server struct {
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Error     string   `json:"error,omitempty"`
	Transport string   `json:"transport,omitempty"`
	Scope     string   `json:"scope,omitempty"`
	Tools     []string `json:"tools,omitempty"`
}

const (
	Init     = "init"
	Turn     = "turn" // a turn begins (a prompt's, or one it starts itself)
	Delta    = "delta"
	Message  = "message"
	Tool     = "tool"
	Result   = "result"
	Asked    = "asked" // a permission, a question, a plan: it waits
	Answered = "answered"
	Over     = "over"
	Prompt   = "prompt"
	State    = "state"
	Ended    = "ended"
	Set      = "set"
)

// Request: what a client asks the daemon, a JSON line. Do:
//   - spawn: an agent in Dir (a full path), on Prompt ("": idle), of Harness
//     ("": the default), with Env ("": the daemon's), Own added, Resume ("": a
//     new one): it in Agents. Context: its system prompt; Args: options of its
//     command line; Row: the row it's for (<owner/repo>#<number>, say), its as
//     long as nothing it works on tells another
//   - list: the agents, in Agents
//   - watch: Agent's events from now on (Reply.Event), and Turn, its turn so
//     far. A terminal watching (Term) sees its turn end on screen: idle at
//     once, no notification
//   - prompt: Prompt told Agent, with Images (files); interrupt: its turn
//     stopped; stop: it ended, answered once gone
//   - answer: Agent's Ask, by its id (Asked), given Decision (Claude's
//     permission decision)
//   - set: Agent's What (model, mode, effort) now Value; options: what it can
//     be told, in Options
//   - mcp: Agent's MCP servers, in Servers (What: status), or what to do with
//     the one named Value: reconnect, enable, disable, logout, login (URL: the
//     page to sign in on)
//   - cost: what Agent's session cost, in Spent
//   - shell: Prompt, a shell command of mine, run where Agent is; told with
//     what it printed, no turn for it
//   - adopt: Agent, one a terminal of mine runs, stopped there, its session
//     resumed here: it in Agents
//   - restart: Agent's process ended, its session resumed by a new one, on its
//     harness as installed now; refused at work, or with something running
//     behind it
//   - check: Dir's code checked (deck/check), against what forked off the
//     branch Value ("": the default one), its purpose Prompt; What: again:
//     though it was. Its report's file in Check, written as it goes; "":
//     nothing to check
//   - check-stop: Dir's
//   - upgrade: the daemon's program run anew, its agents handed over as they
//     are, at work or not
type Request struct {
	ID       int64           `json:"id"`
	Do       string          `json:"do"`
	Agent    string          `json:"agent,omitempty"`
	Harness  string          `json:"harness,omitempty"`
	Dir      string          `json:"dir,omitempty"`
	Prompt   string          `json:"prompt,omitempty"`
	Env      []string        `json:"env,omitempty"`
	Own      []string        `json:"own,omitempty"`
	Context  string          `json:"context,omitempty"`
	Args     []string        `json:"args,omitempty"`
	Row      string          `json:"row,omitempty"`
	Resume   string          `json:"resume,omitempty"`
	Images   []string        `json:"images,omitempty"`
	What     string          `json:"what,omitempty"`
	Value    string          `json:"value,omitempty"`
	Term     *Term           `json:"term,omitempty"`
	Asked    string          `json:"asked,omitempty"`
	Decision json.RawMessage `json:"decision,omitempty"`
}

// Ask: what an agent asks of me: to use Tool on Input (a question or a plan
// too). Rules: Claude's permission updates, to stop it asking again
type Ask struct {
	ID    string          `json:"id"`
	Tool  string          `json:"tool,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	Rules json.RawMessage `json:"rules,omitempty"`
}

// Term: a terminal: its X window, its kitty's socket and window; "-": none
type Term struct {
	Window string `json:"window"`
	Socket string `json:"socket"`
	ID     string `json:"id"`
}

// Reply: a request's answer (Re, OK or Error), or an event of a watched
// agent (Agent, Event)
type Reply struct {
	Re     int64   `json:"re,omitempty"`
	OK     bool    `json:"ok,omitempty"`
	Error  string  `json:"error,omitempty"`
	Agents []Info  `json:"agents,omitempty"`
	Turn   []Event `json:"turn,omitempty"`
	Agent  string  `json:"agent,omitempty"`
	Event  *Event  `json:"event,omitempty"`

	Options *Options `json:"options,omitempty"`
	Servers []Server `json:"servers,omitempty"`
	URL     string   `json:"url,omitempty"`
	Spent   *Spent   `json:"spent,omitempty"`
	Check   string   `json:"check,omitempty"`
}

// Client: a connection to the daemon, one goroutine's
type Client struct {
	c    net.Conn
	r    *bufio.Reader
	last int64
}

func Dial() (*Client, error) {
	c, err := net.Dial("unix", Socket())
	if err != nil {
		return nil, err
	}
	return &Client{c: c, r: bufio.NewReaderSize(c, 1<<16)}, nil
}

// DialStarted: the daemon, started by systemd if it doesn't run
func DialStarted() (*Client, error) {
	if c, err := Dial(); err == nil {
		return c, nil
	}
	if out, err := exec.Command("systemctl", "--user", "start", "deck-agentd").CombinedOutput(); err != nil {
		return nil, errors.New("the daemon doesn't run, and couldn't be started: " + string(out))
	}
	var err error
	for range 60 { // started, not listening yet
		var c *Client
		if c, err = Dial(); err == nil {
			return c, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, errors.New("the daemon started, but doesn't answer: " + err.Error())
}

func (c *Client) Close() { c.c.Close() }

func (c *Client) Next() (Reply, error) {
	var r Reply
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(line, &r)
}

// Ask: q's answer. On a watching connection, events come in between and are
// dropped here; Next reads them
func (c *Client) Ask(q Request) (Reply, error) {
	c.last++
	q.ID = c.last
	if _, err := c.c.Write(Line(q)); err != nil {
		return Reply{}, err
	}
	for {
		r, err := c.Next()
		if err != nil {
			return r, err
		}
		if r.Re == q.ID {
			if r.Error != "" {
				return r, errors.New(r.Error)
			}
			return r, nil
		}
	}
}

func Line(v any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

// Restarting: answered while the daemon hands its agents over: ask again
const Restarting = "deck's daemon is restarting"

// Do: on a connection of its own; no answer in a while is an error
func Do(q Request) error {
	_, err := Answer(q)
	return err
}

func Answer(q Request) (Reply, error) {
	return throughRestart(func() (Reply, error) { return do(q) })
}

func Spawn(q Request) (Reply, error) {
	return throughRestart(func() (Reply, error) {
		c, err := DialStarted()
		if err != nil {
			return Reply{}, err
		}
		defer c.Close()
		return c.Ask(q)
	})
}

// throughRestart: the daemon restarting takes a moment: asked again
func throughRestart(ask func() (Reply, error)) (r Reply, err error) {
	for range 20 {
		if r, err = ask(); err == nil || err.Error() != Restarting {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return r, err
}

// MCPWait: connecting to an MCP server takes up to 30 seconds, Claude's own
// limit
const MCPWait = 40 * time.Second

func do(q Request) (Reply, error) {
	c, err := Dial()
	if err != nil {
		return Reply{}, errors.New("deck's daemon doesn't run (deck help agentd)")
	}
	defer c.Close()
	wait := 15 * time.Second
	if q.Do == "mcp" {
		wait += MCPWait
	}
	_ = c.c.SetDeadline(time.Now().Add(wait))
	r, err := c.Ask(q)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return r, errors.New("deck's daemon doesn't answer")
	}
	return r, err
}
