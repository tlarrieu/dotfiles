package main

import (
	"deck/source"
	"deck/theme"
	"deck/transcript"
	"deck/turns"
	"deck/ui"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Read off the program's goroutine. Claude Code writes a block once whole.

type agentLog struct {
	size    int64
	mod     time.Time
	path    string
	end     int64 // where its last line read ends
	entries []transcript.Entry
	err     string
	waiting bool              // not written yet: Claude Code writes it on its first prompt
	static  bool              // the demo's: never read
	typed   []string          // my prompts to it, a script's aside, the oldest first
	asked   time.Time         // when its latest prompt was taken (zero: not said), kept past its entries
	spent   transcript.Spent  // since that prompt
	retry   *transcript.Entry // its request failed, being tried again; nothing come since

	// Rendered for this width: rendering it all each frame is too slow.
	lines, last, lastCard []string
	width                 int // 0: not rendered yet
	view                  turns.View
	paints                int // the model's then: colors, images come since

	// For the search: the entries let go of since, and the runs' texts and
	// lengths, by their first entry.
	whole  bool
	first  int
	texts  map[int]runText
	runsOf map[int]int
	runsIn int
}

type transcriptMsg struct {
	session  string
	size     int64
	mod      time.Time
	path     string
	end      int64
	entries  []transcript.Entry
	appended bool         // entries: those after the ones kept (else all of them)
	whole    bool         // all of the transcript read, none let go of; kept as it was when appended
	prompts  []readPrompt // the prompts in all of what was read (entries: its last keepEntries)
	typed    []string
	err      string
	retry    *transcript.Entry
	spent    transcript.Spent
	waiting  bool
	request  *agentRequest   // what it asks of me, pending
	crew     transcript.Crew // its subagents, its background work
}

const keepEntries = 400

const pollEvery = 300 * time.Millisecond

const pollFailed = 5 * time.Second

type pollMsg struct{}

func whereTranscript(session string) (path, harness string) {
	a := source.ReadAgent(session)
	return a.Get("transcript"), a.Get("harness")
}

func (m *model) pollTranscript() tea.Cmd {
	r := m.selected()
	if !m.detailShown() || r == nil || r.Session == "" || m.where == nil {
		return nil
	}
	if !agentSide(m.shownTab()) {
		return nil
	}
	session := r.Session
	log := m.logs[session]
	if log != nil && log.static || m.reading[session] || m.pollArmed {
		return nil
	}
	var size, end int64
	var mod time.Time
	var was string
	var spent transcript.Spent
	if log != nil { // read here: the log's the loop's, not the read's
		size, mod, was, end, spent = log.size, log.mod, log.path, log.end, log.spent
	}
	m.reading[session] = true
	where, crews := m.where, m.crewsFor(session)
	all := m.searchesAgent(session) || m.older == session
	more := all && (log == nil || !log.whole)
	return func() tea.Msg {
		path, harness := where(session)
		msg := transcriptMsg{session: session, size: size, mod: mod, request: readRequest(session)}
		switch {
		case path == "" || path == "-":
			msg.err = "Its transcript is unknown"
			return msg
		case harness != "claude":
			msg.err = fmt.Sprintf("Can't read %s's transcripts", harness)
			return msg
		}
		msg.crew = crews.Read(path, runSince(source.ReadAgent(session).Get("pid"))) // whatever its own transcript: theirs grow the while
		st, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) && (log == nil || len(log.entries) == 0) {
			// Not written yet, nothing said: not an error. Gone after it was
			// read: an error.
			if log != nil && log.waiting && path == was {
				msg.size = -1 // unchanged
			} else {
				msg.path, msg.waiting = path, true
			}
			return msg
		}
		if err != nil {
			msg.err = err.Error()
			return msg
		}
		if log != nil && path == was && st.Size() == size && st.ModTime().Equal(mod) && !more {
			msg.entries = nil
			msg.size = -1
			return msg
		}
		if path != was {
			end = 0
		}
		var entries []transcript.Entry
		appended := false
		if more {
			entries, end, err = transcript.ReadAll(path)
			msg.whole = true
		} else {
			entries, end, appended, err = transcript.Read(path, end)
			msg.whole = st.Size() <= transcript.Tail
		}
		if err != nil {
			msg.err = err.Error()
			return msg
		}
		if !appended {
			spent = transcript.Spent{}
		}
		entries, msg.spent = transcript.Spending(entries, spent)
		entries, msg.retry = transcript.Retrying(entries)
		if msg.retry == nil && len(entries) == 0 && appended && log != nil { // nothing told since: as it was
			msg.retry = log.retry
		}
		msg.prompts = promptTexts(entries) // before the cut to keepEntries: a prompt pending in those too
		if len(entries) > keepEntries && !all {
			entries, msg.whole = entries[len(entries)-keepEntries:], false
		}
		if len(msg.prompts) > 0 {
			told := source.TaskPrompts()
			msg.typed = typedPrompts(msg.prompts, told)
			taskPrompts(entries, told) // a script's: what they stand for
		}
		msg.size, msg.mod, msg.path, msg.end, msg.entries, msg.appended = st.Size(), st.ModTime(), path, end, entries, appended
		return msg
	}
}

