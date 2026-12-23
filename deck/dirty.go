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

// What the selected row's checkout has uncommitted, beside its branch in the
// bottom line, drawn as my nvim's statusline does a buffer's: lines added,
// changed, removed since the last commit, staged or not (see viewBottom): asked git as it's selected, then every
// dirtyEvery, whatever its repository (local-work, the rows' own count,
// knows those watched alone, their default branch aside, and lags). The rows
// of agents too, whatever's selected (see countAgents)

// dirtyEvery: how often it's counted; dirtyShare: at least that
// many times as long as counting takes (a large repository's, its files
// untracked looked for everywhere, on several cores at once: a second of
// them, each half a minute)
const (
	dirtyEvery = 2 * time.Second
	dirtyShare = 45
	// agentsEvery: as dirtyEvery, of the other rows' agents' checkouts
	agentsEvery = 10 * time.Second
)

// dirty: what's uncommitted in row key's checkout (no files: nothing, or
// not known), as last counted; next: when it's due again; asking: now
type dirty struct {
	key string
	work.Changes
	next   time.Time
	asking bool
}

// dirtyMsg: row key's counted, in dir, in took (failed: none)
type dirtyMsg struct {
	key string
	dirCount
}

// dirCount: what dir has uncommitted, counted in took (failed: not told)
type dirCount struct {
	dir     string
	changes work.Changes
	took    time.Duration
	failed  bool
	next    time.Time // (when it's due again)
}

// countIn: dir's changes counted
func countIn(sh func(string, ...string) (string, error), dir string) dirCount {
	c, start := dirCount{dir: dir}, time.Now()
	out, err := sh("work_uncommitted", dir)
	if err != nil || json.Unmarshal([]byte(out), &c.changes) != nil {
		c.changes, c.failed = work.Changes{}, true
	}
	c.took = time.Since(start)
	return c
}

// countedMsg: an agent's checkout counted (see countAgents)
type countedMsg dirCount

// agentDirs: the agents' checkouts, each the row told its changes: its
// agent's (a pull request's, its own), else its ticket's, its issue's
func (m *model) agentDirs() map[*board.Row]string {
	rows := map[string]*board.Row{}
	for _, r := range m.rows {
		if o := rows[r.Session]; r.Session != "" && (o == nil || (o.Ticket != nil || o.Issue != nil) && r.Ticket == nil && r.Issue == nil) {
			rows[r.Session] = r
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

// countAgents: the agents' checkouts' changes counted, the longest due
// first, one at a time (the selected row's, countDirty's, beside it); none
// behind neovim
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

// keepCount: c kept, on its rows at once; failed: as last counted
func (m *model) keepCount(c dirCount) {
	c.next = time.Now().Add(max(agentsEvery, dirtyShare*c.took))
	if was, ok := m.counts[c.dir]; c.failed && ok {
		c.changes, c.failed = was.changes, was.failed
	}
	if m.counts == nil {
		m.counts = map[string]dirCount{}
	}
	m.counts[c.dir] = c
	m.tellCounts()
}

// tellCounts: the agents' rows with their checkout's changes as counted
// here, over local-work's
func (m *model) tellCounts() {
	if len(m.counts) == 0 {
		return
	}
	for r, dir := range m.agentDirs() {
		if c, ok := m.counts[dir]; ok && !c.failed {
			r.Changed, r.Lines = c.changes.Files, board.Lines{Added: c.changes.Added, Changed: c.changes.Changed, Removed: c.changes.Removed}
		}
	}
}

// checkoutOf: where r's work is checked out (a pull request's: its agent's,
// see pendingDir; an agent's: its worktree); "": nowhere here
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

// countDirty: the selected row's changes counted, once due (another row:
// at once), one count at a time; none behind neovim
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
	m.keepCount(msg.dirCount)                            // (its row, an agent's: the same)
	if r := m.selected(); r == nil || r.Key != msg.key { // (another row since: its own)
		return m.countDirty()
	}
	if !msg.failed { // (else as last counted)
		m.dirty.Changes = msg.changes
	}
	m.dirty.next = time.Now().Add(max(dirtyEvery, dirtyShare*msg.took))
	return nil
}

// changeMark: a part of a checkout's changes as drawn, its color
type changeMark struct {
	text  string
	style lipgloss.Style
}

// changeMarks: a checkout's changes, as nvim's statusline draws them: +added
// ~changed -removed, those there are; no line of them (an empty file, a
// binary, a mode; not told): its files, counted. count: how a number's written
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

// shortCount: n, thousands as such (1k), for the list: its column is as wide
// as its widest row's, titles cut for it
func shortCount(n int) string {
	if n >= 1000 {
		return itoa(n/1000) + "k"
	}
	return itoa(n)
}

// dirtyMark: the selected row's changes, for the bottom line ("": none, or
// not counted yet)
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
