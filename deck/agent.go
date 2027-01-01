package main

import (
	"deck/glyphs"
	"deck/source"
	"deck/theme"
	"deck/transcript"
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
	"github.com/charmbracelet/lipgloss"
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
	view                  turnsView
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
	if n == 0 || len(turn) < n || len(log.lastCard) != n+2 || strings.Contains(log.last[n-1], cardCell) {
		return cardBox(turn, width)
	}
	if len(turn) == n {
		return slices.Clone(log.lastCard)
	}
	return append(slices.Clone(log.lastCard[:n+1]), cardBox(slices.Clone(turn[n:]), width)[1:]...)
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
		return cardBox(live, width)
	case len(log.entries) == 0 && len(live) > 0:
		return m.workingCard(live, m.thinkingLabel(log.asked, log.spent.Tokens), width)
	case log.waiting, len(log.entries) == 0:
		if typing { // the prompt's card alone
			return nil
		}
		return emptyCard(gAgentSilent, "Nothing said yet", width)
	}
	view := turnsView{open: m.toolsOpen, first: log.first, asked: log.asked}
	if r := m.selected(); r != nil && r.Session == session && m.shownTab() == tabAgent {
		view.midway = r.Agent == "attention"
		view.whole, view.marked = m.searchOpen(), m.searchesAgent(session) && m.search.searching() != ""
	}
	if log.width != width || log.view != view || log.paints != m.paints {
		log.lines, log.last, log.lastCard = renderTurns(log.entries, width, view)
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
	return thinking + " · " + tookLabel(d, tokens)
}

func tookLabel(d time.Duration, tokens int) string {
	label := spelled(d)
	if tokens > 0 {
		count := tokenCount(int64(tokens))
		if tokens >= 1000 && tokens < 999_500 { // a decimal: seen to grow
			count = fmt.Sprintf("%.1fk", float64(tokens)/1000)
		}
		label += " · " + count + " tokens"
	}
	return label
}

// spelled: as Claude Code tells its turns: "42s", "1m 5s", "1h 2m 5s".
func spelled(d time.Duration) string {
	return strings.NewReplacer("h", "h ", "m", "m ").Replace(d.Truncate(time.Second).String())
}

const starting = gAgentSpawning + " Starting its agent"

const cancelHint = " · ctrl+c to cancel"

// workingCard: its label on the bottom left, all that glows; too
// narrow for it all: its tokens, then its time left out.
func (m *model) workingCard(lines []string, label string, width int) []string {
	return m.working(cardBox(lines, width), label, width)
}

// working: card's foot replaced
func (m *model) working(card []string, label string, width int) []string {
	room := width - 5
	label = fitting(label, room)
	hint := ""
	if m.canInterrupt() && !m.boxOpen() && ui.Width(label+cancelHint) <= room {
		hint = cancelHint
	}
	m.pulse = pulse{label, hint, m.pulsed(label, hint)}
	card[len(card)-1] = cardFoot(m.pulse.drawn, width)
	return card
}

// fitting: label without its last parts, as long as it's too wide
func fitting(label string, room int) string {
	for i := strings.LastIndex(label, " · "); i > 0 && ui.Width(label) > room; i = strings.LastIndex(label, " · ") {
		label = label[:i]
	}
	return label
}

func cardFoot(label string, width int) string {
	return theme.CardLine.Render("╰─ ") + label + theme.CardLine.Render(" "+strings.Repeat("─", max(width-5-ui.Width(label), 0))+"╯")
}

