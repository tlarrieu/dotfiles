package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
	"deck/transcript"
)

// The Jobs tab: what the row's agent runs on its own: its subagents (see
// subagents.go too), its monitors, its background commands (see
// transcript/tasks.go). Those running first, the last started first, a card
// each: its latest steps, events, output; then those over, in a card of
// their own, a line each, the last one first. There once its session
// started one, right after its Agent tab; ctrl+tab goes to it, no key does,
// no row lands on it

// jobLines: how many lines a card tells, at most
const jobLines = 8

// job: one of them, as it's told
type job struct {
	kind    string // subagent, monitor, command
	about   string
	state   transcript.SubState
	how     string // how it ended, but done
	time    string // how long it's been at it, or took; a monitor's: how long it has left
	context string // a subagent's
	started time.Time
	over    time.Time
	lines   []string // (styled)
	more    int      // those before them
}

// jobs: session's, running, then over (see above)
func (m *model) jobs(session string) (running, over []job) {
	crew := m.crews[session]
	add := func(j job) {
		if j.state == transcript.SubRunning {
			running = append(running, j)
		} else {
			over = append(over, j)
		}
	}
	for _, s := range crew.Subagents {
		j := job{kind: "subagent", about: s.About, state: s.State, time: m.subagentTime(s), started: s.Started, over: s.Last}
		if s.State == transcript.SubStopped {
			j.how = "stopped"
		}
		if s.Tokens > 0 {
			j.context = shortCount(s.Tokens)
		}
		steps := s.Steps[max(len(s.Steps)-jobLines, 0):]
		for _, st := range steps {
			if st.Tool == "" {
				j.lines = append(j.lines, st.Text)
			} else {
				j.lines = append(j.lines, soft.Render(strings.TrimSpace(st.Tool+" "+st.Text)))
			}
		}
		if j.more = s.Stepped - len(steps); len(steps) == 0 {
			j.lines = []string{dim.Render("Nothing done yet")}
		}
		add(j)
	}
	for _, t := range crew.Tasks {
		j := job{kind: "command", about: t.About, state: t.State, how: t.How, started: t.Started, over: t.Ended}
		if t.Monitor {
			j.kind = "monitor"
		}
		switch {
		case t.State != transcript.SubRunning && t.Ended.IsZero(): // (when: not known)
			j.over = t.Started
		case t.State != transcript.SubRunning:
			j.time = lasted(t.Ended.Sub(t.Started))
		case !t.Until.IsZero():
			j.time = leftTime(t.Until.Sub(m.now))
		default:
			j.time = lasted(m.now.Sub(t.Started))
		}
		if j.lines, j.more = eventLines(t); len(j.lines) == 0 {
			j.lines = t.Output
		}
		if len(j.lines) == 0 { // (nothing told, its output sent elsewhere: what it runs)
			for _, l := range strings.Split(strings.TrimSpace(t.Command), "\n") {
				j.lines = append(j.lines, dim.Render(strings.ReplaceAll(l, "\t", "    ")))
			}
			j.lines = j.lines[:min(len(j.lines), jobLines)]
		}
		add(j)
	}
	slices.SortStableFunc(running, func(a, b job) int { return b.started.Compare(a.started) })
	slices.SortStableFunc(over, func(a, b job) int { return b.over.Compare(a.over) })
	return running, over
}

// leftTime: how long before a monitor expires, in minutes (the one begun
// whole)
func leftTime(d time.Duration) string {
	n := max(int((d+time.Minute-1)/time.Minute), 1)
	if n < 60 {
		return itoa(n) + "m left"
	}
	return fmt.Sprintf("%dh%02d left", n/60, n%60)
}

// eventLines: a monitor's last events, each after its time, whole but the
// latest one too long (its first lines); how many before them
func eventLines(t transcript.Task) (lines []string, more int) {
	shown := 0
	for _, e := range slices.Backward(t.Events) {
		text := strings.Split(e.Text, "\n")
		if shown == 0 {
			text = text[:min(len(text), jobLines)]
		}
		if len(lines)+len(text) > jobLines {
			break
		}
		for i, l := range text {
			at := "     "
			if i == 0 {
				at = e.At.Local().Format("15:04")
			}
			text[i] = dim.Render(at) + "  " + l
		}
		lines = append(text, lines...)
		shown++
	}
	return lines, t.Told - shown
}

// jobsShown: whether r has a Jobs tab (see above)
func (m *model) jobsShown(r *board.Row) bool {
	if r == nil || r.Session == "" {
		return false
	}
	crew := m.crews[r.Session]
	return len(crew.Subagents)+len(crew.Tasks) > 0
}

// jobsCount: how many run, for its pill
func (m *model) jobsCount(r *board.Row) string {
	n := 0
	for _, s := range m.crews[r.Session].Subagents {
		n += b2i(s.State == transcript.SubRunning)
	}
	for _, t := range m.crews[r.Session].Tasks {
		n += b2i(t.State == transcript.SubRunning)
	}
	return pillCount(n)
}

