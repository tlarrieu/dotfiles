package agentd

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"deck/agentd/wire"
	"deck/agents"
)

// agent: one the daemon runs, its harness's process a child of ours, on
// pipes of ours: those outlive our program, replaced (see handOver)
type agent struct {
	adapter               adapter
	proc                  *os.Process
	stdin, stdout, stderr *os.File
	errs                  *tail
	in                    chan []byte  // (what it's told, written by a goroutine: one not reading holds nobody)
	unwritten             atomic.Int64 // (how many of those aren't yet)
	tells                 chan agents.Told
	told                  chan struct{} // (closed: all told)
	ended                 chan struct{} // (closed: its process gone, its state file too)
	handing               atomic.Bool   // (being handed over: read no more)
	quiet                 chan struct{} // (closed: read no more, left what was read of a line)
	left                  []byte

	mu       sync.Mutex
	info     Info
	kept     wire.Kept  // (what resuming it takes)
	turn     []Event    // (the turn's under way, or the last one's: a snapshot's)
	said     string     // (its last message: its "Done"'s)
	asks     []wire.Ask // (what it waits on me for, the oldest first)
	options  wire.Options
	waits    map[string]chan Event // (its harness's answers awaited, by id)
	shells   map[*exec.Cmd]bool    // (my shell commands running)
	notes    []string              // (what they told, for after its turn)
	stopping bool
	leaving  bool                 // (the daemon stopping: it'll be resumed)
	over     bool                 // (its process gone)
	subs     map[*conn]*wire.Term // (those watching, their terminals)
}

// stopWait: how long an agent told to stop has, before it's killed
var stopWait = 5 * time.Second

