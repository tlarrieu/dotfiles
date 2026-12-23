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

// The prompt for an agent on the row (i), inline: at the bottom of its
// Agent tab, a card under its last turn, its skills (once / is typed)
// over the transcript right above it, its keys in the bottom bar. Closed
// (esc), what's typed kept as a draft (see promptDraft), shown on its
// row and in its Agent tab; sent, it shows as a turn pending, until its
// transcript has it (see pendingPrompt). A row with no agent yet: the
// dialog still (see openAsk)

// promptDraft: an agent's prompt, closed before sent: its text, its
// images pasted ([Image #n], the nth)
type promptDraft struct {
	Text   string
	Images []string
}

// pendingPrompt: a prompt sent to an agent, its transcript not showing it
// yet: to an agent at work, queued (its harness holds it for after its
// turn)
type pendingPrompt struct {
	id     int // (its send's, see promptSentMsg)
	text   string
	at     time.Time // sent (see promptsRead)
	queued bool
}

// readPrompt: a prompt the transcript has, when Claude Code took it (zero:
// not said)
type readPrompt struct {
	text string
	at   time.Time
}

// sendSlack: how long before a prompt pending was sent one the same,
// read, may be it still (Claude Code's time for it: when typed, the paste
// begun, maybe)
const sendSlack = 30 * time.Second

// promptSentMsg: a prompt inline sent to session's agent (err: not, its
// draft back), from its row (key: held meanwhile, see workOn)
type promptSentMsg struct {
	session, key string
	id           int // its pending turn's (see pendingPrompt)
	draft        promptDraft
	err          error
	queued       *bool // whether its agent was at work as it went (nil: not told), so queued
}

// freeEnough: whether an agent busy so (see agent_free) takes a prompt
// still: at work (running), it queues it; waiting on me (a question in its
// card it'd answer), gone: not (monitoring: free, its turn over)
func freeEnough(busy string) bool {
	return busy == "" || busy == "still working"
}