func renderTurns(entries []transcript.Entry, width int, view turnsView) (cards, last, lastCard []string) {
	turns, took := turnsIn(entries, max(width-4, 1), view), turnsTook(entries, view.asked)
	took = took[len(took)-len(turns):] // what came before the first prompt may have no card
	if view.midway && len(took) > 0 {
		took[len(took)-1] = ""
	}
	for i, turn := range turns {
		if i == len(turns)-1 {
			last = slices.Clone(turn) // cardBox pads them in place
		}
		card := cardBox(turn, width)
		if label := fitting(took[i], width-5); label != "" && ui.Width(label) <= width-5 {
			card[len(card)-1] = cardFoot(theme.Dim.Render(label), width)
		}
		if i == len(turns)-1 {
			return cards, last, card
		}
		cards = append(cards, card...)
	}
	return cards, nil, nil
}

// turnsTook: how long each turn took, and its tokens, to the last thing that
// came of it. "": nothing did, or not known. asked: when the last one's prompt
// was taken, gone from entries maybe. Its wait for what it ran in the
// background, its answer given, left out
func turnsTook(entries []transcript.Entry, asked time.Time) []string {
	var out []string
	var from, to time.Time
	var idle time.Duration
	tokens := 0
	end := func() {
		label := ""
		if !from.IsZero() && to.After(from) {
			label = tookLabel(to.Sub(from)-idle, tokens)
		}
		out = append(out, label)
	}
	for i, e := range entries {
		switch e.Kind {
		case transcript.Prompt:
			if i > 0 {
				end()
			}
			from, to, tokens, idle = e.At, time.Time{}, 0, 0
		case transcript.Text, transcript.Tool, transcript.Result, transcript.Interrupted:
			if !to.IsZero() && e.Woken.After(to) {
				idle += e.Woken.Sub(to)
			}
			to, tokens = e.At, e.Tokens
		}
	}
	if len(entries) > 0 {
		if from.IsZero() {
			from = asked
		}
		end()
	}
	return out
}

