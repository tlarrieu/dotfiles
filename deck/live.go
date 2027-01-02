package main

import (
	"cmp"
	"deck/agentd/wire"
	"deck/agents"
	"deck/clean"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/turns"
	"deck/ui"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Its transcript stays the tab's source: here, only what isn't in it yet.

type liveAgent struct {
	session string
	events  chan wire.Event // closed: the daemon's gone, or it is
	quit    func()

	said    []string // its messages whole, not in the transcript read yet
	partial string
	failed  string // why its last turn failed or was cut short; "" if not.
	over    bool
	caught  bool            // its turn so far told: what comes is new
	asks    []*agentRequest // what it asks of me, oldest first
	seenAt  time.Time
	model   string // its model; "" not told.
	mode    string
	effort  string
	tokens  int // its context's tokens; 0: not told.
	window  int

	// said and partial rendered, for that text and width
	text   string
	width  int
	paints int // as the logs'
	lines  []string
}

type liveMsg struct {
	l      *liveAgent
	events []wire.Event
	closed bool
}

const (
	liveEvery = 50 * time.Millisecond
	liveRetry = 2 * time.Second // an agent not watched is asked for again: its daemon may have restarted.
)

// followLive: only the daemon's agent; none behind neovim, out of sight,
// what it does notified.
func (m *model) followLive() tea.Cmd {
	if m.where == nil { // the demo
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
		if r.Event != nil && r.Event.Kind == wire.Ended { // restarted, maybe: its next process watched anew.
			return
		}
	}
}

func deckTerm() wire.Term {
	return wire.Term{Window: cmp.Or(os.Getenv("WINDOWID"), "-"), Socket: cmp.Or(os.Getenv("KITTY_LISTEN_ON"), "-"),
		ID: cmp.Or(os.Getenv("KITTY_WINDOW_ID"), "-")}
}

// next: the events of liveEvery from the first on, together.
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
	if m.live != l { // another's shown since
		return nil
	}
	for _, e := range msg.events {
		if e.Parent != "" { // a subagent's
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
			switch text := saidText(e.Text); {
			case text == "":
			case slices.Contains(m.textsRead(l.session, !l.caught), text): // read already, so those before it too
				l.said = nil
			default:
				l.said = append(l.said, text)
			}
		case wire.Over:
			l.partial, l.failed = "", ""
			if text := saidText(e.Text); e.Failed && !slices.Contains(m.textsRead(l.session, false), text) {
				l.failed = text
			}
		case wire.State:
			l.caught = true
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

// liveRequest: what an agent asks, as its card has it; others' text may be
// in it, cleaned.
func liveRequest(q *wire.Ask) *agentRequest {
	r := &agentRequest{}
	data, _ := json.Marshal(q)
	if clean.Unmarshal(data, r) != nil {
		r = &agentRequest{ID: q.ID, Tool: q.Tool}
	}
	return r
}

func (l *liveAgent) asked() *agentRequest {
	if len(l.asks) == 0 {
		return nil
	}
	return l.asks[0]
}

func saidText(s string) string { return strings.TrimSpace(clean.String(s)) }

// textsRead: what it said since my last prompt (all: before it too: a prompt
// of mine may come mid-turn), as its transcript has it.
func (m *model) textsRead(session string, all bool) []string {
	log := m.logs[session]
	if log == nil {
		return nil
	}
	var out []string
	for i := len(log.entries) - 1; i >= 0 && (all || log.entries[i].Kind != transcript.Prompt); i-- {
		if log.entries[i].Kind == transcript.Text {
			out = append(out, log.entries[i].Text)
		}
	}
	return out
}

// liveRead: drops what the transcript now holds, and what was said before
// (it's written in order); an empty read with its turn
// over drops all.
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
			l.said = slices.Delete(l.said, 0, i+1)
		}
	}
}

// liveLines: what it says that its transcript doesn't hold yet; nil for
// none.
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
	if text := strings.Join(append(slices.Clone(parts), "\x00"+l.failed), "\x00"); text != l.text || width != l.width || l.paints != m.paints {
		l.text, l.width, l.paints, l.lines = text, width, m.paints, nil
		for i, p := range parts {
			if i > 0 {
				l.lines = append(l.lines, "")
			}
			said := func() []string { return ui.MarkdownCopied(p, max(width-2, 1), theme.Plain()) }
			if i >= len(l.said) { // not cached: another text each time
				said = func() []string {
					return ui.RenderMarkdown(p, ui.CodeAt{Copied: true, Writing: true}, max(width-2, 1), theme.Plain())
				}
			}
			for j, line := range said() {
				lead := "  "
				if j == 0 {
					lead = glyphs.Bullet + " "
				}
				l.lines = append(l.lines, theme.Plain().Render(lead)+line)
			}
		}
		if l.failed != "" {
			if len(parts) > 0 {
				l.lines = append(l.lines, "")
			}
			l.lines = append(l.lines, ui.WrapCopied(l.failed, width, theme.Red)...)
		}
	}
	return l.lines
}

// withLive: live's lines under the turn's; a lone prompt: past its rule.
func withLive(turn, live []string) []string {
	if len(live) == 0 {
		return turn
	}
	if len(turn) == 0 {
		return slices.Clone(live)
	}
	apart := ""
	if turns.PromptAlone(turn) {
		apart = ui.CardRule
	}
	return append(append(slices.Clone(turn), apart), live...)
}

// seeDone: tells the daemon the shown agent is seen, as it has no terminal
// to tell by.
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

func (m *model) canInterrupt() bool {
	r := m.selected()
	return m.live != nil && r != nil && r.Session == m.live.session && (r.Agent == "running" || !m.live.over)
}

// interruptAgent: ctrl+c stops its turn, a daemon's agent at work
// (another's: in its terminal).
func (m *model) interruptAgent() tea.Cmd {
	r := m.selected()
	if m.help || !m.canInterrupt() {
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
