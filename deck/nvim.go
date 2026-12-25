package main

import (
	"encoding/json"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// t: neovim where the row's checked out, run here, in deck's own terminal,
// whatever's open there elsewhere; deck at work behind it (see lend.go),
// back once it quits (nvim_at, see nvimat.go) or is suspended (ctrl+z, see
// nvimjob.go: t goes back to that one). A pull request checked out
// nowhere: an agent slot's worktree at its head, held while neovim runs. On
// a diff's tab, the file there (see nvimFile). A ticket, an issue, nothing
// checked out: why told

// nvimDir: where t runs neovim on r: its checkout, an agent's row: its
// worktree ("", or gone: nowhere here)
func nvimDir(r *board.Row) string {
	if (r.Dir == "" || !dirExists(r.Dir)) && r.Session != "" {
		return source.ReadAgent(r.Session).Get("root")
	}
	return r.Dir
}

// openNvim: t on r: where it's checked out; a pull request checked out
// nowhere, a worktree of its own (see nvimAt)
func (m *model) openNvim(r *board.Row) tea.Cmd {
	dir := nvimDir(r)
	if j := m.suspendedOn(r); j != nil {
		dir = j.dir
	}
	var args []string
	pr := detailRow(r)
	switch {
	case dir != "" && dirExists(dir):
	case r.Issue != nil, r.Ticket != nil:
		m.say("Nothing checked out there (f: an agent on it, i: one on your prompt)")
		return nil
	case pr != nil && prRow(pr):
		args, dir = append(args, "--pr", pr.Repo+"#"+itoa(pr.Number)), ""
		if d := m.diffs[diffKey(r)]; d != nil && d.head != "" {
			args = append(args, "--head", d.head)
		}
		m.say("Opening #%d in neovim, its own worktree…", pr.Number)
	default:
		m.say("Checked out nowhere here")
		return nil
	}
	if s, ok := m.nvimFile(r); ok {
		if s.path != "" {
			args = append(args, "--file", s.path)
		}
		if s.line > 0 {
			args = append(args, "--line", strconv.Itoa(s.line))
		}
		if s.from != "" {
			args = append(args, "--old-file", s.from)
		}
		if s.oldLine > 0 {
			args = append(args, "--old-line", strconv.Itoa(s.oldLine))
		}
	}
	if dir != "" {
		args = append(args, dir)
	}
	return m.neovim("nvim_at", args...)
}

// gitKey: ctrl+s, anywhere: fugitive's status, in neovim, of the checkout
// of the row I'm on (see checkoutOf), in the worktrees' view of the one
// selected there. Whatever's open (a dialog, a prompt, a mode) stays so:
// as it was once neovim's over
func (m *model) gitKey() tea.Cmd {
	dir := ""
	if p := m.pool; p != nil {
		if p.sel < len(p.rows) && dirExists(p.rows[p.sel].Worktree) {
			dir = p.rows[p.sel].Worktree
		}
	} else {
		dir = m.checkoutOf(m.selected())
		if j := m.suspendedOn(m.selected()); j != nil {
			dir = j.dir
		}
	}
	if dir == "" {
		m.say("Checked out nowhere here: no changes to stage")
		return nil
	}
	ready := m.neovim("nvim_at", "--git", dir)
	return func() tea.Msg {
		msg := ready().(nvimReady)
		msg.over = true
		return msg
	}
}

// nvimReady: the neovim to run in deck's terminal (none: one brought up)
type nvimReady struct {
	running
	over bool // over whatever's open (see gitKey)
	err  error
}

// nvimOver: it quit (err: its status, if not 0)
type nvimOver struct{ err error }

// neovim: the one helper (nvim_at, kitty_at) tells, run
func (m *model) neovim(helper string, args ...string) tea.Cmd {
	sh := m.sh
	return func() tea.Msg {
		var msg nvimReady
		out, err := sh(helper, args...)
		if err == nil && out != "" {
			err = json.Unmarshal([]byte(out), &msg.running)
		}
		msg.err = err
		return msg
	}
}

func (m *model) gotNvimReady(msg nvimReady) tea.Cmd {
	switch {
	case msg.err != nil:
		m.failed("No neovim: %v", msg.err)
		return nil
	case len(msg.Line) == 0 || m.nvimUp || !msg.over && m.dialogOpen("Neovim"):
		return nil
	}
	j := m.suspendedIn(msg.Dir)
	if j == nil {
		return m.runJob(newJob(msg.running))
	}
	j.open = msg.Open
	return m.runJob(j)
}

func (m *model) gotNvimOver(msg nvimOver) tea.Cmd {
	m.nvimUp = false
	// (what was told, a box to bring back: for as long as was left)
	away := time.Since(m.nvimSince)
	m.noteUntil = m.noteUntil.Add(away)
	if m.discard != nil {
		m.discard.until = m.discard.until.Add(away)
	}
	if msg.err != nil {
		m.failed("nvim: %v", msg.err)
	}
	return tea.EnableMouseCellMotion
}

// nvimSpot: where t opens a file: its path at line, the new code's; its
// old path at oldLine, the old code's (opened when the file's not in
// the checkout: the work deleted it, see nvimAt). "", 0: no such side
type nvimSpot struct {
	path, from    string
	line, oldLine int
}

// nvimFile: the file t opens: line mode's, the cursor's line (on a
// removed one, the nearest added or kept one down, then up); on a diff's
// tab (Code, Pending), the file atop, at its first line in sight. ok
// false: none (another tab, the list alone)
func (m *model) nvimFile(r *board.Row) (s nvimSpot, ok bool) {
	var codes []codeRow
	at := -1
	t := m.shownTab()
	switch {
	case m.lineOn():
		codes, at = m.paneCodes, m.lines.at
	case !m.detailShown() || t != tabDiff && t != tabPending:
		return s, false
	case m.focused(): // (a file at a time, see focus.go)
		codes = m.paneCodes
		at = inSight(codes, m.scroll)
	default:
		i := m.fileAtop()
		if i < 0 {
			return s, false
		}
		for _, c := range m.tabCache.marks.codes {
			if c.path == m.paneFiles[i].path {
				codes = append(codes, c)
			}
		}
		at = inSight(codes, m.scroll)
	}
	if at < 0 || at >= len(codes) {
		return s, false
	}
	s.path = codes[at].path
	s.line = nearest(codes, at, func(c codeRow) lineRef { return c.right })
	s.oldLine = nearest(codes, at, func(c codeRow) lineRef { return c.left })
	if d := m.diffs[diffKey(r)]; d != nil { // (renamed: its old path)
		for _, f := range d.files {
			if f.path == s.path && f.from != "" {
				s.from = f.from
			}
		}
	}
	return s, true
}

// inSight: the first of codes' lines under a window scrolled so (its
// file's head pinned atop, see hunkTop), else the last one above it; -1:
// none (its head alone: that)
func inSight(codes []codeRow, scroll int) int {
	last := -1
	for i, c := range codes {
		if c.file {
			continue
		}
		if c.at >= scroll+hunkTop {
			return i
		}
		last = i
	}
	if last < 0 && len(codes) > 0 {
		return 0
	}
	return last
}

// nearest: the line number on a side (side: a row's ref there) of codes'
// row at, else of the nearest row of its file that has one, down first,
// then up (0: none)
func nearest(codes []codeRow, at int, side func(codeRow) lineRef) int {
	path := codes[at].path
	for _, dir := range []int{1, -1} {
		for i := at; i >= 0 && i < len(codes) && codes[i].path == path; i += dir {
			if ref := side(codes[i]); ref.side != "" && ref.num > 0 {
				return ref.num
			}
		}
	}
	return 0
}
