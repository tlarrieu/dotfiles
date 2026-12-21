package main

import (
	"os"
	"path/filepath"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// T: neovim where the row's checked out, in a kitty window (deck nvim-at,
// see nvimat.go): the agent on it, its own window's; on the Code tab, the
// file there (see nvimFile). Nothing checked out: why told

// openNvim: T on r
func (m *model) openNvim(r *board.Row) tea.Cmd {
	dir := r.Dir
	if (dir == "" || !dirExists(dir)) && r.Session != "" { // (an agent's row: its worktree)
		dir = source.ReadAgent(r.Session).Get("root")
	}
	if dir == "" || !dirExists(dir) {
		switch {
		case r.Issue != nil, r.Ticket != nil:
			m.say("Nothing checked out there (f: an agent on it, i: one on your prompt)")
		case r.URL != "":
			m.say("Checked out nowhere here (o: its page on GitHub)")
		default:
			m.say("Checked out nowhere here")
		}
		return nil
	}
	var args []string
	if r.Session != "" {
		args = append(args, "--agent", r.Session)
	}
	if path, line, old := m.nvimFile(r, dir); path != "" {
		args = append(args, "--file", path)
		if line > 0 {
			args = append(args, "--line", strconv.Itoa(line))
		}
		if old {
			args = append(args, "--old")
		}
	}
	m.run(nil, "nvim-at", append(args, dir)...)
	return nil
}

// nvimFile: the file T opens, relative to dir, at a line (0: its top):
// line mode's, the cursor's (the new code's line; on a removed one, the
// nearest added or kept one); on a diff's tab (Code, Pending), the file
// atop, at its first line in sight. Gone from dir (the work deleted it):
// its old path, its old code's line, old true (its revision at the base,
// see nvimAt). "": none (another tab, the list alone)
func (m *model) nvimFile(r *board.Row, dir string) (path string, line int, old bool) {
	var codes []codeRow
	at := -1
	t := m.shownTab()
	switch {
	case m.lineOn():
		codes, at = m.paneCodes, m.lines.at
	case !m.detailShown() || t != tabDiff && t != tabPending:
		return "", 0, false
	case m.focused(): // (a file at a time, see focus.go)
		codes = m.paneCodes
		at = inSight(codes, m.scroll)
	default:
		i := m.fileAtop()
		if i < 0 {
			return "", 0, false
		}
		for _, c := range m.tabCache.marks.codes {
			if c.path == m.paneFiles[i].path {
				codes = append(codes, c)
			}
		}
		at = inSight(codes, m.scroll)
	}
	if at < 0 || at >= len(codes) {
		return "", 0, false
	}
	path = codes[at].path
	if _, err := os.Stat(filepath.Join(dir, path)); err == nil {
		return path, nearest(codes, at, func(c codeRow) lineRef { return c.right }), false
	}
	if d := m.diffs[diffKey(r)]; d != nil { // (renamed away: its old path)
		for _, f := range d.files {
			if f.path == path && f.from != "" {
				path = f.from
			}
		}
	}
	return path, nearest(codes, at, func(c codeRow) lineRef { return c.left }), true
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