// gotTranscript: checks again in a moment, unless the Agent tab went: a
// clock or a key starts it then.
func (m *model) gotTranscript(msg transcriptMsg) tea.Cmd {
	delete(m.reading, msg.session)
	if m.live == nil || m.live.session != msg.session { // the daemon's: told by it
		m.gotRequest(msg.session, msg.request)
	}
	m.pollArmed = true
	m.crews[msg.session] = msg.crew
	every := pollEvery
	if msg.err != "" { // unknown, gone, another harness's: not every 300ms
		every = pollFailed
	}
	next := tea.Tick(every, func(time.Time) tea.Msg { return pollMsg{} })
	if msg.err == "" {
		m.liveRead(msg.session, msg.entries)
	}
	if msg.size == -1 {
		return next
	}
	if msg.waiting {
		m.logs[msg.session] = &agentLog{waiting: true, path: msg.path}
		return next
	}
	if m.older == msg.session {
		m.older = ""
	}
	log := m.logs[msg.session]
	if log == nil {
		log = &agentLog{}
		m.logs[msg.session] = log
	}
	log.retry = msg.retry
	if msg.err == "" {
		log.spent = msg.spent
	}
	if msg.err == "" && msg.appended && len(msg.entries) == 0 { // half a line more: its render holds
		log.size, log.mod, log.end = msg.size, msg.mod, msg.end
		return next
	}
	log.err, log.waiting = msg.err, false
	if msg.err == "" {
		m.promptsRead(msg.session, msg.prompts)
		if n := len(msg.prompts); n > 0 {
			log.asked = msg.prompts[n-1].at
		} else if !msg.appended { // another transcript, rewritten: none in it
			log.asked = time.Time{}
		}
		if msg.appended {
			msg.typed = append(slices.Clip(log.typed), msg.typed...)
		}
		log.typed = msg.typed
		entries := msg.entries
		if msg.appended {
			entries = append(slices.Clip(log.entries), entries...)
			if r := m.selected(); len(m.searchersOf(msg.session)) == 0 && !m.dragging() && (m.scroll <= 0 || r == nil || r.Session != msg.session) { // scrolled up in it: none gone from over what I read; searched: all of it
				if gone := max(len(entries)-keepEntries, 0); gone > 0 {
					entries, log.whole, log.texts = entries[gone:], false, nil
					log.first += gone
				}
			}
		} else {
			if msg.whole && !log.whole && len(log.entries) > 0 { // what came before those there, over them
				delete(m.tails, msg.session)
				for _, s := range m.searchersOf(msg.session) {
					s.loaded = true
				}
			}
			log.whole, log.first, log.texts = msg.whole, 0, nil
		}
		log.runsOf = nil
		log.size, log.mod, log.path, log.end, log.entries = msg.size, msg.mod, msg.path, msg.end, entries
	}
	log.width = 0
	return next
}