// openInline: r's agent's prompt, in its Agent tab (a narrow window: the
// details full, for it, back to the list once closed), its draft in it
func (m *model) openInline(r *board.Row, session, dir string, queued bool) tea.Cmd {
	cmd := m.openAsk("", dir, nil)
	a := m.ask
	a.pane, a.session, a.row = true, session, r.Key
	a.setBash(false) // (the agents' glyph, its prompt: as a new agent's, see openAgentAsk)
	if d, ok := m.drafts[session]; ok {
		a.images = append([]string(nil), d.Images...)
		a.setText(d.Text)
	}
	if !m.detailShown() {
		m.detailFull, a.back = true, true
	}
	// Its box's rows, as drawn unfocused: kept, what it grows by drawn
	// over (see paneBody); not shown (another tab, row): as tall as it is
	a.reserved = -1
	if m.shownTab() == tabAgent && m.boxRow == r.Key {
		a.reserved = m.boxRows
	}
	if m.shownTab() != tabAgent { // (on it already: its scroll kept, what I read in sight)
		m.setTab(tabAgent)
	}
	m.note = "" // (its keys in the bottom bar, no note over them)
	a.live = func(pieces []piece) tea.Cmd {
		draft := promptDraft{a.input.Value(), a.images}
		m.sends++
		id := m.sends
		// Queued if its agent's at work as it goes, not as the prompt opened
		// (its turn over meanwhile: taken at once, Thinking on it, see
		// sending): as the rows tell, then as the daemon does (see
		// gotPromptSent)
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
	if agents.InDaemon(session) { // (all it can be told, its harness's word for it)
		sh := m.sh
		cmd = tea.Batch(cmd, func() tea.Msg {
			o, err := agentOptions(sh, session)
			if err != nil {
				return nil // (its skills still, as listed from the disk)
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

// closeInline: the inline prompt closed, what's typed kept as its agent's
// draft (nothing typed: none)
func (m *model) closeInline() {
	a := m.ask
	m.ask = nil
	if a.recalled() { // (as it was: in the history still; what I was typing kept)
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

// Shell commands (as Claude Code's !): ! typed first in the inline
// prompt, its mode on, the ! not in the input (its prompt's glyph, its
// card magenta); backspace in it empty: off. Sent, the
// daemon runs it where the agent is, and tells it; pending, a draft: "! " before it

// bashKey: msg taken as ! typed first, or backspace in a shell command
// empty: its mode on, off (whether it was)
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

// setBash: the inline prompt a shell command (its glyph gShell, magenta), or
// a prompt again (gAgents)
func (a *ask) setBash(on bool) {
	a.bash = on
	glyph, style := gAgents+"  ", plain() // (two cells wide, a space more: as a comment box's, see boxIn)
	if on {
		glyph, style = gShell+"  ", accent // (as wide: the text not moving)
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

// tookQueued: the prompts queued for an agent whose new turn started
// (was, now: their starts, by session, see board.Status's Turns): on them,
// its harness sending those queued as one, sending now, Thinking on them
// (see sending) until its transcript has them, not on the turn before.
// Its turn's start, not its state: the moment idle between its two turns
// too short for deck to see (see watch)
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

// agentState: session's agent's state, as its row tells it (false: no row
// of it)
func (m *model) agentState(session string) (string, bool) {
	for _, r := range m.rows {
		if r.Session == session && r.Agent != "" {
			return r.Agent, true
		}
	}
	return "", false
}

// setText: text in the input (as marked tells it: a shell command's, its
// mode with it)
func (a *ask) setText(text string) {
	cmd, bash := strings.CutPrefix(text, "!")
	if bash {
		text = strings.TrimLeft(cmd, " ")
	}
	a.setBash(bash)
	a.input.SetValue(text)
}

// marked: text, "! " before it in a shell command
func (a *ask) marked(text string) string {
	if a.bash {
		return "! " + text
	}
	return text
}

func (m *model) gotPromptSent(msg promptSentMsg) {
	m.release(msg.key) // (its row free again)
	if msg.err == nil {
		if msg.queued != nil { // (its agent's state as it went, the rows' maybe behind)
			for i := range m.pending[msg.session] {
				if p := &m.pending[msg.session][i]; p.id == msg.id {
					p.queued = *msg.queued
				}
			}
		}
		m.say("Sent to the agent")
		return
	}
	// Not sent: its turn pending gone (its own: another may be on its way
	// meanwhile), the prompt kept as a draft (one kept since: after it)
	m.pending[msg.session] = slices.DeleteFunc(m.pending[msg.session], func(p pendingPrompt) bool { return p.id == msg.id })
	d := msg.draft
	if a := m.inlineOn(m.selected()); a != nil && a.session == msg.session { // (open: in it, what's typed so far after)
		d = joinDrafts(d, promptDraft{a.input.Value(), a.images})
		a.input.SetValue(d.Text)
		a.images = d.Images
	} else if since, ok := m.drafts[msg.session]; ok {
		d = joinDrafts(d, since)
	}
	m.keepDraft(msg.session, d)
	m.warn("Not sent to the agent: %s (kept as a draft, i to send it again)", msg.err.Error())
}

// joinDrafts: a's then b's, a blank line between; b's images numbered
// after a's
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

// promptsRead: prompts more read from session's transcript: each, the
// one pending it is (its text, taken since it was sent: an older one the
// same, read again, isn't), gone, in whatever order they went (one taken
// mid-turn, before those before it). One typed in its terminal: none of
// those; several sent as one (queued together): each of those it's made of
func (m *model) promptsRead(session string, read []readPrompt) {
	p := m.pending[session]
	for _, r := range read {
		text := samePrompt(r.text)
		since := func(q pendingPrompt) bool { return r.at.IsZero() || q.at.IsZero() || r.at.After(q.at.Add(-sendSlack)) }
		if i := slices.IndexFunc(p, func(q pendingPrompt) bool { return samePrompt(q.text) == text && since(q) }); i >= 0 {
			p = slices.Delete(p, i, i+1)
			continue
		}
		// Several queued together, sent as one: those in it, if all of it
		// (one typed in its terminal, holding one's words: none)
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

// samePrompt: a prompt's text, as compared sent and read: its images'
// marks out (numbered anew in its terminal), its spaces as one
func samePrompt(s string) string {
	return strings.Join(strings.Fields(imageRef.ReplaceAllString(s, "")), " ")
}

// inlineOn: the inline prompt, when it's r's (nil: none, or another row's)
func (m *model) inlineOn(r *board.Row) *ask {
	if a := m.ask; a != nil && a.pane && r != nil && a.row == r.Key {
		return a
	}
	return nil
}

// agentBox: r's Agent tab's input box, unfocused (i focuses it, see
// openInline): its draft in full, muted, else what i does; its agent
// gone, why nothing goes. None: no session, or a request pending (its
// card in its place, see agentFoot)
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
		return m.contextEdge(cardBox([]string{faint.Render(gAgents + "  ")}, width), r.Session, width, cardLine) // (i writes there: no telling)
	}
	glyph, edge := gAgents+"  ", cardLine                // (as the open box's prompt, see setBash)
	if cmd, bash := strings.CutPrefix(text, "!"); bash { // (a shell command's: as its mode shows it, see setBash)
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

// promptCard: the inline prompt's card, width wide: its input, as tall
// as what it holds (see fit)
func (m *model) promptCard(a *ask, width int) []string {
	a.input.SetWidth(max(width-4, 1))
	a.fit()
	a.input.Cursor.Style = plain().Transform(markCursor)
	if a.input.Value() == "" { // (the cursor on the placeholder's first letter: muted as it)
		a.input.Cursor.Style = dim.Transform(markCursor)
	}
	if a.bash {
		return m.contextEdge(cardBoxIn(a.inputLines(), width, accent), a.session, width, accent)
	}
	return m.contextEdge(cardBox(a.inputLines(), width), a.session, width, cardLine)
}

// promptPop: the skills the inline prompt lists, a card width wide (none
// listed: nothing), drawn over the transcript right above it
func (m *model) promptPop(a *ask, width int) []string {
	lines := a.skillLines(max(width-4, 1))
	if len(lines) == 0 {
		return nil
	}
	return cardBox(lines, width)
}

// overPop: content, pop drawn over its last lines (content shorter: blank
// lines over it, room at most)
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

// sending: the last of session's prompts pending sent, not queued (its
// place among them; -1: none), the one its agent works on
func (m *model) sending(session string) int {
	at := -1
	for i, p := range m.pending[session] {
		if !p.queued {
			at = i
		}
	}
	return at
}

// promptTail: under session's transcript, the prompts sent it pending
// (faint, as a turn to come: sending, queued), each a card (its draft:
// in its box, see agentBox). working: its agent at work on the
// one sending (see sending): Thinking on its bottom left, as agentTab's
// last card's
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
		if strings.HasPrefix(p.text, "! ") { // (a shell command's: its ! enough)
			lead = ""
		}
		lines := wrap(lead+p.text, inner, faint)
		state := "sending"
		if p.queued {
			state = gPromptQueued + " queued"
		}
		// Its state on its top border (no lines of its own)
		card := cardBox(lines, width)
		if i == on {
			card = m.workingCard(lines, m.thinkingLabel(p.at), width)
		}
		card[0] = cardLabel(state, width, cardLine)
		out = append(out, card...)
	}
	return out
}

// cardLabel: a card's top border (width wide, edge its style), label on
// it, muted
func cardLabel(label string, width int, edge lipgloss.Style) string {
	label = " " + label + " "
	return edge.Render("╭─") + dim.Render(label) + edge.Render(strings.Repeat("─", max(width-3-w(label), 0))+"╮")
}

// drafted: whether r's agent has a prompt kept for it
func (m *model) drafted(r *board.Row) bool {
	_, ok := m.drafts[r.Session]
	return ok && r.Session != ""
}

// Drafts: kept in memory, and (draftsDir set) on disk, a file each
// session's (JSON), so that quitting deck keeps them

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

// draftsDir: where drafts are kept: deck's state, drafts/<session>
func draftsDir() string {
	return filepath.Join(source.StateHome(), "deck", "drafts")
}

// loadDrafts: the drafts kept in dir, those of agents gone (no state file
// of theirs) dropped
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
