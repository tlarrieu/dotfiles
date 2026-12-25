package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// A project asked for from outside (awesome's keys): shows the agent in its
// checkout, starting one if none. Of several, the one needing me most, else
// the latest. Asked again from deck: the next.

// projectMsg: the checkout asked for. next: deck already focused.
type projectMsg struct {
	dir  string
	next bool
}

// askedMsg: an agent's session, a project's path, or "next" alone.
func askedMsg(asked string) tea.Msg {
	if !strings.HasPrefix(asked, "/") {
		return showMsg(asked)
	}
	dir, next, _ := strings.Cut(asked, "\n")
	return projectMsg{strings.TrimSpace(dir), strings.TrimSpace(next) == "next"}
}

// checkoutRoot: the checkout dir is in, as its agent tells it; dir when
// none.
func checkoutRoot(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for at := dir; at != filepath.Dir(at); at = filepath.Dir(at) {
		if _, err := os.Stat(filepath.Join(at, ".git")); err == nil {
			return at
		}
	}
	return dir
}

// agentsIn: the agents' rows in the checkout at dir: those needing me first,
// the most urgent, then the latest.
func (m *model) agentsIn(dir string) []*board.Row {
	var out []*board.Row
	for _, r := range m.rows {
		if r.Session != "" && source.ReadAgent(r.Session).Get("root") == dir &&
			!slices.ContainsFunc(out, func(o *board.Row) bool { return o.Session == r.Session }) {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b *board.Row) int {
		switch {
		case a.NeedsMe != b.NeedsMe:
			return b2i(b.NeedsMe) - b2i(a.NeedsMe)
		case a.NeedsMe && a.Level != b.Level:
			return b2i(b.Level.Over(a.Level)) - b2i(a.Level.Over(b.Level))
		}
		return b.Since.Compare(a.Since)
	})
	return out
}

// openProject: shows the project asked for, starting an agent there if need
// be. Waits while neovim is up; nothing done while a dialog is open.
func (m *model) openProject(msg projectMsg) tea.Cmd {
	dir := checkoutRoot(msg.dir)
	name := filepath.Base(dir)
	switch home, _ := os.UserHomeDir(); {
	case m.nvimUp:
		m.project = &msg
		return nil
	case m.dialogUp():
		m.say("%s: not shown (a dialog's open)", name)
		return nil
	case !dirExists(dir):
		m.warn("No such project: %s", msg.dir)
		return nil
	case dir == home: // no project set: no agent loose at home
		m.warn("No current project (see ~/.project)")
		return nil
	}
	if there := m.agentsIn(dir); len(there) > 0 {
		at := 0
		if cur := m.selected(); msg.next && cur != nil {
			at = (slices.IndexFunc(there, func(r *board.Row) bool { return r.Session == cur.Session }) + 1) % len(there)
		}
		m.startedIn = ""
		m.wanted, m.wantedAt = there[at].Session, time.Now()
		return m.showWanted()
	}
	if m.startedIn != dir || time.Since(m.startedAt) > showWait { // asked twice: one agent
		if m.run([]string{"AGENT_DIR=" + dir, "AGENT_IN_PLACE=yes"}, "agent-spawn") == nil {
			return nil
		}
		m.startedIn, m.startedAt = dir, time.Now()
	}
	return nil
}

func (m *model) showStarted() tea.Cmd {
	if m.startedIn == "" {
		return nil
	}
	if time.Since(m.startedAt) > showWait {
		m.startedIn = ""
		return nil
	}
	there := m.agentsIn(m.startedIn)
	if len(there) == 0 {
		return nil
	}
	m.startedIn = ""
	m.wanted, m.wantedAt = there[0].Session, time.Now()
	return m.showWanted()
}

// dialogUp: whether something typed or picked would be lost by showing
// another row.
func (m *model) dialogUp() bool {
	return m.confirm != nil || m.ask != nil || m.answer != nil || m.picker != nil || m.filtering || m.search.typing
}
