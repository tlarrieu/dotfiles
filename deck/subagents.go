package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"deck/transcript"
)

// The subagents of the Agent tab's agent, in a card pinned under its
// transcript (see agentFoot): one a line, what it's for, what it's at (over:
// what it reported), for how long, its context's size. There while one runs
// or its agent's at work; those over since my latest prompt alone

// crewRows: how many it tells, at most (the others: counted)
const crewRows = 5

// crewShown: of session's subagents, those its card tells: running first,
// then over, the last one first; how many run
func (m *model) crewShown(session string, working bool) (shown []transcript.Subagent, running int) {
	crew := m.crews[session]
	var over []transcript.Subagent
	for _, s := range crew.Subagents {
		switch {
		case s.State == transcript.SubRunning:
			shown = append(shown, s)
		case !s.Last.Before(crew.Prompted):
			over = append(over, s)
		}
	}
	running = len(shown)
	if running == 0 && !working {
		return nil, 0
	}
	slices.SortStableFunc(over, func(a, b transcript.Subagent) int { return b.Last.Compare(a.Last) })
	return append(shown, over...), running
}

// crewCard: session's subagents' card, width wide (none: nothing)
func (m *model) crewCard(session string, working bool, width int) []string {
	shown, running := m.crewShown(session, working)
	if len(shown) == 0 {
		return nil
	}
	count := map[transcript.SubState]int{}
	for _, s := range shown {
		count[s.State]++
	}
	var counts []string
	for _, c := range []struct {
		n    int
		word string
	}{{running, "running"}, {count[transcript.SubDone], "done"}, {count[transcript.SubFailed], "failed"}, {count[transcript.SubStopped], "stopped"}} {
		if c.n > 0 {
			counts = append(counts, itoa(c.n)+" "+c.word)
		}
	}
	inner := max(width-4, 1)
	rows := shown[:min(len(shown), crewRows)]
	name, long := 0, 0
	for _, s := range rows {
		name, long = max(name, w(s.About)), max(long, w(m.subagentTime(s)))
	}
	name = min(name, inner*2/5)
	var lines []string
	for _, s := range rows {
		lines = append(lines, m.crewLine(s, name, long, inner))
	}
	card := cardBox(lines, width)
	if more := len(shown) - len(rows); more > 0 { // (on its bottom border: no line of its own)
		card[len(card)-1] = cardFoot(dim.Render("… "+itoa(more)+" more"), width)
	}
	card[0] = cardLabel(cut("Subagents · "+strings.Join(counts, ", "), max(width-5, 1)), width, cardLine)
	return card
}

// crewLine: a subagent's, inner wide: name cells for what it's for, long
// for its time
func (m *model) crewLine(s transcript.Subagent, name, long, inner int) string {
	glyph, title, doing := blue.Render(gAgentRunning), plain(), strings.TrimSpace(s.Tool+" "+s.On)
	if doing == "" {
		doing = s.Said
	}
	over := func(g string, style lipgloss.Style, what string) { glyph, title, doing = style.Render(g), dim, what }
	switch s.State {
	case transcript.SubDone:
		over(gSuccess, green, s.Said)
	case transcript.SubFailed:
		over(gFailure, red, s.Said)
	case transcript.SubStopped:
		over(gFailure, dim, "stopped before its end")
	}
	tokens := ""
	if s.Tokens > 0 {
		tokens = shortCount(s.Tokens)
	}
	right := "  " + padLeft(m.subagentTime(s), long) + "  " + padLeft(tokens, 4)
	left := glyph + " " + title.Render(pad(cut(s.About, name), name)) + "  "
	room := inner - w(left) - w(right)
	if room < 8 { // (too narrow for what it's at)
		return pad(cut(left, max(inner-w(right), 1)), max(inner-w(right), 1)) + dim.Render(right)
	}
	return left + dim.Render(pad(cut(doing, room), room)+right)
}

// subagentTime: how long it's been at it, or took
func (m *model) subagentTime(s transcript.Subagent) string {
	to := s.Last
	if s.State == transcript.SubRunning {
		to = m.now
	}
	return lasted(to.Sub(s.Started))
}

// lasted: a duration, short ("42s", "2m09", "1h05")
func lasted(d time.Duration) string {
	n := max(int(d/time.Second), 0)
	switch {
	case n < 60:
		return fmt.Sprintf("%ds", n)
	case n < 3600:
		return fmt.Sprintf("%dm%02d", n/60, n%60)
	}
	return fmt.Sprintf("%dh%02d", n/3600, n/60%60)
}

// runSince: since when what an agent started may still run: its process's
// start; that one gone, now (zero: not known)
func runSince(pid string) time.Time {
	if n, err := strconv.Atoi(pid); err == nil && n > 1 {
		if _, err := os.Stat("/proc/" + pid); os.IsNotExist(err) {
			return time.Now()
		}
	}
	return startOf(pid)
}

// startOf: when process pid started (zero: not known)
func startOf(pid string) time.Time {
	if _, err := strconv.Atoi(pid); err != nil { // (none: /proc/stat itself read)
		return time.Time{}
	}
	stat, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return time.Time{}
	}
	all, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	f := strings.Fields(string(stat[strings.LastIndex(string(stat), ")")+1:])) // (past its name: its state first)
	_, boot, _ := strings.Cut(string(all), "\nbtime ")
	boot, _, _ = strings.Cut(boot, "\n")
	if len(f) < 20 {
		return time.Time{}
	}
	ticks, err1 := strconv.ParseInt(f[19], 10, 64) // (since boot, a hundredth of a second each)
	at, err2 := strconv.ParseInt(boot, 10, 64)
	if err1 != nil || err2 != nil {
		return time.Time{}
	}
	return time.Unix(at+ticks/100, 0)
}