// start: agent id, of harness h, as q asks: its process started; was: what
// was kept of it, one resumed after the daemon stopped (nil: a new one)
func start(id, h string, q Request, was *wire.Kept) (*agent, error) {
	dir, env := q.Dir, q.Env
	ad, err := adapterOf(h)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("no such directory: %s", dir)
	}
	if q.Resume != "" {
		if err := ad.resumable(q.Resume, dir); err != nil {
			return nil, err
		}
	}
	if len(env) == 0 {
		env = os.Environ()
	}
	env = append(environment(env), q.Own...) // (its hooks told ours by DECK_AGENT: see agents.ClaudeHook)
	session := cmp.Or(q.Resume, id)
	if was != nil { // (not its id, after a /clear; nothing said since: a new one, by that name)
		session = cmp.Or(q.Resume, was.Session, id)
	}
	line := ad.command(session, q)
	program, err := find(line[0], env)
	if err != nil {
		return nil, err
	}
	var pipes [3][2]*os.File // (read, written)
	for i := range pipes {
		if pipes[i][0], pipes[i][1], err = os.Pipe(); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command(program, line[1:]...)
	cmd.Dir, cmd.Env = dir, append(env, "DECK_AGENT="+id)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pipes[0][0], pipes[1][1], pipes[2][1]
	// (a group of its own: a ^C on a daemon run by hand isn't its)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	for _, f := range []*os.File{pipes[0][0], pipes[1][1], pipes[2][1]} {
		f.Close()
	}
	if err != nil {
		for _, f := range []*os.File{pipes[0][1], pipes[1][0], pipes[2][0]} {
			f.Close()
		}
		return nil, err
	}
	a := &agent{adapter: ad, proc: cmd.Process, stdin: pipes[0][1], stdout: pipes[1][0], stderr: pipes[2][0], errs: &tail{},
		info: Info{ID: id, Harness: h, Dir: dir, State: "idle", Session: session, Transcript: ad.transcript(session, dir), Started: time.Now().Unix()},
		kept: wire.Kept{ID: id, Harness: h, Dir: dir, Env: q.Env, Own: q.Own, Context: q.Context, Args: q.Args, Row: q.Row,
			Titled: q.Resume != "" && was == nil}}
	if was != nil {
		a.kept.Model, a.kept.Mode, a.kept.Effort, a.kept.Titled = was.Model, was.Mode, was.Effort, was.Titled
		a.info.Model, a.info.Mode, a.info.Effort = was.Model, was.Mode, was.Effort
	}
	a.run()
	a.mu.Lock()
	a.back(was)
	a.mu.Unlock()
	if b := ad.hello(); b != nil {
		a.unwritten.Add(1)
		a.in <- b
	}
	go a.read()
	if q.Prompt != "" {
		if err := a.prompt(q.Prompt, nil); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// back: its first state told: idle; resumed, was kept of it: as it was, a
// turn under way then, or what it ran behind it, told lost (a.mu held)
func (a *agent) back(was *wire.Kept) {
	if was == nil {
		a.tell("idle", false)
		return
	}
	a.info.Started = was.Started
	lost := ""
	switch {
	case was.State == "running" || was.State == "attention":
		lost = "Its turn was interrupted by a restart"
		if was.Adopted {
			lost = "Its turn was interrupted as deck took it over"
		}
	case was.Busy:
		lost = "What it ran in the background was stopped by a restart"
		if was.Adopted {
			lost = "What it ran in the background was stopped as deck took it over"
		}
	case was.State == "done":
		a.info.State = "done"
		a.tells <- a.telling("done", false, true)
		return
	default:
		a.tell("idle", false)
		return
	}
	a.turn, a.said = []Event{{Kind: Over, Failed: true, Text: lost}}, lost
	a.info.State = "done"
	a.tell("done", false)
}

// run: what goes on beside it: its stdin written, its states told, its
// stderr's end kept
func (a *agent) run() {
	a.in, a.tells = make(chan []byte, 256), make(chan agents.Told, 256)
	a.told, a.ended, a.quiet = make(chan struct{}), make(chan struct{}), make(chan struct{})
	a.subs, a.waits, a.shells = map[*conn]*wire.Term{}, map[string]chan Event{}, map[*exec.Cmd]bool{}
	go func() {
		defer a.stdin.Close()
		for {
			select {
			case b := <-a.in:
				_, err := a.stdin.Write(b)
				a.unwritten.Add(-1)
				if err != nil {
					return
				}
			case <-a.ended:
				return
			}
		}
	}()
	go func() { // (git, awesome, a notification each: apart, in order)
		defer close(a.told)
		for t := range a.tells {
			if t.State == "done" || t.State == "attention" { // (under my eyes: seen; no sound)
				t.Shown = a.onScreen()
			}
			agents.Tell(t, os.Stderr)
		}
	}()
}

// read: its events, till its process is gone, or it's handed over
func (a *agent) read() {
	waited, errsRead := make(chan *os.ProcessState, 1), make(chan struct{})
	go func() { _, _ = io.Copy(a.errs, a.stderr); close(errsRead) }()
	go func() {
		s, _ := a.proc.Wait() // (nil: gone before we could)
		waited <- s
		time.Sleep(2 * time.Second) // (what it left running may hold it open)
		_ = a.stdout.SetReadDeadline(time.Now())
	}()
	r := bufio.NewReaderSize(io.MultiReader(bytes.NewReader(a.left), a.stdout), 1<<16) // (no line too long: a tool's output is one)
	for {
		line, err := r.ReadBytes('\n')
		if a.handing.Load() && errors.Is(err, os.ErrDeadlineExceeded) {
			a.left = line
			close(a.quiet)
			return
		}
		if len(line) > 0 {
			for _, e := range a.adapter.read(line) {
				a.event(e)
			}
		}
		if err != nil {
			break
		}
	}
	s := <-waited
	select {
	case <-errsRead:
	case <-time.After(time.Second):
	}
	a.stdout.Close()
	a.stderr.Close()
	a.mu.Lock()
	why := ""
	if !a.stopping && (s == nil || !s.Success()) {
		why = "gone"
		if s != nil {
			why = s.String()
		}
		why = strings.TrimSpace(why + ": " + a.errs.last())
		fmt.Fprintf(os.Stderr, "agent %s: %s\n", a.info.ID, why)
	}
	a.over = true
	if !a.leaving {
		wire.Forget(a.info.ID) // (before its end's told: its worktree free to sweep)
	}
	a.send(Event{Kind: Ended, Text: why})
	a.tell("end", false)
	close(a.tells)
	a.mu.Unlock()
	<-a.told
	if why != "" && !ended(s) {
		agents.Fell(a.info.Harness, a.info.Dir, why)
	}
	close(a.ended)
}

// ended: whether a process was told to end (SIGTERM, 143 as a shell says
// it), not failing
func ended(p *os.ProcessState) bool {
	if p == nil {
		return false
	}
	s, ok := p.Sys().(syscall.WaitStatus)
	return ok && (s.Signaled() && s.Signal() == syscall.SIGTERM || s.ExitStatus() == 143)
}

// event: one of its harness's, recorded, told those watching
func (a *agent) event(e Event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch e.Kind {
	case Init:
		// (not written yet: it will be where it was started)
		e.Transcript = cmp.Or(e.Transcript, a.adapter.transcript(e.Session, a.info.Dir))
		moved := a.info.Transcript != e.Transcript // (not as told: /clear's)
		if a.info.Session != e.Session {
			a.kept.Titled = false
			a.measure()
			a.price()
		}
		a.info.Session, a.info.Transcript = e.Session, e.Transcript
		a.send(e)
		if moved {
			a.tells <- a.telling(a.info.State, false, true)
		}
		a.settings(e)
		a.look()
	case wire.Set:
		a.settings(e)
	case controlled:
		if e.Options != nil {
			a.options = *e.Options
			a.look()
			a.measure()
			a.price() // (a session resumed: what it cost before)
		}
		a.measured(e)
		if e.Spent != nil {
			a.info.Cost = e.Spent.Cost
		}
		if !e.Failed {
			a.settings(e)
		}
		if w := a.waits[e.ToolID]; w != nil {
			if !e.Failed { // (one set may change another: a model, its effort)
				a.look()
			}
			delete(a.waits, e.ToolID)
			w <- e
		}
	case limited:
		a.info.Limits = e.Limits
	case used:
		a.measured(e)
	case compacted:
		a.measure()
	case Turn: // (one no prompt of ours began: its own)
		if a.info.State != "running" && a.info.State != "attention" {
			a.turn, a.said = nil, ""
			a.become("running", true)
		}
	case Asked:
		a.asks = append(a.asks, *e.Ask)
		a.send(e)
		if a.info.State != "attention" {
			a.become("attention", false)
		}
	case Answered:
		a.answered(e.Ask.ID)
	case Delta:
		a.turn = append(a.turn, e)
		a.send(e)
	case Message: // (in place of its pieces)
		if e.Parent != "" { // (a subagent's: not its words)
			a.turn = append(a.turn, e)
			a.send(e)
			break
		}
		for len(a.turn) > 0 && a.turn[len(a.turn)-1].Kind == Delta {
			a.turn = a.turn[:len(a.turn)-1]
		}
		a.turn = append(a.turn, e)
		a.said = e.Text
		a.send(e)
	case Tool, Result:
		a.turn = append(a.turn, e)
		a.send(e)
	case Over:
		for len(a.asks) > 0 {
			a.answered(a.asks[0].ID)
		}
		a.info.Cost = cmp.Or(e.Cost, a.info.Cost)
		if e.Failed {
			a.said = "Failed: " + e.Text
			a.turn = append(a.turn, e)
		}
		a.send(e)
		if e.Interrupted {
			a.become("idle", false)
		} else {
			a.become("done", false)
		}
		for _, n := range a.notes {
			_ = a.write(a.adapter.note(n))
		}
		a.notes = nil
	default:
		a.send(e)
	}
}

// become: its state changed: told those watching, and its state file
// (a.mu held)
func (a *agent) become(state string, turn bool) {
	a.info.State = state
	a.send(Event{Kind: State, State: state})
	a.tell(state, turn)
}

// tell: its state told as agent-state tells one (a.mu held)
func (a *agent) tell(state string, turn bool) { a.tells <- a.telling(state, turn, false) }

// telling: what tell tells; what resuming it takes kept (a.mu held)
func (a *agent) telling(state string, turn, quiet bool) agents.Told {
	if state != "end" {
		a.keep()
	}
	t := agents.Told{State: state, Harness: a.info.Harness, Session: a.info.ID, Transcript: a.info.Transcript,
		Cwd: a.info.Dir, Turn: turn, Quiet: quiet, Row: a.kept.Row,
		Started: strconv.FormatInt(a.info.Started, 10), PID: strconv.Itoa(a.proc.Pid)}
	if t.Transcript == "" {
		t.Transcript = "-"
	}
	if state == "attention" {
		t.Message = asking(a.asks[0])
	}
	if state == "done" {
		for _, l := range strings.Split(a.said, "\n") {
			if strings.TrimSpace(l) != "" {
				r := []rune(l)
				t.Message = string(r[:min(len(r), 200)])
				break
			}
		}
	}
	return t
}

// keep: what resuming it takes, as of now, kept (a.mu held)
func (a *agent) keep() {
	a.kept.State, a.kept.Session, a.kept.Started, a.kept.PID = a.info.State, a.info.Session, a.info.Started, a.proc.Pid
	if err := a.kept.Keep(); err != nil {
		fmt.Fprintf(os.Stderr, "agent %s: not kept: %v\n", a.info.ID, err)
	}
}

// leave: stopped with the daemon, to be resumed by the next: what it runs
// behind it noted, lost
func (a *agent) leave() {
	a.mu.Lock()
	if !a.stopping && !a.over {
		a.leaving = true
		_, err := agents.HarnessDo(a.info.Harness, "busy", strconv.Itoa(a.proc.Pid))
		a.kept.Busy = err == nil
		a.keep()
	}
	a.mu.Unlock()
	a.stop()
}

// send: e told those watching (a.mu held)
func (a *agent) send(e Event) {
	for c := range a.subs {
		c.send(Reply{Agent: a.info.ID, Event: &e})
	}
}

// write: b told its harness (a.mu held)
func (a *agent) write(b []byte) error {
	if a.over || a.stopping {
		return errors.New("it's gone")
	}
	a.unwritten.Add(1)
	select {
	case a.in <- b:
		return nil
	default:
		a.unwritten.Add(-1)
		return errors.New("it reads nothing anymore")
	}
}

// prompt: text told it: a turn of its own, or more for the one under way
func (a *agent) prompt(text string, images []string) error {
	if text == "" && len(images) == 0 {
		return errors.New("nothing to tell it")
	}
	b, err := a.adapter.prompt(text, images)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.write(b); err != nil {
		return err
	}
	if a.info.State != "running" && a.info.State != "attention" {
		a.turn, a.said = nil, ""
		a.become("running", true)
	}
	e := Event{Kind: Prompt, Text: text}
	a.turn = append(a.turn, e)
	a.send(e)
	if text != "" && !a.kept.Titled && !strings.HasPrefix(text, "/") { // (a command: about nothing yet)
		a.kept.Titled = true
		a.keep()
		r := []rune(text)
		if _, b := a.adapter.title(string(r[:min(len(r), 2000)])); b != nil {
			_ = a.write(b)
		}
	}
	return nil
}

// settings: its model, its mode, its effort, as e tells them ("": it
// doesn't), told those watching, changed (a.mu held)
func (a *agent) settings(e Event) {
	model, mode, effort := cmp.Or(e.Model, a.info.Model), cmp.Or(e.Mode, a.info.Mode), cmp.Or(e.Effort, a.info.Effort)
	if model == a.info.Model && mode == a.info.Mode && effort == a.info.Effort {
		return
	}
	if a.info.Model != "" && model != a.info.Model { // (its context as large, maybe not)
		a.measure()
	}
	a.info.Model, a.info.Mode, a.info.Effort = model, mode, effort
	a.kept.Model, a.kept.Mode, a.kept.Effort = model, mode, effort
	a.keep()
	a.send(Event{Kind: wire.Set, Model: model, Mode: mode, Effort: effort})
}

// look: its harness asked what it runs on (a.mu held)
func (a *agent) look() {
	if b := a.adapter.look(); b != nil {
		_ = a.write(b)
	}
}

// measure: its harness asked for its context's use (a.mu held)
func (a *agent) measure() {
	if b := a.adapter.measure(); b != nil {
		_ = a.write(b)
	}
}

// price: its harness asked what its session cost (a.mu held)
func (a *agent) price() {
	if _, b := a.adapter.cost(); b != nil {
		_ = a.write(b)
	}
}

// measured: its context's use, as e tells it (0: it doesn't), told those
// watching, changed (a.mu held)
func (a *agent) measured(e Event) {
	tokens, window := cmp.Or(e.Tokens, a.info.Tokens), cmp.Or(e.Window, a.info.Window)
	if tokens == a.info.Tokens && window == a.info.Window {
		return
	}
	a.info.Tokens, a.info.Window = tokens, window
	a.send(Event{Kind: wire.Set, Tokens: tokens, Window: window})
}

// setWait: how long its harness has to answer a set (a model: checked)
const setWait = 12 * time.Second

// set: its model, its mode, its effort (what) now value, its harness's
// word for it
func (a *agent) set(what, value string) error {
	if !slices.Contains([]string{"model", "mode", "effort"}, what) || value == "" {
		return fmt.Errorf("can't set %q to %q", what, value)
	}
	a.mu.Lock()
	if what == "effort" { // (Claude takes any, without a word)
		switch takes := a.options.EffortsOf(a.info.Model); {
		case len(takes) == 0 || a.info.Effort == wire.NoEffort:
			a.mu.Unlock()
			return errors.New("its model takes none")
		case !slices.Contains(takes, value):
			a.mu.Unlock()
			return fmt.Errorf("no such effort: %s (%s)", value, strings.Join(takes, ", "))
		}
	}
	id, b := a.adapter.set(what, value)
	if b == nil {
		a.mu.Unlock()
		return errors.New("its harness can't")
	}
	answer, err := a.asked(id, b, setWait)
	a.mu.Unlock()
	if err != nil {
		return err
	}
	_, err = answer()
	return err
}

// mcp: what asked about its MCP server name (see wire.Request): its answer,
// to wait for
func (a *agent) mcp(what, name string) (answer func() (Event, error), err error) {
	if what != "status" && name == "" {
		return nil, errors.New("which server?")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, b := a.adapter.mcp(what, name)
	if b == nil {
		return nil, fmt.Errorf("can't %q an MCP server", what)
	}
	return a.asked(id, b, wire.MCPWait)
}

// cost: what its session cost, asked: its answer, to wait for
func (a *agent) cost() (answer func() (Event, error), err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, b := a.adapter.cost()
	if b == nil {
		return nil, errors.New("its harness can't tell")
	}
	return a.asked(id, b, setWait)
}

// asked: its harness told b (a.mu held): its answer, by its id, to wait for
// (a.mu not held), as long as wait
func (a *agent) asked(id string, b []byte, wait time.Duration) (answer func() (Event, error), err error) {
	told := make(chan Event, 1)
	a.waits[id] = told
	if err := a.write(b); err != nil {
		delete(a.waits, id)
		return nil, err
	}
	return func() (Event, error) {
		select {
		case e := <-told:
			if e.Failed {
				return e, errors.New(e.Text)
			}
			return e, nil
		case <-a.ended:
			return Event{}, errors.New("it's gone")
		case <-time.After(wait):
			a.mu.Lock()
			delete(a.waits, id)
			a.mu.Unlock()
			return Event{}, errors.New("its harness doesn't answer")
		}
	}, nil
}

// answered: what it asked, by its id, asked no more: at work again, asking
// nothing else (a.mu held)
func (a *agent) answered(id string) {
	i := slices.IndexFunc(a.asks, func(q wire.Ask) bool { return q.ID == id })
	if i < 0 {
		return
	}
	a.asks = slices.Delete(a.asks, i, i+1)
	a.send(Event{Kind: Answered, Ask: &wire.Ask{ID: id}})
	if len(a.asks) == 0 && a.info.State == "attention" {
		a.become("running", false)
	}
}

// answer: decision on what it asked, by its id
func (a *agent) answer(id string, decision json.RawMessage) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.asks, func(q wire.Ask) bool { return q.ID == id })
	if i < 0 {
		return errors.New("it asks that no more")
	}
	b, err := a.adapter.answer(a.asks[i], decision)
	if err != nil {
		return err
	}
	if err := a.write(b); err != nil {
		return err
	}
	a.answered(id)
	return nil
}

