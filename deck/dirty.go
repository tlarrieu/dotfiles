package main

import (
	"encoding/json"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"deck/board"
	"deck/source"
	"deck/work"
)

// The selected row's uncommitted changes, beside its branch, as nvim's
// statusline draws them. Counted when selected, then every dirtyEvery.
// Agents' checkouts too.

// dirtyEvery: how often a checkout is counted. dirtyShare: waits at least
// that many times as long as a count takes (a large repository's runs on
// several cores).
const (
	dirtyEvery  = 2 * time.Second
	dirtyShare  = 45
	agentsEvery = 10 * time.Second
)

// dirty: a checkout's changes as last counted. No files: nothing, or not
// known.
type dirty struct {
	key string
	work.Changes
	next   time.Time
	asking bool
}

type dirtyMsg struct {
	key string
	dirCount
}

// dirCount: what dir has uncommitted. failed: not told.
type dirCount struct {
	dir     string
	changes work.Changes
	began   time.Time
	took    time.Duration
	failed  bool
	next    time.Time
}

func countIn(sh func(string, ...string) (string, error), dir string) dirCount {
	c := dirCount{dir: dir, began: time.Now()}
	out, err := sh("work_uncommitted", dir)
	if err != nil || json.Unmarshal([]byte(out), &c.changes) != nil {
		c.changes, c.failed = work.Changes{}, true
	}
	c.took = time.Since(c.began)
	return c
}

type countedMsg dirCount

// agentDirs: each agent's checkout, mapped to the row its changes are told
// on.
func (m *model) agentDirs() map[*board.Row]string {
	rows := map[string]*board.Row{}
	for _, r := range m.rows {
		s := agentAt(r)
		if o := rows[s]; s != "" && (o == nil || (o.Ticket != nil || o.Issue != nil) && r.Ticket == nil && r.Issue == nil) {
			rows[s] = r
		}
	}
	out := map[*board.Row]string{}
	for _, r := range rows {
		if dir := m.checkoutOf(r); dir != "" {
			out[r] = dir
		}
	}
	return out
}

// countAgents: counts the agents' checkouts, the longest due first, one at a
// time; none behind neovim.
func (m *model) countAgents() tea.Cmd {
	if m.nvimUp || m.counting {
		return nil
	}
	now, due, there := time.Now(), "", map[string]bool{}
	for _, dir := range m.agentDirs() {
		there[dir] = true
		if c := m.counts[dir]; !now.Before(c.next) && (due == "" || c.next.Before(m.counts[due].next)) {
			due = dir
		}
	}
	forget(m.counts, there)
	if due == "" {
		return nil
	}
	m.counting = true
	sh := m.sh
	return func() tea.Msg { return countedMsg(countIn(sh, due)) }
}

func (m *model) gotCounted(msg countedMsg) tea.Cmd {
	m.counting = false
	m.keepCount(dirCount(msg))
	return m.countAgents()
}

// keepCount: keeps c on its rows at once. failed: the last count stays.
func (m *model) keepCount(c dirCount) {
	c.next = time.Now().Add(max(agentsEvery, dirtyShare*c.took))
	if was, ok := m.counts[c.dir]; c.failed && ok {
		c.changes, c.failed = was.changes, was.failed
	}
	if c.began.Before(m.pushedAt[c.dir]) { // may have been counted before it was pushed
		c.changes.Ahead = 0
	}
	if m.counts == nil {
		m.counts = map[string]dirCount{}
	}
	m.counts[c.dir] = c
	m.tellCounts()
}

// tellCounts: the agents' rows get their counted changes, over local-work's.
// Commits to push on an agent's own row alone: local-work leaves out default
// branches and repositories not followed, but knows what's merged elsewhere.
func (m *model) tellCounts() {
	if len(m.counts) == 0 {
		return
	}
	for r, dir := range m.agentDirs() {
		if c, ok := m.counts[dir]; ok && !c.failed {
			r.Changed, r.Lines = c.changes.Files, board.Lines{Added: c.changes.Added, Changed: c.changes.Changed, Removed: c.changes.Removed}
			if strings.HasPrefix(r.Key, "agent:") {
				r.Ahead = c.changes.Ahead
			}
		}
	}
}

// checkoutOf: where r's work is checked out. "": nowhere here.
func (m *model) checkoutOf(r *board.Row) string {
	if r == nil {
		return ""
	}
	dir := m.pendingDir(r)
	if !dirExists(dir) && r.Session != "" {
		dir = source.ReadAgent(r.Session).Get("root")
	}
	if !dirExists(dir) {
		return ""
	}
	return dir
}

// countDirty: counts the selected row's changes when due (a new row: at
// once). One count at a time; none behind neovim.
func (m *model) countDirty() tea.Cmd {
	r, d := m.selected(), &m.dirty
	if r == nil || m.nvimUp || d.asking || d.key == r.Key && time.Now().Before(d.next) {
		return nil
	}
	if d.key != r.Key {
		*d = dirty{key: r.Key}
	}
	dir := m.checkoutOf(r)
	if dir == "" {
		d.Changes, d.next = work.Changes{}, time.Now().Add(dirtyEvery)
		return nil
	}
	d.asking = true
	key, sh := r.Key, m.sh
	return func() tea.Msg { return dirtyMsg{key, countIn(sh, dir)} }
}

func (m *model) gotDirty(msg dirtyMsg) tea.Cmd {
	m.dirty.asking = false
	m.keepCount(msg.dirCount)
	if r := m.selected(); r == nil || r.Key != msg.key {
		return m.countDirty()
	}
	if !msg.failed {
		m.dirty.Changes = msg.changes
	}
	m.dirty.next = time.Now().Add(max(dirtyEvery, dirtyShare*msg.took))
	return nil
}

type changeMark struct {
	text  string
	style lipgloss.Style
}

// changeMarks: +added ~changed -removed, as nvim's statusline draws them. No
// line counts (an empty file, a binary, a mode): the files count instead.
func changeMarks(count func(int) string, files, added, changed, removed int) []changeMark {
	var out []changeMark
	for _, c := range []struct {
		n     int
		sign  string
		style lipgloss.Style
	}{{added, "+", green}, {changed, "~", yellow}, {removed, "-", red}} {
		if c.n > 0 {
			out = append(out, changeMark{c.sign + count(c.n), c.style})
		}
	}
	if len(out) == 0 && files > 0 {
		return []changeMark{{gChangesLocal + " " + itoa(files), yellow}}
	}
	return out
}

func shortCount(n int) string {
	if n >= 1000 {
		return itoa(n/1000) + "k"
	}
	return itoa(n)
}

// dirtyMark: the selected row's changes for the bottom line. "": none, or
// not counted yet.
func (m *model) dirtyMark() string {
	d := m.dirty
	if r := m.selected(); r == nil || r.Key != d.key || d.Files == 0 {
		return ""
	}
	var out []string
	for _, c := range changeMarks(itoa, d.Files, d.Added, d.Changes.Changed, d.Removed) {
		out = append(out, c.style.Render(c.text))
	}
	return strings.Join(out, " ")
}