func (m *model) agentBusy() bool {
	r := m.selected()
	if !m.detailShown() || m.shownTab() != tabAgent || r == nil {
		return false
	}
	return r.Session != "" && m.logs[r.Session] == nil
}

// toggleTools: folded to a line, or each call whole, what an edit changes, what
// it returned (its first lines; a failure whole)
func (m *model) toggleTools() {
	m.toolsOpen = !m.toolsOpen
	m.search.open = "" // the run it unfolded: as the others
}

func unspawnedTab(why string, width int) []string {
	out := []string{"", theme.Red.Render(gAgentSpawning+" ") + " " + theme.Bold.Render("No agent started"), ""}
	if r, n := utf8.DecodeRuneInString(why); r != utf8.RuneError {
		why = string(unicode.ToUpper(r)) + why[n:] // agent-pr's, mid-sentence: "could not fetch…"
	}
	out = append(out, ui.Wrap(why, width, theme.Red)...)
	return append(out, "", theme.Dim.Render("x: dismiss  f: try again"))
}

// box: turn's card, its last one's first lines as boxed already: a long turn's
// are thousands, asked for each word it writes
func (log *agentLog) box(turn []string, width int) []string {
	n := len(log.last)
	if n == 0 || len(turn) < n || len(log.lastCard) != n+2 || strings.Contains(log.last[n-1], ui.CardCell) {
		return ui.CardBox(turn, width)
	}
	if len(turn) == n {
		return slices.Clone(log.lastCard)
	}
	return append(slices.Clone(log.lastCard[:n+1]), ui.CardBox(slices.Clone(turn[n:]), width)[1:]...)
}

// agentTab: oldest first.
func (m *model) agentTab(session string, running, typing bool, width int) []string {
	log := m.logs[session]
	live := m.liveLines(session, max(width-4, 1))
	switch {
	case log == nil:
		return underCard([]string{m.spin.View() + theme.Blue.Render("reading its transcript")}, width)
	case log.err != "":
		return underCard(ui.Wrap(log.err, width-4, theme.Red), width)
	case len(log.entries) == 0 && len(live) > 0 && !running: // why its turn failed, say
		return ui.CardBox(live, width)
	case len(log.entries) == 0 && len(live) > 0:
		return m.workingCard(live, m.thinkingLabel(log.asked, log.spent.Tokens), width)
	case log.waiting, len(log.entries) == 0:
		if typing { // the prompt's card alone
			return nil
		}
		return ui.EmptyCard(gAgentSilent, "Nothing said yet", width)
	}
	view := turns.View{Open: m.toolsOpen, First: log.first, Asked: log.asked}
	if r := m.selected(); r != nil && r.Session == session && m.shownTab() == tabAgent {
		view.Midway = r.Agent == "attention"
		view.Whole, view.Marked = m.searchOpen(), m.searchesAgent(session) && m.search.Searching() != ""
	}
	if log.width != width || log.view != view || log.paints != m.paints {
		log.lines, log.last, log.lastCard = turns.Draw(log.entries, width, view)
		log.width, log.view, log.paints = width, view, m.paints
	}
	last := log.lastCard
	if turn := withLive(log.last, live); running && len(turn) > 0 {
		label := m.thinkingLabel(log.asked, log.spent.Tokens)
		if e := m.retrying(session); e != nil { // under what it said
			turn = withLive(turn, ui.Wrap(e.Text, max(width-4, 1), theme.Red))
			label = gThinking + " Retrying, " + e.Name
		}
		last = m.working(log.box(turn, width), label, width)
	} else if len(live) > 0 {
		last = log.box(turn, width)
		last[len(last)-1] = log.lastCard[len(log.lastCard)-1]
	}
	if m.cutShort(session) {
		said := "What came before isn't shown: scroll up to read it"
		if m.older == session {
			said = "Reading what came before…"
		}
		return slices.Concat([]string{theme.Dim.Render(ui.Cut(said, width))}, log.lines, last)
	}
	return append(log.lines[:len(log.lines):len(log.lines)], last...)
}

