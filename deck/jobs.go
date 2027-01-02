package main

import (
	"deck/agents"
	"deck/board"
	"deck/files"
	"deck/glyphs"
	"deck/source"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Shown once its session started a job, in the Agent tab's place once asked for
// ($ again); no row lands on it: the prompt, the agent's questions are on the other.

const jobLines = 8

type job struct {
	id      string
	kind    string
	about   string
	state   transcript.SubState
	how     string // how it ended, once done
	time    string // how long it ran, or has left for a monitor
	context string
	started time.Time
	over    time.Time
	lines   []string
	more    int
}

func (m *model) jobs(session string) (running, over []job) {
	crew := m.crews[session]
	add := func(j job) {
		if j.state == transcript.SubRunning {
			running = append(running, j)
		} else if !m.jobCleared(session, j.over) {
			over = append(over, j)
		}
	}
	for _, s := range crew.Subagents {
		j := job{id: s.ID, kind: "subagent", about: s.About, state: s.State, time: m.subagentTime(s), started: s.Started, over: s.Last}
		if s.State == transcript.SubStopped {
			j.how = "stopped"
		}
		if s.Tokens > 0 {
			j.context = ui.ShortCount(s.Tokens)
		}
		steps := s.Steps[max(len(s.Steps)-jobLines, 0):]
		for _, st := range steps {
			if st.Tool == "" {
				j.lines = append(j.lines, st.Text)
			} else {
				j.lines = append(j.lines, theme.Soft.Render(strings.TrimSpace(st.Tool+" "+st.Text)))
			}
		}
		if j.more = s.Stepped - len(steps); len(steps) == 0 {
			j.lines = []string{theme.Dim.Render("Nothing done yet")}
		}
		add(j)
	}
	for _, t := range crew.Tasks {
		j := job{id: t.ID, kind: "command", about: t.About, state: t.State, how: t.How, started: t.Started, over: taskOver(t)}
		if t.Monitor {
			j.kind = "monitor"
		}
		switch {
		case t.State != transcript.SubRunning && t.Ended.IsZero():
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
		if len(j.lines) == 0 { // nothing told: its output went elsewhere, what it runs shows instead
			for _, l := range strings.Split(strings.TrimSpace(t.Command), "\n") {
				j.lines = append(j.lines, theme.Dim.Render(strings.ReplaceAll(l, "\t", "    ")))
			}
			j.lines = j.lines[:min(len(j.lines), jobLines)]
		}
		add(j)
	}
	slices.SortStableFunc(running, func(a, b job) int { return b.started.Compare(a.started) })
	slices.SortStableFunc(over, func(a, b job) int { return b.over.Compare(a.over) })
	return running, over
}

// leftTime: minutes left, the one begun counted whole.
func leftTime(d time.Duration) string {
	n := max(int((d+time.Minute-1)/time.Minute), 1)
	if n < 60 {
		return itoa(n) + "m left"
	}
	return fmt.Sprintf("%dh%02d left", n/60, n%60)
}

// eventLines: the monitor's last events, the latest cut short if too long.
// more: those before them.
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
			text[i] = theme.Dim.Render(at) + "  " + l
		}
		lines = append(text, lines...)
		shown++
	}
	return lines, t.Told - shown
}

func (m *model) jobsShown(r *board.Row) bool {
	if r != nil && m.verifies[r.Key] != nil {
		return true
	}
	if r == nil || r.Session == "" {
		return false
	}
	crew := m.crews[r.Session]
	return slices.ContainsFunc(crew.Subagents, func(s transcript.Subagent) bool {
		return s.State == transcript.SubRunning || !m.jobCleared(r.Session, s.Last)
	}) || slices.ContainsFunc(crew.Tasks, func(t transcript.Task) bool {
		return t.State == transcript.SubRunning || !m.jobCleared(r.Session, taskOver(t))
	})
}

// checkAlone: its code's check, no agent: a Jobs tab without its other side
func (m *model) checkAlone(r *board.Row) bool {
	return r.Session == "" && m.eggFor(r) == noEgg && m.verifies[r.Key] != nil
}

func (m *model) jobsUp(r *board.Row) bool {
	return m.checkAlone(r) || m.jobsShown(r) && m.tabRow == r.Key && m.tab != tabAgent && (m.tab == tabJobs || m.overAgent == r.Key)
}

func agentSide(t int) bool { return t == tabAgent || t == tabJobs }

