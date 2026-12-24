package main

import (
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

	"deck/source"
	"deck/transcript"
)

// The Agent tab: the transcript of the agent on the row, live. Read off
// the program's goroutine (see pollTranscript), checked again every
// pollEvery while the tab shows it, read again when it changed. Claude Code
// writes a block once whole (an answer, a tool call, its result): in
// between, a spinner tells what goes on (see activity)

// agentLog: what deck read of a session's transcript
type agentLog struct {
	size    int64
	mod     time.Time
	path    string // its transcript's
	end     int64  // where its last line read ends (see transcript.Read)
	entries []transcript.Entry
	err     string
	waiting bool              // its transcript not written yet (Claude Code writes it on its first prompt)
	static  bool              // the demo's: never read
	typed   []string          // my prompts to it, a script's aside, the oldest first (see recall)
	asked   time.Time         // when its latest prompt was taken (zero: not said), were it in entries no more
	retry   *transcript.Entry // its request failed, tried again: nothing come since (see retrying)

	// Rendered, for this width (rendering it all each frame is too slow):
	// its cards but the last; the last's lines, its card (drawn anew
	// while its agent's at work, see agentTab)
	lines, last, lastCard []string
	width                 int       // (0: not rendered yet)
	view                  turnsView // as rendered

	// For the search (see searchfold.go): whether all of its transcript's
	// read, how many entries were let go of since; its runs' texts, by their
	// first entry's place; its runs, of how many entries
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
	whole    bool         // all of the transcript's read, none let go of (appended: as it was)
	prompts  []readPrompt // the prompts in all of what was read (entries: its last keepEntries)
	typed    []string     // those of them I typed (see agentLog)
	err      string
	retry    *transcript.Entry // (see agentLog)
	waiting  bool              // its transcript not there yet
	request  *agentRequest     // what it asks of me, pending (see answer.go)
	crew     transcript.Crew   // its subagents, its background work (see subagents.go, jobs.go)
}

// keepEntries: the last ones deck keeps of a transcript
const keepEntries = 400

// pollEvery: how often the Agent tab checks its transcript for news
const pollEvery = 300 * time.Millisecond

// pollFailed: how often, its transcript not read (see gotTranscript)
const pollFailed = 5 * time.Second

type pollMsg struct{}

// whereTranscript: a session's transcript, and its harness (from its
// state file, see deck/agents)
func whereTranscript(session string) (path, harness string) {
	a := source.ReadAgent(session)
	return a.Get("transcript"), a.Get("harness")
}

// pollTranscript: reads the selected row's agent's transcript, when the
// Agent tab shows it, or the Jobs tab, and the file changed since (nil
// otherwise)
func (m *model) pollTranscript() tea.Cmd {
	r := m.selected()
	if !m.detailShown() || r == nil || r.Session == "" || m.where == nil {
		return nil
	}
	if t := m.shownTab(); t != tabAgent && t != tabJobs {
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
	if log != nil { // (read here: the log's the loop's, not the read's)
		size, mod, was, end = log.size, log.mod, log.path, log.end
	}
	m.reading[session] = true
	where, crews := m.where, m.crewsFor(session)
	all := m.searchesAgent(session) // (searched: all of it)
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
		msg.crew = crews.Read(path, runSince(source.ReadAgent(session).Get("pid"))) // (whatever its own transcript: theirs grow the while)
		st, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) && (log == nil || len(log.entries) == 0) {
			// Not written yet (its harness writes it once its first prompt is
			// in): nothing said yet, not an error (one it read, gone: is)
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
			msg.entries = nil // unchanged
			msg.size = -1
			return msg
		}
		if path != was { // another transcript: read whole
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
		entries, msg.retry = transcript.Retrying(entries)
		if msg.retry == nil && len(entries) == 0 && appended && log != nil { // (nothing told since: as it was)
			msg.retry = log.retry
		}
		msg.prompts = promptTexts(entries) // (before its last ones alone: a prompt pending in those before too)
		if len(entries) > keepEntries && !all {
			entries, msg.whole = entries[len(entries)-keepEntries:], false
		}
		if len(msg.prompts) > 0 {
			told := source.TaskPrompts()
			msg.typed = typedPrompts(msg.prompts, told)
			taskPrompts(entries, told) // (a script's: what they stand for)
		}
		msg.size, msg.mod, msg.path, msg.end, msg.entries, msg.appended = st.Size(), st.ModTime(), path, end, entries, appended
		return msg
	}
}

