package main

import (
	"cmp"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The Pending tab: the work in a row's checkout not on origin yet, to
// review before it goes: its commits no remote branch has, what's
// uncommitted, files untracked (as added), as one diff (work_pending),
// its files as the Code tab's. Right after the Agent tab,
// shown only with something in it. A branch never pushed, or
// nothing of its own on origin (the default branch): all its work (the
// Code tab's, then: that one not shown, see codeShown). A pull
// request's row: its agent's checkout's (see pendingDir). Fetched as the
// pane shows the row, whatever its tab (its pill: there or not), again
// past diffFresh (its checkout's row changed: at once, see setRows)

// pendingDir: the checkout r's pending work is in ("": none): its own;
// a pull request's, the one under it its agent's in (else the only one)
func (m *model) pendingDir(r *board.Row) string {
	if r == nil {
		return ""
	}
	if r.Dir != "" {
		return r.Dir
	}
	if detailKey(r) == "" {
		return ""
	}
	var dirs []string
	for _, c := range m.rows {
		if c.Parent != r || c.Dir == "" {
			continue
		}
		if r.Session != "" && c.Session == r.Session {
			return c.Dir
		}
		dirs = append(dirs, c.Dir)
	}
	if len(dirs) == 1 {
		return dirs[0]
	}
	return ""
}

// pendingKey: what r's pending work is kept by, in diffs ("": none)
func pendingKey(dir string) string {
	if dir == "" || !dirExists(dir) {
		return ""
	}
	return "pending:" + dir
}

// pendingOf: r's pending work, as fetched (nil: not yet, or none)
func (m *model) pendingOf(r *board.Row) *rowDiff {
	return m.diffs[pendingKey(m.pendingDir(r))]
}

// pendingAwaited: whether r's work's pending work is still to be fetched
// (its checkout there, see pendingKey)
func (m *model) pendingAwaited(r *board.Row) bool {
	return workDiff(r) && pendingKey(m.pendingDir(r)) != "" && m.pendingOf(r) == nil
}

// pendingShown: whether r has its Pending tab: fetched, something in it
// (or why it failed); local work's there already while it's fetched (its
// pill not showing up late, the tabs shifting under it: see codeShown)
func (m *model) pendingShown(r *board.Row) bool {
	if m.pendingAwaited(r) {
		return true
	}
	d := m.pendingOf(r)
	return d != nil && (d.err != "" || len(d.files)+d.left > 0)
}

// fetchPending: the shown row's pending work, the pane showing it, when
// missing or past diffFresh (failed: errRetry)
func (m *model) fetchPending() tea.Cmd {
	dir := m.pendingDir(m.selected())
	key := pendingKey(dir)
	if key == "" || !m.detailShown() || m.fetching[key] {
		return nil
	}
	var f *fetched
	if d := m.diffs[key]; d != nil {
		f = &d.fetched
	}
	if !m.stale(f, diffFresh) {
		return nil
	}
	m.fetching[key] = true
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("work_pending", dir)
		if err != nil {
			return diffMsg{key: key, err: "git diff failed: " + firstLine(cmp.Or(out, err.Error()))}
		}
		head, rest, _ := strings.Cut(out, "\n")
		d := parseDiff(rest)
		d.unpushed = head == "# base unpushed"
		d.whole = d.unpushed || head == "# base whole"
		return diffMsg{key: key, d: d}
	}
}

// pendingContent: the Pending tab's lines, r's
func (m *model) pendingContent(r *board.Row, width int) []string {
	d := m.pendingOf(r)
	m.paneHunks, m.paneFiles = nil, nil // (its own, once built: see diffBuilt)
	switch {
	case d == nil:
		return underCard([]string{m.spin.View() + " " + blue.Render("reading "+filepath.Base(m.pendingDir(r)))}, width)
	case d.err != "" && len(d.files) == 0:
		return underCard(wrap(d.err, width-4, red), width)
	}
	threads := append(m.noteThreads(r, tabPending), m.lineMarks(r, tabPending)...)
	return m.diffBuilt(r, tabPending, width, d, threads, m.searchView(codeView{focus: m.full()}))
}

// pendingCount: the Pending tab's pill's count, its files (" 3")
func (m *model) pendingCount(r *board.Row) string {
	if d := m.pendingOf(r); d != nil && d.err == "" {
		return pillCount(len(d.files) + d.left)
	}
	return ""
}
