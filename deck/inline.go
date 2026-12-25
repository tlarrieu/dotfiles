package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/agents"
	"deck/board"
	"deck/source"
)

// The inline prompt for an agent (i), at the bottom of its Agent tab.
// Closed, what's typed is kept as a draft.

// promptDraft: an agent's prompt, closed before sent.
type promptDraft struct {
	Text   string
	Images []string
}

// pendingPrompt: a prompt sent to an agent, its transcript not showing it
// yet. Queued at work: its harness holds it for after its turn.
type pendingPrompt struct {
	id     int
	text   string
	at     time.Time
	queued bool
}

// readPrompt: a prompt the transcript has, when Claude Code took it (zero:
// not said).
type readPrompt struct {
	text string
	at   time.Time
}

// sendSlack: a read prompt matching a pending one within this of its send
// may be it. Claude Code times a prompt from when typed.
const sendSlack = 30 * time.Second

// promptSentMsg: a prompt sent inline. On err its draft comes back.
type promptSentMsg struct {
	session, key string
	id           int
	draft        promptDraft
	err          error
	queued       *bool // whether its agent was at work as it went. nil: not told.
}

// freeEnough: running takes the prompt, queued; waiting on me or gone, not.
// Monitoring is free.
func freeEnough(busy string) bool {
	return busy == "" || busy == "still working"
}

func (m *model) openInline(r *board.Row, session, dir string, queued bool) tea.Cmd {
	cmd := m.openAsk("", dir, nil)
	a := m.ask
	a.pane, a.session, a.row = true, session, r.Key
	a.setBash(false)
	if d, ok := m.drafts[session]; ok {
		a.images = append([]string(nil), d.Images...)
		a.setText(d.Text)
	}
	if !m.detailShown() {
		m.detailFull, a.back = true, true
	}
	// Its box's rows, kept so it grows over them. -1: not shown.
	a.reserved = -1
	if m.shownTab() == tabAgent && m.boxRow == r.Key {
		a.reserved = m.boxRows
	}
	if m.shownTab() != tabAgent {
		m.setTab(tabAgent)
	}
	m.note = ""
	a.live = func(pieces []piece) tea.Cmd {
		draft := promptDraft{a.input.Value(), a.images}
		m.sends++
		id := m.sends
		// Queued if its agent is at work as the prompt goes, not as it
		// opened. Its turn over meanwhile: taken at once.
		if state, ok := m.agentState(session); ok {
			queued = state == "running"
		}
		m.pending[session] = append(m.pending[session], pendingPrompt{id: id, text: strings.TrimSpace(draft.Text), at: time.Now(), queued: queued})
		m.dropDraft(session)
		key := syncKey(r)
		sh := m.sh
		return m.workOn(r, func() tea.Msg {
			_, busy := sh("agent_free", session)
			working := busy != nil
			return promptSentMsg{session: session, key: key, id: id, draft: draft, err: m.sendPieces(session, pieces), queued: &working}
		})
	}
	if agents.InDaemon(session) {
		sh := m.sh
		cmd = tea.Batch(cmd, func() tea.Msg {
			o, err := agentOptions(sh, session)
			if err != nil {
				return nil
			}
			var all commandsMsg
			for _, c := range o.Options.Commands {
				all = append(all, skill{c.Value, c.About, c.Hint})
			}
			return askMsg{a, append(all, skill{"mode", "Set its permission mode (shift+tab: the next one)", ""}, skill{"cost", "What its session cost, by model", ""})}
		})
	}
	return cmd
}

// closeInline: keeps what's typed as its agent's draft. Nothing typed: no
// draft.
func (m *model) closeInline() {
	a := m.ask
	m.ask = nil
	if a.recalled() {
		a.setText(a.past.texts[0])
	}
	if a.back {
		m.detailFull = false
	}
	if strings.TrimSpace(a.input.Value()) == "" {
		m.dropDraft(a.session)
		return
	}
	m.keepDraft(a.session, promptDraft{a.marked(a.input.Value()), a.images})
}

// Shell commands, as in Claude Code: ! typed first turns the mode on.
// Backspace on empty turns it off. Sent, the daemon runs it; pending or
// drafted, it keeps "! " before it.

// bashKey: ! typed first turns the mode on; backspace on empty turns it off.
func (a *ask) bashKey(msg tea.KeyMsg) bool {
	if !a.pane || a.input.Value() != "" {
		return false
	}
	switch {
	case !a.bash && msg.Type == tea.KeyRunes && string(msg.Runes) == "!":
		a.setBash(true)
	case a.bash && msg.Type == tea.KeyBackspace:
		a.setBash(false)
	default:
		return false
	}
	return true
}

