package main

import (
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// T: neovim where the row's checked out, in a kitty window (deck nvim-at,
// see nvimat.go): the agent on it, its own window's; a pull request
// checked out nowhere, an agent slot's worktree at its head, held while
// neovim runs. On a diff's tab, the file there (see nvimFile). A ticket,
// an issue, nothing checked out: why told

// openNvim: T on r: where it's checked out; a pull request checked out
// nowhere, a worktree of its own (see nvim-at --pr)
func (m *model) openNvim(r *board.Row) tea.Cmd {
	dir := r.Dir
	if (dir == "" || !dirExists(dir)) && r.Session != "" { // (an agent's row: its worktree)
		dir = source.ReadAgent(r.Session).Get("root")
	}
	var args []string
	pr := detailRow(r)
	switch {
	case dir != "" && dirExists(dir):
		if r.Session != "" {
			args = append(args, "--agent", r.Session)
		}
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
	m.run(nil, "nvim-at", args...)
	return nil
}

// nvimSpot: where T opens a file: its path at line, the new code's; its
// old path at oldLine, the old code's (opened when the file's not in
// the checkout: the work deleted it, see nvim-at). "", 0: no such side
type nvimSpot struct {
	path, from    string
	line, oldLine int
}

// nvimFile: the file T opens: line mode's, the cursor's line (on a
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