func (m *model) jobsContent(r *board.Row, width int) []string {
	running, over := m.jobs(r.Session)
	var out []string
	for _, j := range running {
		out = append(out, j.card(width)...)
	}
	if len(over) == 0 {
		return out
	}
	how, long, count := 0, 0, map[transcript.SubState]int{}
	for _, j := range over {
		how, long = max(how, w(j.how)), max(long, w(j.time))
		count[j.state]++
	}
	var lines, counts []string
	for _, j := range over {
		lines = append(lines, j.line(how, long, max(width-4, 1)))
	}
	for _, c := range []struct {
		state transcript.SubState
		word  string
	}{{transcript.SubDone, "done"}, {transcript.SubFailed, "failed"}, {transcript.SubStopped, "stopped"}} {
		if n := count[c.state]; n > 0 {
			counts = append(counts, itoa(n)+" "+c.word)
		}
	}
	card := cardBox(lines, width)
	card[0] = cardLabel(cut("Over · "+strings.Join(counts, ", "), max(width-5, 1)), width, cardLine)
	return append(out, card...)
}

// card: a job running, in a card width wide: what it's for on its top
// border, its kind and time on the right (too narrow: not)
func (j job) card(width int) []string {
	glyph := cyan.Render("●")
	if j.kind == "subagent" { // (as in its card, see crewLine)
		glyph = blue.Render(gAgentRunning)
	}
	right := j.kind + " · " + j.time
	if j.context != "" {
		right += " · " + j.context
	}
	inner := max(width-4, 1)
	lines := make([]string, len(j.lines))
	for i, l := range j.lines {
		lines[i] = cut(l, inner)
	}
	card := cardBox(lines, width)
	room := width - w(right) - 11 // (the border's own: "╭─ g ", " ─ ", " ─╮")
	end := " " + dim.Render(right) + cardLine.Render(" ─╮")
	if room < 8 {
		room, end = width-7, cardLine.Render("╮")
	}
	top := cardLine.Render("╭─ ") + glyph + " " + bold.Render(cut(j.about, max(room, 1))) + " "
	card[0] = top + cardLine.Render(strings.Repeat("─", max(width-w(top)-w(end), 0))) + end
	if j.more > 0 {
		card[len(card)-1] = cardFoot(dim.Render("… "+itoa(j.more)+" more"), width)
	}
	return card
}

// line: a job over, in a line width wide, dim: how cells for how it
// ended, long for how long it took
func (j job) line(how, long, width int) string {
	glyph, style := gSuccess, green
	switch j.state {
	case transcript.SubFailed:
		glyph, style = gFailure, red
	case transcript.SubStopped:
		glyph, style = gFailure, dim
	}
	right := "  " + pad(j.kind, w("subagent"))
	if how > 0 {
		right += "  " + pad(j.how, how)
	}
	right += "  " + padLeft(j.time, long)
	room := width - 2 - w(right)
	if room < 8 {
		right, room = "", max(width-2, 1)
	}
	return style.Render(glyph) + " " + dim.Render(pad(cut(j.about, room), room)+right)
}

// The Agent tab and this one read them with its transcript (see
// pollTranscript); the others, each second, them alone: the tab's there,
// its count right, whatever tab is shown

type crewMsg struct {
	session string
	crew    transcript.Crew
	ok      bool
}

// crewsFor: what reads session's (one read at a time: see m.reading)
func (m *model) crewsFor(session string) *transcript.Crews {
	if m.crewsOf[session] == nil {
		m.crewsOf[session] = &transcript.Crews{}
	}
	return m.crewsOf[session]
}

// crewRead: whether session's were read once
func (m *model) crewRead(session string) bool {
	_, ok := m.crews[session]
	return ok
}

func (m *model) readCrew() tea.Cmd {
	r := m.selected()
	if !m.detailShown() || r == nil || r.Session == "" || m.where == nil || m.reading[r.Session] {
		return nil
	}
	if t := m.shownTab(); t == tabAgent || t == tabJobs {
		return nil
	}
	session, where, crews := r.Session, m.where, m.crewsFor(r.Session)
	m.reading[session] = true
	return func() tea.Msg {
		path, harness := where(session)
		if harness != "claude" || path == "" || path == "-" {
			return crewMsg{session: session}
		}
		return crewMsg{session, crews.Read(path, runSince(source.ReadAgent(session).Get("pid"))), true}
	}
}

func (m *model) gotCrew(msg crewMsg) tea.Cmd {
	delete(m.reading, msg.session)
	if msg.ok {
		m.crews[msg.session] = msg.crew
	}
	return m.pollTranscript() // (its Agent tab shown since: held by this read)
}