// gotTranscript keeps what was read, and checks again in a moment (see
// pollMsg: unless the tab went, then the clock or a key starts it again)
func (m *model) gotTranscript(msg transcriptMsg) tea.Cmd {
	delete(m.reading, msg.session)
	if m.live == nil || m.live.session != msg.session { // (the daemon's: told by it, see gotLive)
		m.gotRequest(msg.session, msg.request)
	}
	m.pollArmed = true
	m.crews[msg.session] = msg.crew
	every := pollEvery
	if msg.err != "" { // (unknown, gone, another harness's: not every 300ms)
		every = pollFailed
	}
	next := tea.Tick(every, func(time.Time) tea.Msg { return pollMsg{} })
	if msg.err == "" {
		m.liveRead(msg.session, msg.entries)
	}
	if msg.size == -1 { // unchanged
		return next
	}
	if msg.waiting { // (read whole once there)
		m.logs[msg.session] = &agentLog{waiting: true, path: msg.path}
		return next
	}
	log := m.logs[msg.session]
	if log == nil {
		log = &agentLog{}
		m.logs[msg.session] = log
	}
	log.retry = msg.retry
	if msg.err == "" && msg.appended && len(msg.entries) == 0 { // (half a line more: its render holds)
		log.size, log.mod, log.end = msg.size, msg.mod, msg.end
		return next
	}
	log.err, log.waiting = msg.err, false // (there now)
	if msg.err == "" {
		m.promptsRead(msg.session, msg.prompts) // (its prompts pending: in it now)
		if n := len(msg.prompts); n > 0 {
			log.asked = msg.prompts[n-1].at
		} else if !msg.appended { // (another transcript, rewritten: none in it)
			log.asked = time.Time{}
		}
		if msg.appended {
			msg.typed = append(slices.Clip(log.typed), msg.typed...)
		}
		log.typed = msg.typed
		entries := msg.entries
		if msg.appended { // (those kept, then what came since: the last keepEntries)
			entries = append(slices.Clip(log.entries), entries...)
			if r := m.selected(); len(m.searchersOf(msg.session)) == 0 && (m.scroll <= 0 || r == nil || r.Session != msg.session) { // (scrolled up in it: none gone from over what I read, see holdScroll; searched: all of it)
				if gone := max(len(entries)-keepEntries, 0); gone > 0 {
					entries, log.whole, log.texts = entries[gone:], false, nil
					log.first += gone
				}
			}
		} else {
			if msg.whole && !log.whole && len(log.entries) > 0 { // (what came before those there, over them: see holdScroll, landSearch)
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
	log.width = 0 // (rendered anew)
	return next
}

// agentBusy: whether the Agent tab reads its transcript (its spinner
// turns; its agent on its way: its card tells instead, see agentContent)
func (m *model) agentBusy() bool {
	r := m.selected()
	if !m.detailShown() || m.shownTab() != tabAgent || r == nil {
		return false
	}
	return r.Session != "" && m.logs[r.Session] == nil
}

// unspawnedTab: the Agent tab of a row whose agent wasn't started: why,
// until dismissed
func unspawnedTab(why string, width int) []string {
	out := []string{"", red.Render(gAgentSpawning+" ") + " " + bold.Render("No agent started"), ""}
	if r, n := utf8.DecodeRuneInString(why); r != utf8.RuneError {
		why = string(unicode.ToUpper(r)) + why[n:] // agent-pr's, mid-sentence: "could not fetch…"
	}
	out = append(out, wrap(why, width, red)...)
	return append(out, "", dim.Render("x: dismiss  f: try again"))
}

// agentTab: the lines the Agent tab shows, oldest first
func (m *model) agentTab(session string, running, typing bool, width int) []string {
	log := m.logs[session] // (no session: no Agent tab, see agentTabShown)
	live := m.liveLines(session, max(width-4, 1))
	switch {
	case log == nil:
		return underCard([]string{m.spin.View() + " " + blue.Render("reading its transcript")}, width)
	case log.err != "":
		return underCard(wrap(log.err, width-4, red), width)
	case len(log.entries) == 0 && len(live) > 0 && !running: // (why its turn failed, say)
		return cardBox(live, width)
	case len(log.entries) == 0 && len(live) > 0:
		return m.workingCard(live, m.thinkingLabel(log.asked), width)
	case log.waiting, len(log.entries) == 0: // (no transcript yet: nothing said, in a card as its turns are)
		if typing { // (the prompt's card alone)
			return nil
		}
		return emptyCard(gAgentSilent, "Nothing said yet", width)
	}
	view := turnsView{open: m.toolsOpen, first: log.first}
	if r := m.selected(); r != nil && r.Session == session && m.shownTab() == tabAgent { // (searched: see searchfold.go)
		view.whole, view.marked = m.searchOpen(), m.searchesAgent(session) && m.search.searching() != ""
	}
	if log.width != width || log.view != view {
		log.lines, log.last, log.lastCard = renderTurnsIn(log.entries, width, view)
		log.width, log.view = width, view
	}
	// Its agent at work: Thinking on its last card's bottom left, glowing
	// (see thinkingStyle)
	last := log.lastCard
	if turn := withLive(log.last, live); running && len(turn) > 0 {
		label := m.thinkingLabel(log.asked)
		if e := m.retrying(session); e != nil { // (under what it said)
			turn = withLive(turn, wrap(e.Text, max(width-4, 1), red))
			label = gThinking + " Retrying, " + e.Name
		}
		last = m.workingCard(turn, label, width)
	} else if len(live) > 0 {
		last = cardBox(turn, width)
	}
	return append(log.lines[:len(log.lines):len(log.lines)], last...)
}

// retryLate: a request tried again, no other failure told: how long past
// when it was due it's said to be (it answers, then: it's thinking)
const retryLate = 15 * time.Second

// retrying: session's agent's request that failed, being tried again (nil:
// none), what it says coming in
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

// thinking: its agent at work, on its last card's bottom border (see agentTab)
const thinking = gThinking + " Thinking"

// thinkingShort: for how long it's thinking before it's told how long
const thinkingShort = 10 * time.Second

// thinkingLabel: thinking, then for how long, its prompt taken at since
// (zero: not known), past thinkingShort: "Thinking · 1m 5s"
func (m *model) thinkingLabel(since time.Time) string {
	d := m.now.Sub(since)
	if since.IsZero() || d < thinkingShort {
		return thinking
	}
	return thinking + " · " + spelled(d)
}

// spelled: a duration to the second, as Claude Code tells its turns'
// ("42s", "1m 5s", "1h 2m 5s")
func spelled(d time.Duration) string {
	return strings.NewReplacer("h", "h ", "m", "m ").Replace(d.Truncate(time.Second).String())
}

// starting: its agent on its way, on its first prompt's card's bottom
// border (see agentContent)
const starting = gAgentSpawning + " Starting its agent"

// workingCard: lines in a card width wide, label on its bottom left, it
// alone glowing (see thinkingStyle)
func (m *model) workingCard(lines []string, label string, width int) []string {
	card := cardBox(lines, width)
	m.pulse = pulse{label, m.thinkingStyle().Render(label)}
	card[len(card)-1] = cardFoot(m.pulse.drawn, width)
	return card
}

// cardFoot: a card's bottom border, width wide, label (styled) on its left
func cardFoot(label string, width int) string {
	return cardLine.Render("╰─ ") + label + cardLine.Render(" "+strings.Repeat("─", max(width-5-w(label), 0))+"╯")
}

// renderTurns: the cards of the turns but the last; the last's lines, its
// card. open: its tools unfolded (see tools.go)
func renderTurns(entries []transcript.Entry, width int, open bool) (cards, last, lastCard []string) {
	return renderTurnsIn(entries, width, turnsView{open: open})
}

// renderTurnsIn: as renderTurns, as view tells
func renderTurnsIn(entries []transcript.Entry, width int, view turnsView) (cards, last, lastCard []string) {
	turns := turnsIn(entries, max(width-4, 1), view)
	for i, turn := range turns {
		if i == len(turns)-1 {
			return cards, slices.Clone(turn), cardBox(turn, width) // (cardBox pads them in place)
		}
		cards = append(cards, cardBox(turn, width)...)
	}
	return cards, nil, nil
}

// transcriptTurns: the lines of each turn's card (see cardBox): my
// prompt after a gPrompt, strong, a rule under it; then, as Claude Code shows
// them, roughly, its answers and tools after a ●, what tools returned
// under a ⎿ (tools run one after another, folded: see toolsSummary). What
// came before a prompt: a card of its own, none atop it
func transcriptTurns(entries []transcript.Entry, width int, open bool) [][]string {
	return turnsIn(entries, width, turnsView{open: open})
}

// turnsIn: as transcriptTurns, as view tells
func turnsIn(entries []transcript.Entry, width int, view turnsView) [][]string {
	open := view.open
	var out []string
	var starts []int // (each turn's first line in out)
	hang := func(first, rest string, lines []string) {
		for i, l := range lines {
			lead := rest
			if i == 0 {
				lead = first
			}
			out = append(out, lead+l)
		}
	}
	// The lines of the last prompt, and of its answers (all it said since,
	// not its tools), in out ([start, end)); the tools it called since
	// (calls: not what they returned), softened; the earlier prompts, what
	// was answered to them (said), a step back, to read still; the rest, faint
	var kept, calls, said [][2]int
	var runs map[int]int // (searched: each run's lines, marked as its: see searchfold.go)
	var runAt [][2]int   // (its first entry, its first line)
	if view.marked || view.whole != "" {
		runs = foldRuns(entries)
	}
	runEnds := map[int]int{} // (its lines' end, by its first entry)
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
			if runID(view.first+i) == view.whole { // (unfolded by the search, whole)
				out = append(out, runWhole(entries[i:end], width)...)
				calls = append(calls, [2]int{start, len(out)})
				i = end - 1
				continue
			}
		}
		// Tools run one after another, two or more: a line telling them,
		// as Claude Code folds them
		if e.Kind == transcript.Tool && !open {
			end := i
			for end < len(entries) && (entries[end].Kind == transcript.Tool || entries[end].Kind == transcript.Result) {
				end++
			}
			if line, failed := toolsSummary(entries[i:end]); line != "" {
				if failed > 0 {
					failed := red.Render(fmt.Sprintf(", %d failed", failed)) + hintTools()
					line = cut(line, max(width-2-w(failed), 1)) + failed
				}
				out = append(out, green.Render("● ")+cut(line, max(width-2, 1)), "")
				calls = append(calls, [2]int{start, len(out)})
				i = end - 1
				continue
			}
		}
		switch e.Kind {
		case transcript.Prompt:
			said := wrap(e.Text, width-2, bold)
			if transcript.Cancelled(entries, i) {
				said = cancelledAfter(said, width-2, bold)
			}
			hang(bold.Render(gPrompt+" "), "  ", said)
			out = append(out, cardRule)
		case transcript.Text:
			hang(plain().Render("● "), "  ", markdown(e.Text, width-2, plain()))
			out = append(out, "")
		case transcript.Output:
			for _, l := range foldLines(e.Text, outputLines, open) {
				out = append(out, wrap("  "+l, width, dim)...)
			}
			out = append(out, "")
		case transcript.Tool:
			if open {
				out = append(out, openTool(e, width)...)
				break
			}
			head := green.Render("● ") + bold.Render(e.Name)
			if e.Text != "" {
				head += dim.Render(" " + cut(e.Text, max(width-w(head)-1, 1)))
			}
			out = append(out, head)
		case transcript.Result:
			style := dim
			if e.Error {
				style = red
			}
			if open {
				var lines []string
				for _, l := range foldLines(e.Text, resultLines, e.Error) { // (a failure: whole, to look into)
					if e.Error {
						lines = append(lines, wrap(l, max(width-4, 1), style)...)
					} else {
						lines = append(lines, style.Render(cut(l, max(width-4, 1))))
					}
				}
				hang(dim.Render("  ⎿ "), "    ", lines)
				out = append(out, "")
				break
			}
			first, _, _ := strings.Cut(strings.ReplaceAll(e.Text, "\t", "  "), "\n")
			if first == "" {
				first = "(nothing)"
			}
			out = append(out, dim.Render("  ⎿ ")+style.Render(cut(first, max(width-4, 1))))
			if e.Lines > 1 {
				out = append(out, dim.Render(fmt.Sprintf("    … +%d lines", e.Lines-1))+hintTools())
			}
			out = append(out, "")
		case transcript.Compacted:
			out = append(out, dim.Render("— the context got compacted here —"), "")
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
	draw := make([]func(string) string, len(out)) // (each line's: the ranges', looked up at once)
	drawn := func(ranges [][2]int, as func(string) string) {
		for _, r := range ranges {
			for j := r[0]; j < r[1]; j++ {
				draw[j] = as
			}
		}
	}
	drawn(said, func(s string) string { return toned(s, past) }) // (the last turn's too: kept, below)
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
	// Each turn's lines, no blank line at their ends nor under its rule; a
	// prompt not answered yet, no rule under it
	var turns [][]string
	for k, from := range starts {
		to := len(out)
		if k+1 < len(starts) {
			to = starts[k+1]
		}
		turn := trimBlank(out[from:to:to])
		if len(turn) > 0 && turn[len(turn)-1] == cardRule {
			turn = turn[:len(turn)-1]
		}
		for j := 0; j+1 < len(turn); j++ {
			if turn[j] == cardRule && turn[j+1] == "" {
				turn = append(turn[:j+1:j+1], trimBlank(turn[j+1:])...)
				break
			}
		}
		if len(turn) > 0 {
			turns = append(turns, turn)
		}
	}
	return turns
}

// cancelled: after a prompt whose turn I stopped (see
// transcript.Cancelled), on its card
const cancelled = " · " + cancelledAlone

// cancelledAlone: on a line of its own, no room after the prompt
const cancelledAlone = "cancelled"

// cancelledAfter: lines, a prompt's in style, wrapped to width, cancelled
// told dimmed after its last word (no room there: under it)
func cancelledAfter(lines []string, width int, style lipgloss.Style) []string {
	n := len(lines) - 1
	last := strings.TrimRight(ansi.Strip(lines[n]), " ")
	if w(last)+w(cancelled) > width {
		return append(lines[:n+1:n+1], dim.Render(cut(cancelledAlone, width)))
	}
	return append(lines[:n:n], style.Render(last)+dim.Render(cancelled))
}

// promptAlone: whether a turn's lines are its prompt's alone, nothing come
// of it (no rule under it, see transcriptTurns)
func promptAlone(turn []string) bool {
	return len(turn) > 0 && strings.HasPrefix(ansi.Strip(turn[0]), gPrompt+" ") && !slices.Contains(turn, cardRule)
}

// faint: a styled line, faint throughout (faint again after each reset)
func faint(s string) string {
	return "\x1b[2m" + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0;2m") + "\x1b[0m"
}

// softened: a tool call's line, in soft throughout (what's dimmed in it
// too; its colors kept, its ● dimmed); faint without a theme
func softened(s string) string {
	if colorOn(soft) == "" {
		return faint(s)
	}
	dot := ""
	if rest, ok := strings.CutPrefix(s, green.Render("● ")); ok {
		dot, s = green.Faint(true).Render("● "), rest
	}
	return dot + toned(strings.ReplaceAll(s, "\x1b[2m", ""), soft)
}

// colorOn: what sets style's color ("": none, no theme)
func colorOn(style lipgloss.Style) string {
	if style.GetFaint() {
		return ""
	}
	on, _, _ := strings.Cut(style.Render("x"), "x")
	return on
}

// toned: a styled line, in style's color where it has none of its own
// (what's dimmed in it still is); faint without a theme
func toned(s string, style lipgloss.Style) string {
	on := colorOn(style)
	if on == "" {
		return faint(s)
	}
	return on + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on) + "\x1b[0m"
}

// The tools, by what they do: how a summary counts them (see toolsSummary).
// Those not here, counted as tools
var toolVerbs = map[string]struct{ verb, one, many string }{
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

// toolsSummary: a run of tool calls and their results told in a line, as
// Claude Code folds them: "Ran 3 commands, read 2 files", and how many
// failed ("" for one tool alone: shown as is)
func toolsSummary(run []transcript.Entry) (line string, failed int) {
	var order []string // "verb|one|many", as they first come
	counts := map[string]int{}
	tools := 0
	for _, e := range run {
		switch e.Kind {
		case transcript.Tool:
			tools++
			v, ok := toolVerbs[e.Name]
			if !ok {
				v.verb, v.one, v.many = "used", "tool", "tools"
			}
			k := v.verb + "|" + v.one + "|" + v.many
			if counts[k] == 0 {
				order = append(order, k)
			}
			counts[k]++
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
	for _, k := range order {
		v := strings.Split(k, "|")
		noun := v[2]
		if counts[k] == 1 {
			noun = v[1]
		}
		parts = append(parts, fmt.Sprintf("%s %d %s", v[0], counts[k], noun))
	}
	line = strings.Join(parts, ", ")
	return strings.ToUpper(line[:1]) + line[1:], failed
}

// promptTexts: entries' prompts of mine
func promptTexts(entries []transcript.Entry) []readPrompt {
	var out []readPrompt
	for _, e := range entries {
		if e.Kind == transcript.Prompt {
			out = append(out, readPrompt{e.Text, e.At})
		}
	}
	return out
}

// typedPrompts: the texts of prompts, those a script sent left out (told:
// see source.TaskPrompts)
func typedPrompts(prompts []readPrompt, told map[string]string) []string {
	var out []string
	for _, p := range prompts {
		if told[source.PromptKey(p.text)] == "" {
			out = append(out, p.text)
		}
	}
	return out
}

// taskPrompts: entries' prompts a script sent (agent-pr's tasks), as what
// they stand for (told: see source.TaskPrompts), not their text
func taskPrompts(entries []transcript.Entry, told map[string]string) {
	for i, e := range entries {
		if e.Kind == transcript.Prompt {
			entries[i].Text = taskPrompt(e.Text, told)
		}
	}
}

// taskPrompt: prompt as told: what it stands for, a script's (see
// taskPrompts), else as is
func taskPrompt(prompt string, told map[string]string) string {
	if label := told[source.PromptKey(prompt)]; label != "" {
		return label
	}
	return prompt
}

// landPrompt: the jump asked in the Agent tab made (see promptJump), in
// content shown room high: the next prompt's card atop the window, the
// previous one's (the one scrolled into: its own first); past the last
// one, the end; before the first one, nothing. Its scroll's from its end
// (see fromEnd)
func (m *model) landPrompt(content []string, room int) {
	dir := m.promptJump
	m.promptJump = 0
	if dir == 0 {
		return
	}
	end := len(content) - room // (the window's first line, at the end)
	start := end - min(m.scroll, max(end, 0))
	to := -1
	for i := 0; i+1 < len(content); i++ {
		if dir < 0 && i >= start || dir > 0 && to >= 0 {
			break
		}
		if (dir < 0 || i > start) && strings.HasPrefix(ansi.Strip(content[i]), "╭") && strings.HasPrefix(ansi.Strip(content[i+1]), "│ "+gPrompt+" ") {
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

// pinnedPromptLines: how many lines of a prompt pinned atop the window show
// (see stickyPrompt), the last ended with … past them
const pinnedPromptLines = 3

// stickyPrompt: lines, full[start:] in a window (torn already, see torn),
// the topmost card's prompt pinned over its first ones once it's scrolled
// out of sight (its card too tall for the window): the card's border (what's
// hidden above told on it), pinnedPromptLines of the prompt at most (blank
// ones left out), its rule. As is while its prompt's in sight, on a card
// without one, with nothing of its answer left to show under it
func stickyPrompt(full []string, start int, lines []string, width int) []string {
	top, bottom, ok := stickyCard(full, start)
	if !ok || !strings.HasPrefix(ansi.Strip(full[top+1]), "│ "+gPrompt+" ") {
		return lines
	}
	rule := top + 1
	var prompt []string
	for ; rule < bottom && !strings.HasPrefix(ansi.Strip(full[rule]), "├"); rule++ {
		if strings.Trim(ansi.Strip(full[rule]), "│ ") != "" {
			prompt = append(prompt, full[rule])
		}
	}
	if rule == bottom { // (nothing come of it: no rule)
		return lines
	}
	if len(prompt) > pinnedPromptLines {
		text := func(l string) string { return strings.TrimRight(strings.Trim(ansi.Strip(l), "│"), " ") }
		tail, last := "", text(prompt[len(prompt)-1])
		if strings.HasSuffix(last, cancelled) || strings.TrimSpace(last) == cancelledAlone { // (told still: see cancelledAfter)
			tail = dim.Render(cancelled)
		}
		cutLine := prompt[pinnedPromptLines-1]
		inner := max(width-2, 1)
		keep := min(w(text(cutLine)), max(inner-2-w(tail), 0))
		prompt = append(prompt[:pinnedPromptLines-1:pinnedPromptLines-1],
			cardLine.Render("│")+pad(ansi.Truncate(ansi.Cut(cutLine, 1, 1+inner), keep+1, "…")+tail, inner)+cardLine.Render("│"))
	}
	head := len(prompt) + 2
	if start+head <= rule { // (a long one's last lines in sight still)
		return lines
	}
	if start+head >= bottom || len(lines)-b2i(start+len(lines) < len(full)) <= head { // (nothing under it)
		return lines
	}
	out := append([]string{dashed("╭", "╮", hidden("↑", start), width)}, prompt...)
	return append(append(out, full[rule]), lines[head:]...)
}