// agentName: the Agent tab's, on both its sides (its side pill counts the jobs);
// marked when some are subagents: a skill may start them untold
func (m *model) agentName(r *board.Row) string {
	name := tabNames[tabAgent]
	if m.subagents(r) > 0 {
		name = gSubagents + " " + name
	}
	return name
}

func (m *model) jobsCount(r *board.Row) string { return ui.PillCount(m.jobsRunning(r)) }

func (m *model) jobsRunning(r *board.Row) int {
	n := ui.B2i(m.verifyRuns(r))
	for _, s := range m.crews[r.Session].Subagents {
		n += ui.B2i(s.State == transcript.SubRunning)
	}
	for _, t := range m.crews[r.Session].Tasks {
		n += ui.B2i(t.State == transcript.SubRunning)
	}
	return n
}

func (m *model) jobsContent(r *board.Row, width int) []string {
	running, over := m.jobs(r.Session)
	out := m.verifyCards(r, width)
	for _, j := range running {
		out = append(out, j.card(width)...)
	}
	if len(over) == 0 {
		return out
	}
	how, long, count := 0, 0, map[transcript.SubState]int{}
	for _, j := range over {
		how, long = max(how, ui.Width(j.how)), max(long, ui.Width(j.time))
		count[j.state]++
	}
	var lines []string
	for _, j := range over {
		lines = append(lines, j.line(how, long, max(width-4, 1)))
	}
	card, hint := ui.CardBox(lines, width), ""
	if len(running) == 0 {
		hint = " · x: clear"
	}
	card[0] = ui.CardLabel(ui.Cut("Over · "+strings.Join(stateCounts(count), ", ")+hint, max(width-5, 1)), width)
	return append(out, card...)
}

func stateCounts(count map[transcript.SubState]int) []string {
	var out []string
	for _, c := range []struct {
		state transcript.SubState
		word  string
	}{{transcript.SubDone, "done"}, {transcript.SubFailed, "failed"}, {transcript.SubStopped, "stopped"}} {
		if n := count[c.state]; n > 0 {
			out = append(out, itoa(n)+" "+c.word)
		}
	}
	return out
}

// card: a running job; what it's for on its top border, kind and time on the
// right, not when too narrow.
func (j job) card(width int) []string {
	glyph := theme.Cyan.Render("●")
	if j.kind == "subagent" {
		glyph = theme.Blue.Render(gAgentRunning)
	}
	right := j.kind + " · " + j.time
	if j.context != "" {
		right += " · " + j.context
	}
	inner := max(width-4, 1)
	lines := make([]string, len(j.lines))
	for i, l := range j.lines {
		lines[i] = ui.Cut(l, inner)
	}
	card := ui.CardBox(lines, width)
	room := width - ui.Width(right) - 11 // the border's own cells: "╭─ g ", " ─ ", " ─╮"
	end := " " + theme.Dim.Render(right) + theme.CardLine.Render(" ─╮")
	if room < 8 {
		room, end = width-7, theme.CardLine.Render("╮")
	}
	top := theme.CardLine.Render("╭─ ") + glyph + " " + theme.Bold.Render(ui.Cut(j.about, max(room, 1))) + " "
	card[0] = top + theme.CardLine.Render(strings.Repeat("─", max(width-ui.Width(top)-ui.Width(end), 0))) + end
	if j.more > 0 {
		card[len(card)-1] = ui.CardFoot(theme.Dim.Render("… "+itoa(j.more)+" more"), width)
	}
	return card
}

// line: a job over, dim: how it ended, and for how long it took.
func (j job) line(how, long, width int) string {
	glyph, style := glyphs.Success, theme.Green
	switch j.state {
	case transcript.SubFailed:
		glyph, style = glyphs.Failure, theme.Red
	case transcript.SubStopped:
		glyph, style = glyphs.Failure, theme.Dim
	}
	right := "  " + ui.Pad(j.kind, ui.Width("subagent"))
	if how > 0 {
		right += "  " + ui.Pad(j.how, how)
	}
	right += "  " + ui.PadLeft(j.time, long)
	room := width - 2 - ui.Width(right)
	if room < 8 {
		right, room = "", max(width-2, 1)
	}
	return style.Render(glyph) + " " + theme.Dim.Render(ui.Pad(ui.Cut(j.about, room), room)+right)
}

