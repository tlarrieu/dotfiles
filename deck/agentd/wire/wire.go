// Package wire: what deck and its agents' daemon (deck/agentd) say to each
// other, JSON lines on its socket, and the client's side of it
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

// Socket: where the daemon listens
func Socket() string { return filepath.Join(source.RuntimeHome(), "deck", "agentd.sock") }

// Info: an agent as the daemon tells it. ID is the daemon's own, its state
// file's name: its harness's session may change under it (Claude's /clear)
type Info struct {
	ID         string `json:"id"`
	Harness    string `json:"harness"`
	Dir        string `json:"dir"`
	State      string `json:"state"`
	Session    string `json:"session"`
	Transcript string `json:"transcript,omitempty"`
	Started    int64  `json:"started"`
	Model      string `json:"model,omitempty"` // ("": not told yet)
	// the models its harness knows, by id: their names (see Options.Names)
	Names  map[string]string `json:"names,omitempty"`
	Mode   string            `json:"mode,omitempty"`   // its permission mode, as Claude names them
	Effort string            `json:"effort,omitempty"` // how hard it thinks (NoEffort: its model has no such thing)
	// its context: how much of it is used, how much it holds (0: not told)
	Tokens int `json:"tokens,omitempty"`
	Window int `json:"window,omitempty"`
	// what its session cost so far, in dollars, as its harness reckons it
	// (0: nothing, or not told)
	Cost float64 `json:"cost,omitempty"`
	// the account's usage limits, as its harness last told them (nil: not
	// told): the same for all agents, the latest the truest
	Limits *Limits `json:"limits,omitempty"`
	// its harness's version it runs, and the one installed since, which
	// restarting it would have it on ("": not told; the same)
	Version   string `json:"version,omitempty"`
	Installed string `json:"installed,omitempty"`
}

// Limits: how much of the account's usage limits is used: its session's
// (five hours), its week's; when they were told (unix seconds)
type Limits struct {
	Session Limit `json:"session"`
	Week    Limit `json:"week"`
	At      int64 `json:"at"`
}

// Limit: one of them: how much of it is used (0 to 1), when it starts
// afresh (unix seconds; 0: not told)
type Limit struct {
	Used   float64 `json:"used"`
	Resets int64   `json:"resets,omitempty"`
}

// NoEffort: the effort of an agent whose model takes none
const NoEffort = "none"

// Efforts: the levels Claude's models may take, the lowest first
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// EffortsOf: those model (as an agent on it tells it, or as picked) takes:
// all, not told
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

// Names: its models' names, as their harness tells them, by id (and by what
// picks them). Not the default's: "Default", whichever it is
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

// Options: what an agent can be told: the models it can run on, the
// commands and skills its prompts can start with (/name)
type Options struct {
	Models   []Choice `json:"models,omitempty"`
	Commands []Choice `json:"commands,omitempty"`
}

// Choice: one of them: what to tell, its name, what it is
type Choice struct {
	Value string `json:"value"`
	Name  string `json:"name,omitempty"`
	About string `json:"about,omitempty"`
	Hint  string `json:"hint,omitempty"` // a command's: what it takes ("[pr-number]")
	Is    string `json:"is,omitempty"`   // a model's id, as an agent on it tells it
	// a model's: the efforts it takes (none: it has no such thing)
	Efforts []string `json:"efforts,omitempty"`
}