// turnsIn: a turn's card as Claude Code shows it, roughly. What came before
// a prompt gets a card of its own.
func turnsIn(entries []transcript.Entry, width int, view turnsView) [][]string {
	open := view.open
	var out []string
	var starts []int
	hang := func(first, rest string, lines []string) {
		for i, l := range lines {
			lead := rest
			if i == 0 {
				lead = first
			}
			out = append(out, lead+l)
		}
	}
	// [start, end) ranges in out: the last prompt's answers (kept), the tools
	// since (calls), earlier prompts' answers (said). The rest is faint.
	var kept, calls, said [][2]int
	var runs map[int]int
	var runAt [][2]int
	if view.marked || view.whole != "" {
		runs = foldRuns(entries)
	}
	runEnds := map[int]int{}
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if i == 0 || e.Kind == transcript.Prompt {
			starts = append(starts, len(out))
		}
		start := len(out)
		if n := len(runAt); n > 0 && i >= runs[runAt[n-1][0]] {
			if _, ended := runEnds[runAt[n-1][0]]; !ended {
				runEnds[runAt[n-1][0]] = start
			}
		}
		if end, ok := runs[i]; ok {
			runAt = append(runAt, [2]int{i, start})
			if runID(view.first+i) == view.whole {
				out = append(out, runWhole(entries[i:end], width)...)
				calls = append(calls, [2]int{start, len(out)})
				i = end - 1
				continue
			}
		}
		// Tools in a row are told in one line, as Claude Code folds them.
		if e.Kind == transcript.Tool && !open {
			end := i
			for end < len(entries) && (entries[end].Kind == transcript.Tool || entries[end].Kind == transcript.Result) {
				end++
			}
			if line, failed := toolsSummary(entries[i:end]); line != "" {
				if failed > 0 {
					failed := theme.Red.Render(fmt.Sprintf(", %d failed", failed)) + hintTools()
					line = ui.Cut(line, max(width-2-ui.Width(failed), 1)) + failed
				}
				out = append(out, theme.Green.Render(glyphs.Bullet+" ")+ui.Cut(line, max(width-2, 1)), "")
				calls = append(calls, [2]int{start, len(out)})
				i = end - 1
				continue
			}
		}
		switch e.Kind {
		case transcript.Prompt:
			said := ui.WrapCopied(e.Text, width-2, theme.Bold)
			if transcript.Cancelled(entries, i) {
				said = cancelledAfter(said, width-2, theme.Bold)
			}
			hang(theme.Bold.Render(gPrompt+" "), "  ", said)
			out = append(out, cardRule)
		case transcript.Text:
			hang(theme.Plain().Render(glyphs.Bullet+" "), "  ", ui.MarkdownCopied(e.Text, width-2, theme.Plain()))
			out = append(out, "")
		case transcript.Output:
			for _, l := range foldLines(e.Text, outputLines, open) {
				out = append(out, ui.WrapCopied("  "+l, width, theme.Dim)...)
			}
			out = append(out, "")
		case transcript.Tool:
			tied := toolTied(entries, i)
			if open {
				out = append(out, openTool(e, tied, width)...)
				break
			}
			head := toolLead(tied) + theme.Bold.Render(e.Name)
			if e.Text != "" {
				head += " " + ui.CutCopied(e.Text, max(width-ui.Width(head)-1, 1), theme.Dim)
			}
			out = append(out, head)
		case transcript.Result:
			style := theme.Dim
			if e.Error {
				style = theme.Red
			}
			lead, rest := resultLead(entries, i)
			if open {
				var lines []string
				for _, l := range foldLines(e.Text, resultLines, e.Error) {
					if e.Error {
						lines = append(lines, ui.WrapCopied(l, max(width-3, 1), style)...)
					} else {
						lines = append(lines, ui.CutCopied(l, max(width-3, 1), style))
					}
				}
				hang(lead, rest, lines)
				out = append(out, resultGap(entries, i))
				break
			}
			first, _, _ := strings.Cut(strings.ReplaceAll(e.Text, "\t", "  "), "\n")
			if first == "" {
				first = "(nothing)"
			}
			out = append(out, lead+ui.CutCopied(first, max(width-3, 1), style))
			if e.Lines > 1 {
				out = append(out, rest+theme.Dim.Render(fmt.Sprintf("… +%d lines", e.Lines-1))+hintTools())
			}
			out = append(out, resultGap(entries, i))
		case transcript.Compacted:
			out = append(out, theme.Dim.Render("— the context got compacted here —"), "")
		}
		if e.Kind == transcript.Prompt || e.Kind == transcript.Text {
			said = append(said, [2]int{start, len(out)})
		}
		switch e.Kind {
		case transcript.Prompt:
			kept, calls = [][2]int{{start, len(out)}}, nil
		case transcript.Text, transcript.Output:
			kept = append(kept, [2]int{start, len(out)})
		case transcript.Tool:
			calls = append(calls, [2]int{start, len(out)})
		}
	}
	draw := make([]func(string) string, len(out))
	drawn := func(ranges [][2]int, as func(string) string) {
		for _, r := range ranges {
			for j := r[0]; j < r[1]; j++ {
				draw[j] = as
			}
		}
	}
	drawn(said, func(s string) string { return toned(s, theme.Past) })
	drawn(calls, softened)
	drawn(kept, func(s string) string { return s })
	for j := range out {
		switch {
		case out[j] == "" || out[j] == cardRule:
		case draw[j] != nil:
			out[j] = draw[j](out[j])
		default:
			out[j] = faint(out[j])
		}
	}
	if view.marked {
		for _, r := range runAt {
			end, ok := runEnds[r[0]]
			if !ok {
				end = len(out)
			}
			for j := r[1]; j < end; j++ {
				if out[j] != "" {
					out[j] = markFold(runID(view.first+r[0]), out[j])
				}
			}
		}
	}
	// turns: a prompt not answered yet has no rule under it.
	var turns [][]string
	for k, from := range starts {
		to := len(out)
		if k+1 < len(starts) {
			to = starts[k+1]
		}
		turn := ui.TrimBlank(out[from:to:to])
		if len(turn) > 0 && turn[len(turn)-1] == cardRule {
			turn = turn[:len(turn)-1]
		}
		for j := 0; j+1 < len(turn); j++ {
			if turn[j] == cardRule && turn[j+1] == "" {
				turn = append(turn[:j+1:j+1], ui.TrimBlank(turn[j+1:])...)
				break
			}
		}
		if len(turn) > 0 {
			turns = append(turns, turn)
		}
	}
	return turns
}

