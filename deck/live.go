package main

import (
	"cmp"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/agentd/wire"
	"deck/agents"
	"deck/clean"
	"deck/transcript"
)

// An agent run by deck's daemon (see deck/agentd), watched while its Agent
// tab shows: what it's writing, as it writes it, under what its transcript
// has already (written a block once whole). Its transcript stays the
// tab's source: here, only what isn't in it yet

// liveAgent: an agent watched
type liveAgent struct {
	session string
	events  chan wire.Event // (closed: the daemon's gone, or it is)
	quit    func()

	said    []string        // its messages whole, its transcript not read with them yet
	partial string          // the one it's writing, so far
	failed  string          // why its last turn did, or was cut short ("": it wasn't)
	over    bool            // its turn is
	asks    []*agentRequest // what it asks of me, the oldest first
	seenAt  time.Time
	model   string // those it runs on ("": not told)
	mode    string
	effort  string
	tokens  int // its context's use, what it holds (0: not told)
	window  int

	// said and partial rendered, for that text and width
	text  string
	width int
	lines []string
}

// liveMsg: what came of l's events since the last one
type liveMsg struct {
	l      *liveAgent
	events []wire.Event
	closed bool
}

const (
	liveEvery = 50 * time.Millisecond // how often it's drawn, writing
	liveRetry = 2 * time.Second       // an agent not watched, asked for again (its daemon restarted)
)

// followLive: the selected row's agent watched, its Agent tab shown, one
// of the daemon's; no other. None behind neovim: out of sight, what it does
// notified
func (m *model) followLive() tea.Cmd {
	if m.where == nil { // (the demo)
		return nil
	}
	session := ""
	if r := m.selected(); r != nil && r.Session != "" && !m.nvimUp && m.detailShown() && m.shownTab() == tabAgent {
		session = r.Session
	}
	if m.live != nil {
		if m.live.session == session {
			return nil
		}
		m.live.quit()
		m.live = nil
	}
	if session == "" || session == m.liveAsked && time.Since(m.liveAt) < liveRetry {
		return nil
	}
	m.liveAsked, m.liveAt = session, time.Now()
	if !agents.InDaemon(session) {
		return nil
	}
	done := make(chan struct{})
	l := &liveAgent{session: session, events: make(chan wire.Event, 4096), quit: sync.OnceFunc(func() { close(done) })}
	m.live = l
	return func() tea.Msg {
		go l.watch(done)
		return l.next()
	}
}

// watch: l's events read, until done
func (l *liveAgent) watch(done chan struct{}) {
	defer close(l.events)
	c, err := wire.Dial()
	if err != nil {
		return
	}
	defer c.Close()
	go func() { <-done; c.Close() }()
	defer l.quit()
	term := deckTerm()
	r, err := c.Ask(wire.Request{Do: "watch", Agent: l.session, Term: &term})
	if err != nil {
		return
	}
	tell := func(e wire.Event) bool {
		select {
		case l.events <- e:
			return true
		case <-done:
			return false
		}
	}
	for _, e := range append(append([]wire.Event{{Kind: wire.Set, Model: r.Agents[0].Model, Mode: r.Agents[0].Mode, Effort: r.Agents[0].Effort,
		Tokens: r.Agents[0].Tokens, Window: r.Agents[0].Window}}, r.Turn...), wire.Event{Kind: wire.State, State: r.Agents[0].State}) {
		if !tell(e) {
			return
		}
	}
	for {
		r, err := c.Next()
		if err != nil || r.Event != nil && !tell(*r.Event) {
			return
		}
		if r.Event != nil && r.Event.Kind == wire.Ended { // (restarted, maybe: its next process watched anew, see followLive)
			return
		}
	}
}

// deckTerm: deck's own terminal
func deckTerm() wire.Term {
	return wire.Term{Window: cmp.Or(os.Getenv("WINDOWID"), "-"), Socket: cmp.Or(os.Getenv("KITTY_LISTEN_ON"), "-"),
		ID: cmp.Or(os.Getenv("KITTY_WINDOW_ID"), "-")}
}

// next: l's next events: those of liveEvery from the first on, together
func (l *liveAgent) next() tea.Msg {
	e, ok := <-l.events
	if !ok {
		return liveMsg{l: l, closed: true}
	}
	msg := liveMsg{l: l, events: []wire.Event{e}}
	enough := time.After(liveEvery)
	for {
		select {
		case e, ok := <-l.events:
			if !ok {
				msg.closed = true
				return msg
			}
			msg.events = append(msg.events, e)
		case <-enough:
			return msg
		}
	}
}

func (m *model) gotLive(msg liveMsg) tea.Cmd {
	l := msg.l
	if m.live != l { // (another's shown since)
		return nil
	}
	for _, e := range msg.events {
		if e.Parent != "" { // (a subagent's)
			continue
		}
		switch e.Kind {
		case wire.Asked:
			l.asks = append(l.asks, liveRequest(e.Ask))
			m.gotRequest(l.session, l.asks[0])
			continue
		case wire.Set, wire.Init:
			l.model, l.mode = cmp.Or(clean.String(e.Model), l.model), cmp.Or(clean.String(e.Mode), l.mode)
			l.effort = cmp.Or(clean.String(e.Effort), l.effort)
			l.tokens, l.window = cmp.Or(e.Tokens, l.tokens), cmp.Or(e.Window, l.window)
			continue
		case wire.Answered:
			l.asks = slices.DeleteFunc(l.asks, func(r *agentRequest) bool { return r.ID == e.Ask.ID })
			m.gotRequest(l.session, l.asked())
			continue
		}
		switch e.Kind {
		case wire.Prompt:
			l.partial, l.failed = "", ""
		case wire.Delta:
			l.partial += e.Text
		case wire.Message:
			l.partial = ""
			if text := saidText(e.Text); text != "" && !slices.Contains(m.justRead(l.session), text) {
				l.said = append(l.said, text)
			}
		case wire.Over:
			l.partial, l.failed = "", ""
			if text := saidText(e.Text); e.Failed && !slices.Contains(m.justRead(l.session), text) {
				l.failed = text
			}
		case wire.State:
			if l.over = e.State != "running" && e.State != "attention"; !l.over {
				l.failed = ""
			}
		}
	}
	if msg.closed {
		m.gotRequest(l.session, nil)
		m.live = nil
		return nil
	}
	return l.next
}

