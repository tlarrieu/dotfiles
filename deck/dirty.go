package main

import (
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// The selected row's uncommitted files, counted beside its branch in the
// bottom line (see viewBottom): asked git as it's selected, then every
// dirtyEvery, whatever its repository (local-work, the rows' own count,
// knows those watched alone, and lags)

// dirtyEvery: how often its files are counted; dirtyShare: at least that
// many times as long as counting takes (a large repository's: a second)
const (
	dirtyEvery = 2 * time.Second
	dirtyShare = 10
)

// dirty: what's uncommitted in row key's checkout, files (0: nothing, or
// not known), as last counted; next: when it's due again; asking: now
type dirty struct {
	key    string
	files  int
	next   time.Time
	asking bool
}

// dirtyMsg: row key's files counted, in took (failed: files -1)
type dirtyMsg struct {
	key   string
	files int
	took  time.Duration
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

// countDirty: the selected row's files counted, once due (another row:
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
		d.files, d.next = 0, time.Now().Add(dirtyEvery)
		return nil
	}
	d.asking = true
	key, sh := r.Key, m.sh
	return func() tea.Msg {
		start := time.Now()
		out, err := sh("work_uncommitted", dir)
		n, bad := strconv.Atoi(out)
		if err != nil || bad != nil {
			n = -1
		}
		return dirtyMsg{key, n, time.Since(start)}
	}
}

func (m *model) gotDirty(msg dirtyMsg) tea.Cmd {
	m.dirty.asking = false
	if r := m.selected(); r == nil || r.Key != msg.key { // (another row since: its own)
		return m.countDirty()
	}
	m.dirty.files, m.dirty.next = max(msg.files, 0), time.Now().Add(max(dirtyEvery, dirtyShare*msg.took))
	return nil
}

// dirtyMark: the selected row's uncommitted files, as its rows' count is
// drawn ("": none, or not counted yet)
func (m *model) dirtyMark() string {
	if r := m.selected(); r == nil || r.Key != m.dirty.key || m.dirty.files == 0 {
		return ""
	}
	return gChangesLocal + " " + itoa(m.dirty.files)
}