// setBash: the shell command's glyph (gShell, magenta), or the prompt's
// (gAgents).
func (a *ask) setBash(on bool) {
	a.bash = on
	glyph, style := gAgents+"  ", plain() // the glyph spans two cells, plus a space
	if on {
		glyph, style = gShell+"  ", accent // as wide, so the text doesn't move
	}
	a.input.SetPromptFunc(3, func(line int) string {
		if line == 0 {
			return style.Render(glyph)
		}
		return "   "
	})
	a.input.Placeholder = "a prompt, or /skill"
	if on {
		a.input.Placeholder = "a shell command"
	}
}

// tookQueued: queued prompts whose agent's new turn started: sent as one,
// shown Thinking. Keyed on the turn's start, not its state.
func (m *model) tookQueued(was, now map[string]time.Time) {
	for session, at := range now {
		if before, ok := was[session]; !ok || !at.After(before) {
			continue
		}
		for i := range m.pending[session] {
			m.pending[session][i].queued = false
		}
	}
}

// agentState: session's state; false: no row.
func (m *model) agentState(session string) (string, bool) {
	for _, r := range m.rows {
		if r.Session == session && r.Agent != "" {
			return r.Agent, true
		}
	}
	return "", false
}

func (a *ask) setText(text string) {
	cmd, bash := strings.CutPrefix(text, "!")
	if bash {
		text = strings.TrimLeft(cmd, " ")
	}
	a.setBash(bash)
	a.input.SetValue(text)
}

// marked: text, with "! " before it in a shell command.
func (a *ask) marked(text string) string {
	if a.bash {
		return "! " + text
	}
	return text
}

func (m *model) gotPromptSent(msg promptSentMsg) {
	m.release(msg.key)
	if msg.err == nil {
		if msg.queued != nil {
			m.setQueued(msg.session, msg.id, *msg.queued)
		}
		return
	}
	m.dropPending(msg.session, msg.id)
	d := msg.draft
	if a := m.inlineOn(m.selected()); a != nil && a.session == msg.session {
		d = joinDrafts(d, promptDraft{a.input.Value(), a.images})
		a.input.SetValue(d.Text)
		a.images = d.Images
	} else if since, ok := m.drafts[msg.session]; ok {
		d = joinDrafts(d, since)
	}
	m.keepDraft(msg.session, d)
	m.failed("Not sent to the agent: %s (kept as a draft, i to send it again)", msg.err.Error())
}

func joinDrafts(a, b promptDraft) promptDraft {
	if strings.TrimSpace(b.Text) == "" {
		return a
	}
	n := len(a.Images)
	text := imageRef.ReplaceAllStringFunc(b.Text, func(ref string) string {
		var i int
		fmt.Sscanf(ref, "[Image #%d]", &i)
		return fmt.Sprintf("[Image #%d]", i+n)
	})
	return promptDraft{strings.TrimRight(a.Text, "\n") + "\n\n" + text, append(slices.Clip(a.Images), b.Images...)}
}

// promptsRead: marks read prompts taken, matching pending ones. Same text,
// older: no match. Typed in the terminal: none. A bundle matches each part.
func (m *model) promptsRead(session string, read []readPrompt) {
	p := m.pending[session]
	for _, r := range read {
		text := samePrompt(r.text)
		since := func(q pendingPrompt) bool { return r.at.IsZero() || q.at.IsZero() || r.at.After(q.at.Add(-sendSlack)) }
		if i := slices.IndexFunc(p, func(q pendingPrompt) bool { return samePrompt(q.text) == text && since(q) }); i >= 0 {
			p = slices.Delete(p, i, i+1)
			continue
		}
		var in []string
		var ids []int
		for _, q := range p {
			if s := samePrompt(q.text); s != "" && strings.Contains(text, s) && since(q) {
				in, ids = append(in, s), append(ids, q.id)
			}
		}
		if len(in) > 1 && strings.Join(in, " ") == text {
			p = slices.DeleteFunc(p, func(q pendingPrompt) bool { return slices.Contains(ids, q.id) })
		}
	}
	m.pending[session] = p
}

// samePrompt: a prompt's text as compared: image marks out, spaces as one.
func samePrompt(s string) string {
	return strings.Join(strings.Fields(imageRef.ReplaceAllString(s, "")), " ")
}

func (m *model) inlineOn(r *board.Row) *ask {
	if a := m.ask; a != nil && a.pane && r != nil && a.row == r.Key {
		return a
	}
	return nil
}