// asking: what it asks, in words, for its notification
func asking(q wire.Ask) string {
	var in struct {
		Questions []struct{ Question string }
	}
	switch _ = json.Unmarshal(q.Input, &in); {
	case len(in.Questions) > 0:
		return in.Questions[0].Question
	case q.Tool == "ExitPlanMode":
		return "Its plan is ready"
	}
	return "Wants to use " + q.Tool
}

// seen: what it did, done: idle
func (a *agent) seen() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.info.State == "done" {
		a.become("idle", false)
	}
}

// onScreen: whether a terminal watching it is
func (a *agent) onScreen() bool {
	a.mu.Lock()
	var terms []wire.Term
	for _, t := range a.subs {
		if t != nil {
			terms = append(terms, *t)
		}
	}
	a.mu.Unlock()
	return slices.ContainsFunc(terms, func(t wire.Term) bool { return agents.Displayed(t.Window, t.Socket, t.ID) })
}

// interrupt: its turn stopped, the session kept
func (a *agent) interrupt() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.info.State != "running" && a.info.State != "attention" {
		if len(a.shells) == 0 {
			return errors.New("no turn to interrupt")
		}
		a.killShells()
		return nil
	}
	return a.write(a.adapter.interrupt())
}

// stop: its process ended (killed, not ending in time), waited for
func (a *agent) stop() {
	a.mu.Lock()
	if !a.stopping && !a.over {
		a.stopping = true
		_ = a.proc.Signal(syscall.SIGTERM)
		a.killShells()
	}
	a.mu.Unlock()
	select {
	case <-a.ended:
		return
	case <-time.After(stopWait):
	}
	_ = syscall.Kill(-a.proc.Pid, syscall.SIGKILL) // (its group: what it runs too)
	<-a.ended
}