// cancelled: told after a prompt whose turn was stopped, on its card.
const cancelled = " · " + cancelledAlone

// cancelledAlone: no room after the prompt: on a line of its own.
const cancelledAlone = "cancelled"

// cancelledAfter: cancelled, dimmed after the last word, or under it when no
// room.
func cancelledAfter(lines []string, width int, style lipgloss.Style) []string {
	n := len(lines) - 1
	last := strings.TrimRight(ansi.Strip(lines[n]), " ")
	if ui.Width(last)+ui.Width(cancelled) > width {
		return append(lines[:n+1:n+1], ui.MarkCopy(ui.CopyEnd, "")+theme.Dim.Render(ui.Cut(cancelledAlone, width)))
	}
	mark := ""
	if end := strings.Index(lines[n], ui.CopyMarkEnd); strings.HasPrefix(lines[n], ui.CopyMark) {
		mark = lines[n][:end+len(ui.CopyMarkEnd)]
	}
	return append(lines[:n:n], mark+style.Render(last)+ui.MarkCopy(ui.CopyEnd, "")+theme.Dim.Render(cancelled))
}

func promptAlone(turn []string) bool {
	return len(turn) > 0 && strings.HasPrefix(ansi.Strip(turn[0]), gPrompt+" ") && !slices.Contains(turn, cardRule)
}

// faint: a styled line, faint again after each reset.
func faint(s string) string {
	return "\x1b[2m" + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0;2m") + "\x1b[0m"
}

// softened: soft throughout, its colors kept; faint without a theme.
func softened(s string) string {
	if colorOn(theme.Soft) == "" {
		return faint(s)
	}
	dot := ""
	for _, lead := range []string{glyphs.Bullet + " ", glyphs.BulletTie + " ", glyphs.LinkLast + " ", glyphs.LinkTee + " ", ui.ToolBar} {
		if rest, ok := strings.CutPrefix(s, theme.Green.Render(lead)); ok {
			dot, s = theme.Green.Faint(true).Render(lead), rest
			break
		}
	}
	return dot + toned(strings.ReplaceAll(s, "\x1b[2m", ""), theme.Soft)
}

// colorOn: what sets style's color; "" for none, no theme.
func colorOn(style lipgloss.Style) string {
	if style.GetFaint() {
		return ""
	}
	on, _, _ := strings.Cut(style.Render("x"), "x")
	return on
}

// toned: style's color where the line has none of its own, dimmed parts
// still dimmed; faint without a theme.
func toned(s string, style lipgloss.Style) string {
	on := colorOn(style)
	if on == "" {
		return faint(s)
	}
	return on + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on) + "\x1b[0m"
}

type toolVerb struct{ verb, one, many string }

var toolVerbs = map[string]toolVerb{
	"Bash":         {"ran", "command", "commands"},
	"Read":         {"read", "file", "files"},
	"Edit":         {"edited", "file", "files"},
	"MultiEdit":    {"edited", "file", "files"},
	"Write":        {"wrote", "file", "files"},
	"NotebookEdit": {"edited", "notebook", "notebooks"},
	"Grep":         {"searched for", "pattern", "patterns"},
	"Glob":         {"searched for", "pattern", "patterns"},
	"WebFetch":     {"fetched", "page", "pages"},
	"WebSearch":    {"searched the web", "time", "times"},
	"Task":         {"ran", "agent", "agents"},
	"Agent":        {"ran", "agent", "agents"},
}

