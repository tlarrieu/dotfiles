package main

import (
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// The Pending tab: the work in a row's checkout not on origin yet, to review
// before it goes: its unpushed commits, uncommitted changes and untracked
// files, as one diff. Shown only with something in it, right after the Agent
// tab. A branch never pushed, one with nothing of its own on origin (the
// default branch), or a ticket's checkout whose pushed work is on a pull
// request: no Code tab. A pull request's row: its agent's checkout's. Fetched
// as the pane shows the row, past diffFresh (at once when its checkout's row
// changes)

// pendingDir: the checkout r's pending work is in ("": none); a pull
// request's, its agent's, else the only one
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

func pendingKey(dir string) string {
	if dir == "" || !dirExists(dir) {
		return ""
	}
	return "pending:" + dir
}

func (m *model) pendingOf(r *board.Row) *rowDiff {
	return m.diffs[pendingKey(m.pendingDir(r))]
}

func (m *model) pendingAwaited(r *board.Row) bool {
	return workDiff(r) && pendingKey(m.pendingDir(r)) != "" && m.pendingOf(r) == nil
}

// pendingShown: whether r has its Pending tab: fetched, something in it, or
// why it failed. Local work's is there already while it's fetched, so the
// tabs don't shift under it
func (m *model) pendingShown(r *board.Row) bool {
	if m.pendingAwaited(r) {
		return true
	}
	d := m.pendingOf(r)
	return d != nil && (d.err != "" || len(d.files)+d.left > 0)
}

// fetchPending: the shown row's pending work, when missing or past diffFresh
// (failed: errRetry)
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
	sh, args := m.sh, append([]string{dir}, m.ticketBranches(dir)...)
	return func() tea.Msg {
		out, err := sh("work_pending", args...)
		if err != nil {
			return diffMsg{key: key, err: "git diff failed: " + whyOf(out, err)}
		}
		head, rest, _ := strings.Cut(out, "\n")
		rest, latest, _ := strings.Cut("\n"+rest, "\n# uncommitted\n") // no diff's line starts so
		rest, _, bare := strings.Cut(rest, "\n# all uncommitted")
		d := parseDiff(rest)
		d.bare = bare
		if latest != "" {
			d.uncommitted = parseDiff(latest)
		}
		d.unpushed = head == "# base unpushed"
		d.whole = d.unpushed || head == "# base whole"
		return diffMsg{key: key, d: d}
	}
}

// ticketBranches: the pull requests' branches, for a ticket's checkout: what's
// on them is on their Code tabs, not the ticket's too. By dir, as its pending
// work is kept: the pull request sharing the checkout may fetch it first
func (m *model) ticketBranches(dir string) []string {
	if !slices.ContainsFunc(m.rows, func(r *board.Row) bool { return r.Ticket != nil && r.Dir == dir }) {
		return nil
	}
	var out []string
	for _, r := range m.rows {
		if r.Number != 0 && r.Branch != "" && !slices.Contains(out, r.Branch) {
			out = append(out, r.Branch)
		}
	}
	return out
}

func (m *model) pendingContent(r *board.Row, width int) []string {
	return m.pendingTab(r, tabPending, m.pendingOf(r), width)
}

// The Uncommitted tab: of the pending work, what no commit has: the agent's
// latest go, commits piling up under it. Not with no commit pending: the
// Pending tab is just that

// uncommittedOf: nil: nothing, or no commit pending
func (m *model) uncommittedOf(r *board.Row) *rowDiff {
	if p := m.pendingOf(r); p != nil {
		return p.uncommitted
	}
	return nil
}

func (m *model) uncommittedShown(r *board.Row) bool {
	d := m.uncommittedOf(r)
	return d != nil && len(d.files)+d.left > 0
}

func (m *model) uncommittedCount(r *board.Row) string {
	if d := m.uncommittedOf(r); d != nil {
		return pillCount(len(d.files) + d.left)
	}
	return ""
}

func (m *model) uncommittedContent(r *board.Row, width int) []string {
	return m.pendingTab(r, tabUncommitted, m.uncommittedOf(r), width)
}

func (m *model) pendingTab(r *board.Row, tab int, d *rowDiff, width int) []string {
	m.paneHunks, m.paneFiles = nil, nil // its own, once built
	switch {
	case d == nil:
		return underCard([]string{m.spin.View() + " " + blue.Render("reading "+filepath.Base(m.pendingDir(r)))}, width)
	case d.err != "" && len(d.files) == 0:
		return underCard(wrap(d.err, width-4, red), width)
	}
	threads := append(m.noteThreads(r, tab), m.lineMarks(r, tab)...)
	return m.diffBuilt(r, tab, width, d, threads, m.searchView(codeView{focus: m.full()}))
}

func (m *model) pendingCount(r *board.Row) string {
	if d := m.pendingOf(r); d != nil && (d.err == "" || !d.at.IsZero()) {
		return pillCount(len(d.files) + d.left)
	}
	return ""
}