// watch: c told its events from now on, given what came before of the turn
func (a *agent) watch(c *conn, re int64, term *wire.Term) {
	a.mu.Lock()
	defer a.mu.Unlock()
	info := a.info
	c.send(Reply{Re: re, OK: true, Agents: []Info{info}, Turn: append([]Event{}, a.turn...)})
	if a.over {
		c.send(Reply{Agent: a.info.ID, Event: &Event{Kind: Ended}})
		return
	}
	for _, q := range a.asks {
		c.send(Reply{Agent: a.info.ID, Event: &Event{Kind: Asked, Ask: &q}})
	}
	a.subs[c] = term
}

func (a *agent) unwatch(c *conn) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.subs, c)
}

// pending: whether it isn't to hand over yet: told things not written yet,
// a shell command of mine running
func (a *agent) pending() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.over && (a.unwritten.Load() > 0 || len(a.shells) > 0)
}

// now: it, as it is, its version with it
func (a *agent) now() Info {
	a.mu.Lock()
	defer a.mu.Unlock()
	info := a.info
	a.version(&info)
	info.Names = a.options.Names()
	return info
}

// tail: the end of what's written to it: why a process failed
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if n := len(t.b) - 4096; n > 0 {
		t.b = append([]byte{}, t.b[n:]...)
	}
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