// liveRequest: what an agent asks, as its card has it (others' text,
// maybe, in it: cleaned)
func liveRequest(q *wire.Ask) *agentRequest {
	r := &agentRequest{}
	data, _ := json.Marshal(q)
	if clean.Unmarshal(data, r) != nil {
		r = &agentRequest{ID: q.ID, Tool: q.Tool}
	}
	return r
}

// asked: the first thing it asks (nil: none)
func (l *liveAgent) asked() *agentRequest {
	if len(l.asks) == 0 {
		return nil
	}
	return l.asks[0]
}

// saidText: a message as its transcript's entry has it
func saidText(s string) string { return strings.TrimSpace(clean.String(s)) }

// justRead: what session last said, as its transcript was read: since my
// last prompt
func (m *model) justRead(session string) []string {
	log := m.logs[session]
	if log == nil {
		return nil
	}
	var out []string
	for i := len(log.entries) - 1; i >= 0 && log.entries[i].Kind != transcript.Prompt; i-- {
		if log.entries[i].Kind == transcript.Text {
			out = append(out, log.entries[i].Text)
		}
	}
	return out
}

// liveRead: session's transcript read, entries more: what it said there,
// no longer drawn as live. Nothing more in it, its turn over: all is
func (m *model) liveRead(session string, entries []transcript.Entry) {
	l := m.live
	if l == nil || l.session != session {
		return
	}
	if len(entries) == 0 && l.over {
		l.said = nil
	}
	for _, e := range entries {
		if i := slices.Index(l.said, e.Text); e.Kind == transcript.Text && i >= 0 {
			l.said = slices.Delete(l.said, i, i+1)
		}
	}
}

// liveLines: what session says its transcript doesn't yet, as
// transcriptTurns has its answers, width wide (none: nil). A prompt on its
// way to it: not yet, what it'd answer drawn under it
func (m *model) liveLines(session string, width int) []string {
	l := m.live
	if l == nil || l.session != session || m.sending(session) >= 0 {
		return nil
	}
	parts := l.said
	if p := saidText(l.partial); p != "" {
		parts = append(slices.Clone(parts), p)
	}
	if len(parts) == 0 && l.failed == "" {
		return nil
	}
	if text := strings.Join(append(slices.Clone(parts), "\x00"+l.failed), "\x00"); text != l.text || width != l.width {
		l.text, l.width, l.lines = text, width, nil
		for i, p := range parts {
			if i > 0 {
				l.lines = append(l.lines, "")
			}
			for j, line := range markdown(p, max(width-2, 1), plain()) {
				lead := "  "
				if j == 0 {
					lead = "● "
				}
				l.lines = append(l.lines, plain().Render(lead)+line)
			}
		}
		if l.failed != "" {
			if len(parts) > 0 {
				l.lines = append(l.lines, "")
			}
			l.lines = append(l.lines, wrap(l.failed, width, red)...)
		}
	}
	return l.lines
}

// withLive: a turn's lines, live's under them (its prompt alone: past a rule)
func withLive(turn, live []string) []string {
	if len(live) == 0 {
		return turn
	}
	if len(turn) == 0 {
		return slices.Clone(live)
	}
	apart := ""
	if promptAlone(turn) {
		apart = cardRule
	}
	return append(append(slices.Clone(turn), apart), live...)
}

// seeDone: the agent shown, done, seen (idle) as it's on screen: the
// daemon told, it has no terminal to tell by
func (m *model) seeDone() tea.Cmd {
	r, l := m.selected(), m.live
	if l == nil || r == nil || r.Session != l.session || r.Agent != "done" || time.Since(l.seenAt) < 3*time.Second {
		return nil
	}
	l.seenAt = time.Now()
	return func() tea.Msg {
		if t := deckTerm(); agents.Displayed(t.Window, t.Socket, t.ID) {
			_ = wire.Do(wire.Request{Do: "seen", Agent: l.session})
		}
		return nil
	}
}

// interruptAgent: ctrl+c, nothing open, on an Agent tab: its turn stopped,
// one of the daemon's at work (another's: in its terminal)
func (m *model) interruptAgent() tea.Cmd {
	r := m.selected()
	if m.help || m.live == nil || r == nil || r.Session != m.live.session || r.Agent != "running" && m.live.over {
		return nil
	}
	session, name, sh := r.Session, r.Label(), m.sh
	return func() tea.Msg {
		if _, err := sh("agent_interrupt", session); err != nil {
			return doneMsg{note: "The agent on " + name + " not interrupted: " + err.Error(), failed: true}
		}
		return doneMsg{}
	}
}