// Event: what happens in an agent, whatever its harness, as its adapter
// reads it from its stream; deck's told them as they are
type Event struct {
	Kind string `json:"kind"`
	// init: its session and transcript, those of now (they may change)
	Session    string `json:"session,omitempty"`
	Transcript string `json:"transcript,omitempty"`
	// prompt: what it was told; delta: a piece of the message it writes;
	// message: one whole, in place of its deltas; result: what a tool said;
	// over, ended: why, if it failed
	Text string `json:"text,omitempty"`
	// tool: one it calls, on Input, by its call's id; result: that call's
	Tool   string          `json:"tool,omitempty"`
	ToolID string          `json:"toolId,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	// delta, message, tool, result: a subagent's, the tool call running it
	Parent string `json:"parent,omitempty"`
	// asked: what it asks of me; answered: its id alone (answered, or
	// taken back)
	Ask *Ask `json:"ask,omitempty"`
	// result, over: it failed
	Failed bool `json:"failed,omitempty"`
	// over: its turn ended on an interrupt
	Interrupted bool `json:"interrupted,omitempty"`
	// state: running, attention (it asks something), done, idle
	State string `json:"state,omitempty"`
	// init, set: those it runs on now
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// (Info's)
	Effort string `json:"effort,omitempty"`
	Tokens int    `json:"tokens,omitempty"`
	Window int    `json:"window,omitempty"`
	// (the adapter's to its agent alone: what it can be told)
	Options *Options `json:"-"`
	Servers []Server `json:"-"`
	URL     string   `json:"-"`
	Cost    float64  `json:"-"`
	Spent   *Spent   `json:"-"`
	Limits  *Limits  `json:"-"`
}

// Spent: what an agent's session cost, its subagents' part in it: in all
// (dollars, its harness's reckoning), by model; its requests' time (more
// than went by, several at once), the time that went by, in milliseconds;
// the lines it added, removed
type Spent struct {
	Cost           float64      `json:"cost"`
	Requests, Wall int64        `json:",omitempty"`
	Added, Removed int          `json:",omitempty"`
	Models         []ModelSpent `json:"models,omitempty"`
}

// ModelSpent: a model's part: tokens told it (kept in its cache or not),
// written by it, read again from its cache
type ModelSpent struct {
	Model           string  `json:"model"`
	Cost            float64 `json:"cost"`
	In, Out, Cached int64   `json:",omitempty"`
}

// Server: an MCP server of an agent's: its status as Claude names it
// (connected, needs-auth, failed, disabled, pending), why it failed; how
// it's reached (stdio, http, sse), where it's set (user, project…), its
// tools' names
type Server struct {
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Error     string   `json:"error,omitempty"`
	Transport string   `json:"transport,omitempty"`
	Scope     string   `json:"scope,omitempty"`
	Tools     []string `json:"tools,omitempty"`
}

// The events' kinds. Its harness's:
const (
	Init     = "init"
	Turn     = "turn" // a turn begins (a prompt's, or one it starts itself)
	Delta    = "delta"
	Message  = "message"
	Tool     = "tool"
	Result   = "result"
	Asked    = "asked" // (a permission, a question, a plan: it waits)
	Answered = "answered"
	Over     = "over" // its turn is over
	// The daemon's own:
	Prompt = "prompt"
	State  = "state"
	Ended  = "ended"
	Set    = "set" // its model, its mode, its effort, its context changed
)

// Request: what a client asks the daemon, a JSON line. Do:
//   - spawn: an agent in Dir (a full path), on Prompt ("": idle, waiting
//     for one), of Harness ("": the default one), with Env ("": the
//     daemon's; what tells the terminal, or the agent, it's asked from
//     dropped), Own added to it, Resume a session of the harness's ("": a
//     new one): it in Agents. Context: more instructions, in its system
//     prompt; Args: options of its harness's command line; Row: the row
//     it's for (<owner/repo>#<number>, say), its as long as nothing it
//     works on tells another
//   - list: the agents, in Agents
//   - watch: Agent's events from now on (Reply.Event); first, it in
//     Agents, and Turn, its turn so far
//     Watched from a terminal (Term), its turn ending while that's on
//     screen is seen: idle at once, no notification
//   - prompt: Prompt told Agent, Images (files) with it; interrupt: its
//     turn stopped; stop: it ended, answered once it's gone
//   - answer: Agent's Ask, by its id (Asked), given Decision: Claude's
//     permission decision ({"behavior": "allow", …})
//   - set: Agent's What (model, mode, effort) now Value; options: what it can be
//     told, in Options
//   - mcp: Agent's MCP servers, in Servers (What: status), or what to do
//     with the one named Value: reconnect, enable, disable, logout, login
//     (URL: the page to sign in on; Agent hears of it by itself, then)
//   - cost: what Agent's session cost, in Spent
//   - shell: Prompt, a shell command of mine, run where Agent is, in its
//     environment: told it with what it printed, no turn of its for it
//   - seen: what Agent did, done: idle now
//   - options: what Agent can be told (Options), itself in Agents
//   - adopt: Agent, one a terminal of mine runs, stopped there, its session
//     resumed here: it in Agents
//   - restart: Agent's process ended, its session resumed by a new one, on
//     its harness as installed now; refused at work, or with something
//     running behind it: it in Agents
//   - upgrade: the daemon's program run anew, its agents handed over as they
//     are, at work or not
type Request struct {
	ID       int64           `json:"id"` // (its reply's Re)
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

// Ask: what an agent asks of me before it goes on: to use Tool on Input (a
// question, a plan are tools' too); Rules: what stops it asking for it
// again, Claude's permission updates
type Ask struct {
	ID    string          `json:"id"`
	Tool  string          `json:"tool,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	Rules json.RawMessage `json:"rules,omitempty"`
}

// Term: a terminal: its X window, its kitty's socket and window ("-": none)
type Term struct {
	Window string `json:"window"`
	Socket string `json:"socket"`
	ID     string `json:"id"`
}

// Reply: what the daemon says, a JSON line: a request's answer (Re, OK or
// Error), or an event of an agent watched (Agent, Event)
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
}

// Client: a connection to the daemon, one goroutine's
type Client struct {
	c    net.Conn
	r    *bufio.Reader
	last int64
}

// Dial: the daemon, running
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
	for range 60 { // (started, not listening yet)
		var c *Client
		if c, err = Dial(); err == nil {
			return c, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, errors.New("the daemon started, but doesn't answer: " + err.Error())
}

func (c *Client) Close() { c.c.Close() }

// Next: what the daemon says next
func (c *Client) Next() (Reply, error) {
	var r Reply
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(line, &r)
}

// Ask: q's answer. Not on a connection watching: events come in between
// (dropped here), Next reads them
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

// Line: v as a JSON line
func Line(v any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

// Restarting: what's answered while the daemon hands its agents over: not
// done, to ask again
const Restarting = "deck's daemon is restarting"

// Do: q asked the daemon running, on a connection of its own; it not
// answering in a while: an error
func Do(q Request) error {
	_, err := Answer(q)
	return err
}

// Answer: as Do, what it answers
func Answer(q Request) (Reply, error) {
	var r Reply
	var err error
	for range 20 { // (restarting: a moment)
		if r, err = do(q); err == nil || err.Error() != Restarting {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return r, err
}

// Spawn: q, a spawn, asked the daemon, started if it doesn't run: what it
// answers
func Spawn(q Request) (Reply, error) {
	for i := 0; ; i++ {
		c, err := DialStarted()
		if err != nil {
			return Reply{}, err
		}
		r, err := c.Ask(q)
		c.Close()
		if err == nil || err.Error() != Restarting || i == 20 {
			return r, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// MCPWait: how long an agent has to do what it's asked with an MCP server
// (connecting to one: up to 30 seconds, Claude's own limit)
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