// cutShort: only its transcript's end was read, or kept. Searched: all of it
// is on its way, the search tells
func (m *model) cutShort(session string) bool {
	log := m.logs[session]
	return log != nil && log.path != "" && len(log.entries) > 0 && !log.whole && !log.waiting && log.err == "" && !m.searchesAgent(session)
}

// retryLate: how long past its due time a retried request still counts as
// retrying.
const retryLate = 15 * time.Second

// retrying: its failed request, being tried again; nil when none, or its
// answer is coming in.
func (m *model) retrying(session string) *transcript.Entry {
	log := m.logs[session]
	if log == nil || log.retry == nil || m.now.Sub(log.retry.At) > retryLate {
		return nil
	}
	if l := m.live; l != nil && l.session == session && saidText(l.partial) != "" {
		return nil
	}
	return log.retry
}

const thinking = gThinking + " Thinking"

// thinkingShort: before this, thinking shows no duration, no tokens.
const thinkingShort = 10 * time.Second

// thinkingLabel: since is when its prompt was taken (zero: not known, nor
// the tokens since then).
func (m *model) thinkingLabel(since time.Time, tokens int) string {
	d := m.now.Sub(since)
	if since.IsZero() || d < thinkingShort {
		return thinking
	}
	return thinking + " · " + turns.Took(d, tokens)
}

const starting = gAgentSpawning + " Starting its agent"

const cancelHint = " · ctrl+c to cancel"

// workingCard: its label on the bottom left, all that glows; too
// narrow for it all: its tokens, then its time left out.
func (m *model) workingCard(lines []string, label string, width int) []string {
	return m.working(ui.CardBox(lines, width), label, width)
}

// working: card's foot replaced
func (m *model) working(card []string, label string, width int) []string {
	room := width - 5
	label = ui.Fitting(label, room)
	hint := ""
	if m.canInterrupt() && !m.boxOpen() && ui.Width(label+cancelHint) <= room {
		hint = cancelHint
	}
	m.pulse = pulse{label, hint, m.pulsed(label, hint)}
	card[len(card)-1] = ui.CardFoot(m.pulse.drawn, width)
	return card
}

func promptTexts(entries []transcript.Entry) []readPrompt {
	var out []readPrompt
	for _, e := range entries {
		if e.Kind == transcript.Prompt {
			out = append(out, readPrompt{e.Text, e.At})
		}
	}
	return out
}

// typedPrompts: texts of the prompts a script did not send.
func typedPrompts(prompts []readPrompt, told map[string]string) []string {
	var out []string
	for _, p := range prompts {
		if told[source.PromptKey(p.text)] == "" {
			out = append(out, p.text)
		}
	}
	return out
}

// taskPrompts: the prompts a script sent (agent-pr's tasks) become what they
// stand for, not their text.
func taskPrompts(entries []transcript.Entry, told map[string]string) {
	for i, e := range entries {
		if e.Kind == transcript.Prompt {
			entries[i].Text = taskPrompt(e.Text, told)
		}
	}
}

func taskPrompt(prompt string, told map[string]string) string {
	if label := told[source.PromptKey(prompt)]; label != "" {
		return label
	}
	return prompt
}

// landPrompt: the next prompt's card atop the window, or the previous one's
// (the one scrolled into, first). Past the last, the end; before the first,
// nothing. The scroll counts from the end.
func (m *model) landPrompt(content []string, room int) {
	dir := m.promptJump
	m.promptJump = 0
	if dir == 0 {
		return
	}
	end := len(content) - room
	start := end - min(m.scroll, max(end, 0))
	to := -1
	for i := 0; i+1 < len(content); i++ {
		if dir < 0 && i >= start || dir > 0 && to >= 0 {
			break
		}
		if (dir < 0 || i > start) && strings.HasPrefix(ansi.Strip(content[i]), "╭") && turns.OpensPrompt(content[i+1]) {
			to = i
		}
	}
	switch {
	case to >= 0:
		m.scroll = max(end-to, 0)
	case dir > 0:
		m.scroll = min(m.scroll, 0)
	}
}
