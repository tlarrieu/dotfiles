package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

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
	path    string
	size    int64
	mod     time.Time
	entries []transcript.Entry
	err     string
	static  bool // the demo's: never read

	// Rendered, for this width (rendering it all each frame is too slow)
	lines []string
	width int
}

type transcriptMsg struct {
	session, path string
	size          int64
	mod           time.Time
	entries       []transcript.Entry
	err           string
}

// keepEntries: the last ones deck keeps of a transcript
const keepEntries = 400

// pollEvery: how often the Agent tab checks its transcript for news
const pollEvery = 300 * time.Millisecond

type pollMsg struct{}

// whereTranscript: a session's transcript, and its harness (from its
// state file, see lib/agents.sh)
func whereTranscript(session string) (path, harness string) {
	a := source.ReadAgent(session)
	return a.Get("transcript"), a.Get("harness")
}

// pollTranscript: reads the selected row's agent's transcript, when the
// Agent tab shows it and the file changed since (nil otherwise)
func (m *model) pollTranscript() tea.Cmd {
	r := m.selected()
	if !m.detailOpen || m.tab != tabAgent || r == nil || r.Session == "" || m.where == nil {
		return nil
	}
	session := r.Session
	log := m.logs[session]
	if log != nil && log.static || m.reading[session] || m.pollArmed {
		return nil
	}
	var size int64
	var mod time.Time
	if log != nil {
		size, mod = log.size, log.mod
	}
	m.reading[session] = true
	where := m.where
	return func() tea.Msg {
		path, harness := where(session)
		msg := transcriptMsg{session: session, path: path, size: size, mod: mod}
		switch {
		case path == "" || path == "-":
			msg.err = "Its transcript is unknown"
			return msg
		case harness != "claude":
			msg.err = fmt.Sprintf("Can't read %s's transcripts", harness)
			return msg
		}
		st, err := os.Stat(path)
		if err != nil {
			msg.err = err.Error()
			return msg
		}
		if log != nil && st.Size() == size && st.ModTime().Equal(mod) {
			msg.entries = nil // unchanged
			msg.size = -1
			return msg
		}
		entries, err := transcript.Read(path)
		if err != nil {
			msg.err = err.Error()
			return msg
		}
		if len(entries) > keepEntries {
			entries = entries[len(entries)-keepEntries:]
		}
		msg.size, msg.mod, msg.entries = st.Size(), st.ModTime(), entries
		return msg
	}
}

// gotTranscript keeps what was read, and checks again in a moment (see
// pollMsg: unless the tab went, then the clock or a key starts it again)
func (m *model) gotTranscript(msg transcriptMsg) tea.Cmd {
	delete(m.reading, msg.session)
	m.pollArmed = true
	next := tea.Tick(pollEvery, func(time.Time) tea.Msg { return pollMsg{} })
	if msg.size == -1 { // unchanged
		return next
	}
	log := m.logs[msg.session]
	if log == nil {
		log = &agentLog{}
		m.logs[msg.session] = log
	}
	log.path, log.err = msg.path, msg.err
	if msg.err == "" {
		log.size, log.mod, log.entries = msg.size, msg.mod, msg.entries
	}
	log.lines = nil
	return next
}

// agentBusy: whether the Agent tab shows an agent at work (its spinner
// turns)
func (m *model) agentBusy() bool {
	r := m.selected()
	return m.detailOpen && m.tab == tabAgent && r != nil && r.Session != "" && r.Agent == "running"
}

// activity: what the agent does now, by its transcript's last entry: a
// tool running (no result yet), else thinking or writing
func activity(entries []transcript.Entry) string {
	if n := len(entries); n > 0 && entries[n-1].Kind == transcript.Tool {
		return "running " + entries[n-1].Name
	}
	return "thinking…"
}

// agentTab: the lines the Agent tab shows, oldest first
func (m *model) agentTab(session, state string, width int) []string {
	if session == "" {
		return []string{"", dim.Render("No agent on this: s starts one")}
	}
	log := m.logs[session]
	switch {
	case log == nil:
		return []string{"", dim.Render("Reading its transcript…")}
	case log.err != "":
		return []string{"", red.Render(log.err)}
	case len(log.entries) == 0:
		return []string{"", dim.Render("Nothing said yet")}
	}
	if log.lines == nil || log.width != width {
		log.lines, log.width = renderTranscript(log.entries, width), width
	}
	lines := log.lines
	if state == "running" {
		lines = append(lines[:len(lines):len(lines)], "", m.spin.View()+" "+blue.Render(activity(log.entries)))
	}
	return lines
}

// renderTranscript: as Claude Code shows it, roughly: my prompts after a
// ❯, its answers and tools after a ●, what tools returned under a ⎿
func renderTranscript(entries []transcript.Entry, width int) []string {
	var out []string
	hang := func(first, rest string, lines []string) {
		for i, l := range lines {
			lead := rest
			if i == 0 {
				lead = first
			}
			out = append(out, lead+l)
		}
	}
	for _, e := range entries {
		switch e.Kind {
		case transcript.Prompt:
			// On its background, the width across
			var lines []string
			for _, l := range wrap(e.Text, width-2, plain()) {
				lines = append(lines, prompt.Render(pad(l, width-2)))
			}
			out = append(out, "")
			hang(prompt.Render("❯ "), prompt.Render("  "), lines)
			out = append(out, "")
		case transcript.Text:
			hang(plain().Render("● "), "  ", markdown(e.Text, width-2, plain()))
			out = append(out, "")
		case transcript.Tool:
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
			first, _, _ := strings.Cut(strings.ReplaceAll(e.Text, "\t", "  "), "\n")
			if first == "" {
				first = "(nothing)"
			}
			out = append(out, dim.Render("  ⎿ ")+style.Render(cut(first, max(width-4, 1))))
			if e.Lines > 1 {
				out = append(out, dim.Render(fmt.Sprintf("    … +%d lines", e.Lines-1)))
			}
			out = append(out, "")
		case transcript.Compacted:
			out = append(out, dim.Render("— the context got compacted here —"), "")
		}
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