// agentBox: r's Agent tab input box, unfocused: its draft, muted, or what i
// does. Gone agent: why nothing goes.
func (m *model) agentBox(r *board.Row, width int) []string {
	if r == nil || r.Session == "" || m.eggFor(r) == eggFailed || m.requests[r.Session] != nil {
		return nil
	}
	inner := max(width-4, 1)
	faint := dim.Faint(true)
	if r.Agent == "" {
		return cardBox([]string{faint.Render(gAgents+"  ") + dim.Render("its agent's gone: nothing to send it")}, width)
	}
	d, ok := m.drafts[r.Session]
	text := strings.TrimRight(d.Text, " \n")
	if !ok || strings.TrimSpace(text) == "" {
		return m.contextEdge(cardBox([]string{faint.Render(gAgents + "  ")}, width), r.Session, width, cardLine)
	}
	glyph, edge := gAgents+"  ", cardLine
	if cmd, bash := strings.CutPrefix(text, "!"); bash {
		glyph, edge, text = gShell+"  ", accent.Faint(true), strings.TrimLeft(cmd, " ")
	}
	var lines []string
	for i, l := range strings.Split(text, "\n") {
		for j, part := range wrap(l, max(inner-3, 1), faint) {
			lead := "   "
			if i == 0 && j == 0 {
				lead = glyph
			}
			lines = append(lines, faint.Render(lead)+strings.TrimRight(part, " "))
		}
	}
	return m.contextEdge(cardBoxIn(lines, width, edge), r.Session, width, edge)
}

func (m *model) promptCard(a *ask, width int) []string {
	a.input.SetWidth(max(width-4, 1))
	a.fit()
	a.styleCursor()
	if a.bash {
		return m.contextEdge(cardBoxIn(a.inputLines(), width, accent), a.session, width, accent)
	}
	return m.contextEdge(cardBox(a.inputLines(), width), a.session, width, cardLine)
}

// promptPop: the skills listed, over the transcript above.
func (m *model) promptPop(a *ask, width int) []string {
	lines := a.skillLines(max(width-4, 1))
	if len(lines) == 0 {
		return nil
	}
	return cardBox(lines, width)
}

// overPop: pop over content's last lines; short content gets blank lines
// over it.
func overPop(content, pop []string, room int) []string {
	if len(pop) == 0 {
		return content
	}
	out := append([]string{}, content...)
	for len(out) < min(len(pop), room) {
		out = append(out, "")
	}
	at := max(len(out)-len(pop), 0)
	copy(out[at:], pop[max(len(pop)-(len(out)-at), 0):])
	return out
}

// sending: index of the last pending prompt sent, not queued; -1: none.
func (m *model) sending(session string) int {
	at := -1
	for i, p := range m.pending[session] {
		if !p.queued {
			at = i
		}
	}
	return at
}

// promptTail: the pending prompts under the transcript, faint; working:
// Thinking on the one sending.
func (m *model) promptTail(session string, working bool, width int) []string {
	var out []string
	inner := max(width-4, 1)
	faint := dim.Faint(true)
	on := -1
	if working {
		on = m.sending(session)
	}
	for i, p := range m.pending[session] {
		lead := gPrompt + " "
		if strings.HasPrefix(p.text, "! ") {
			lead = ""
		}
		lines := wrap(lead+p.text, inner, faint)
		state := "sending"
		if p.queued {
			state = gPromptQueued + " queued"
		}
		card := cardBox(lines, width)
		if i == on {
			card = m.workingCard(lines, m.thinkingLabel(p.at), width)
		}
		card[0] = cardLabel(state, width, cardLine)
		out = append(out, card...)
	}
	return out
}

func cardLabel(label string, width int, edge lipgloss.Style) string {
	label = " " + label + " "
	return edge.Render("╭─") + dim.Render(label) + edge.Render(strings.Repeat("─", max(width-3-w(label), 0))+"╮")
}

func (m *model) drafted(r *board.Row) bool {
	_, ok := m.drafts[r.Session]
	return ok && r.Session != ""
}

// Drafts kept in memory and on disk (JSON, a file per session), so quitting
// keeps them.

func (m *model) keepDraft(session string, d promptDraft) {
	m.drafts[session] = d
	if m.draftsDir == "" {
		return
	}
	if data, err := json.Marshal(d); err == nil && os.MkdirAll(m.draftsDir, 0o755) == nil {
		_ = os.WriteFile(filepath.Join(m.draftsDir, session), data, 0o644)
	}
}

func (m *model) dropDraft(session string) {
	delete(m.drafts, session)
	if m.draftsDir != "" {
		_ = os.Remove(filepath.Join(m.draftsDir, session))
	}
}

func draftsDir() string {
	return filepath.Join(source.StateHome(), "deck", "drafts")
}

// loadDrafts: drafts in dir, minus those of agents gone (no state file).
func loadDrafts(dir string) map[string]promptDraft {
	out := map[string]promptDraft{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		file := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(source.AgentsDir(), e.Name())); err != nil {
			_ = os.Remove(file)
			continue
		}
		var d promptDraft
		if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &d) == nil {
			out[e.Name()] = d
		}
	}
	return out
}

func (m *model) setQueued(session string, id int, queued bool) {
	for i := range m.pending[session] {
		if p := &m.pending[session][i]; p.id == id {
			p.queued = queued
		}
	}
}

func (m *model) dropPending(session string, id int) {
	m.pending[session] = slices.DeleteFunc(m.pending[session], func(p pendingPrompt) bool { return p.id == id })
}