// taskOver: its start when its end isn't known
func taskOver(t transcript.Task) time.Time {
	if t.Ended.IsZero() {
		return t.Started
	}
	return t.Ended
}

// stopJobs: x on the Jobs tab: those running stopped, once confirmed; none:
// those over cleared
func (m *model) stopJobs(r *board.Row) tea.Cmd {
	session := r.Session
	running, _ := m.jobs(session)
	if len(running) == 0 {
		m.clearJobs(session)
		return nil
	}
	if agents.InTerminal(session) {
		m.say("Its agent runs in a terminal: stop them there, or T to take it over")
		return nil
	}
	ids, lines := []string{session}, []string{}
	for _, j := range running {
		ids, lines = append(ids, j.id), append(lines, "· "+j.about+theme.Dim.Render("  "+j.kind))
	}
	if n := len(lines); n > confirmBodyLines {
		lines = append(lines[:confirmBodyLines-1], fmt.Sprintf("and %d more", n-confirmBodyLines+1))
	}
	what, yes := "stop the job of ", "Stop it"
	if len(running) > 1 {
		what, yes = fmt.Sprintf("stop the %d jobs of ", len(running)), "Stop them"
	}
	m.confirm = &confirm{about: syncKey(r), title: headed(what, rowRef(r)), lines: lines, yes: yes, onYes: func() tea.Cmd {
		m.jobsStopped(session, ids[1:])
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("agent_stop_jobs", ids...); err != nil {
				return doneMsg{note: "Its jobs not stopped: " + err.Error(), failed: true}
			}
			return doneMsg{}
		})
	}}
	return nil
}

// jobsStopped: told at once; the transcript, read again within a second, has
// the last word
func (m *model) jobsStopped(session string, ids []string) {
	crew := m.crews[session]
	crew.Subagents, crew.Tasks = slices.Clone(crew.Subagents), slices.Clone(crew.Tasks)
	for i := range crew.Subagents {
		if s := &crew.Subagents[i]; slices.Contains(ids, s.ID) {
			s.State = transcript.SubStopped
		}
	}
	for i := range crew.Tasks {
		if t := &crew.Tasks[i]; slices.Contains(ids, t.ID) {
			t.State, t.How, t.Ended = transcript.SubStopped, "stopped", m.now
		}
	}
	m.crews[session] = crew
}

const clearedKept = 30 * 24 * time.Hour

func clearedFile() string { return filepath.Join(source.StateHome(), "deck", "cleared-jobs.json") }

func (m *model) jobCleared(session string, over time.Time) bool {
	at, ok := m.jobsCleared[session]
	return ok && !over.After(at)
}

// clearJobs: on disk too, or deck started again would bring them back
func (m *model) clearJobs(session string) {
	at := time.Now()
	if m.now.After(at) {
		at = m.now
	}
	all := loadCleared(m.clearedFile) // another deck's too
	maps.Copy(all, m.jobsCleared)
	all[session] = at
	maps.DeleteFunc(all, func(_ string, t time.Time) bool { return at.Sub(t) > clearedKept })
	m.jobsCleared = all
	if m.clearedFile == "" {
		return
	}
	data, err := json.Marshal(all)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(m.clearedFile), 0o700)
	}
	if err == nil {
		err = files.Write(m.clearedFile, data, 0o600)
	}
	if err != nil {
		m.failed("Cleared until deck quits: %v", err)
	}
}

func loadCleared(file string) map[string]time.Time {
	out := map[string]time.Time{}
	if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &out) != nil || out == nil {
		return map[string]time.Time{}
	}
	return out
}

// Read with its transcript when the Agent or Jobs tab shows it; other rows'
// each second, so their counts stay right.

type crewMsg struct {
	session string
	crew    transcript.Crew
	ok      bool
}

// crewsFor: session's crews, one read at a time.
func (m *model) crewsFor(session string) *transcript.Crews {
	if m.crewsOf[session] == nil {
		m.crewsOf[session] = &transcript.Crews{}
	}
	return m.crewsOf[session]
}

func (m *model) crewRead(session string) bool {
	_, ok := m.crews[session]
	return ok
}

func (m *model) readCrew() tea.Cmd {
	r := m.selected()
	if !m.detailShown() || r == nil || r.Session == "" || m.where == nil || m.reading[r.Session] {
		return nil
	}
	if agentSide(m.shownTab()) {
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
	return m.pollTranscript()
}