// toolsSummary: the line as Claude Code folds them, "Ran 3 commands, read 2
// files", and how many failed; "" for fewer than two tools.
func toolsSummary(run []transcript.Entry) (line string, failed int) {
	var order []toolVerb
	counts := map[toolVerb]int{}
	tools := 0
	for _, e := range run {
		switch e.Kind {
		case transcript.Tool:
			tools++
			v, ok := toolVerbs[e.Name]
			if !ok {
				v = toolVerb{"used", "tool", "tools"}
			}
			if counts[v] == 0 {
				order = append(order, v)
			}
			counts[v]++
		case transcript.Result:
			if e.Error {
				failed++
			}
		}
	}
	if tools < 2 {
		return "", 0
	}
	var parts []string
	for _, v := range order {
		noun := v.many
		if counts[v] == 1 {
			noun = v.one
		}
		parts = append(parts, fmt.Sprintf("%s %d %s", v.verb, counts[v], noun))
	}
	line = strings.Join(parts, ", ")
	return strings.ToUpper(line[:1]) + line[1:], failed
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
		if (dir < 0 || i > start) && strings.HasPrefix(ansi.Strip(content[i]), "╭") && opensPrompt(content[i+1]) {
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

// pinnedPromptLines: lines of a pinned prompt shown; the last one ends with
// … past them.
const pinnedPromptLines = 3

// stickyPrompt: pins the topmost card's prompt once it's scrolled out of
// sight (its card too tall for the window): at most pinnedPromptLines of it.
//
// pinned: which lines its first rows are of (-1: none's)
func stickyPrompt(full []string, start int, lines []string, width int) (out []string, pinned []int) {
	top, bottom, ok := stickyCard(full, start)
	if !ok || !opensPrompt(full[top+1]) {
		return lines, nil
	}
	rule := top + 1
	var prompt []string
	pinned = []int{-1}
	for ; rule < bottom && !strings.HasPrefix(ansi.Strip(full[rule]), "├"); rule++ {
		if strings.Trim(ansi.Strip(full[rule]), "│ ") != "" {
			prompt, pinned = append(prompt, full[rule]), append(pinned, rule)
		}
	}
	if rule == bottom {
		return lines, nil
	}
	if len(prompt) > pinnedPromptLines {
		text := func(l string) string { return strings.TrimRight(strings.Trim(ansi.Strip(l), "│"), " ") }
		tail, last := "", text(prompt[len(prompt)-1])
		if strings.HasSuffix(last, cancelled) || strings.TrimSpace(last) == cancelledAlone {
			tail = theme.Dim.Render(cancelled)
		}
		cutLine := prompt[pinnedPromptLines-1]
		inner := max(width-2, 1)
		keep := min(ui.Width(text(cutLine)), max(inner-2-ui.Width(tail), 0))
		prompt = append(prompt[:pinnedPromptLines-1:pinnedPromptLines-1],
			theme.CardLine.Render("│")+ui.Pad(ansi.Truncate(ansi.Cut(cutLine, 1, 1+inner), keep+1, "…")+tail, inner)+theme.CardLine.Render("│"))
	}
	head := len(prompt) + 2
	if start+head <= rule { // a long one's last lines in sight still
		return lines, nil
	}
	if start+head >= bottom || len(lines)-b2i(start+len(lines) < len(full)) <= head {
		return lines, nil
	}
	out = append([]string{dashed("╭", "╮", hidden("↑", start), width)}, prompt...)
	return append(append(out, full[rule]), lines[head:]...), append(pinned[:len(prompt)+1:len(prompt)+1], -1)
}

// opensPrompt: a card's first line, of a prompt of mine, waiting maybe
func opensPrompt(line string) bool {
	l := ansi.Strip(line)
	return strings.HasPrefix(l, "│ "+gPrompt+" ") || strings.HasPrefix(l, "│ "+gPromptQueued+" ")
}
