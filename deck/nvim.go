package main

import (
	"context"
	"deck/diff"
	"deck/editor"
	"deck/files"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/glyphs"
	"deck/source"
	"deck/theme"
)

// t: neovim where the row's checked out, in deck's own terminal, whatever's
// open there elsewhere. A pull request checked out nowhere: an agent slot's
// worktree at its head, held while neovim runs. A ticket, an issue, nothing
// checked out: why told

// nvimDir: where t runs neovim on r: its checkout, an agent's row: its
// worktree ("", or gone: nowhere here)
func nvimDir(r *board.Row) string {
	if (r.Dir == "" || !files.DirExists(r.Dir)) && r.Session != "" {
		return source.ReadAgent(r.Session).Get("root")
	}
	return r.Dir
}

func (m *model) openNvim(r *board.Row) tea.Cmd {
	dir := nvimDir(r)
	if j := m.suspendedOn(r); j != nil {
		dir = j.dir
	}
	var args []string
	pr := detailRow(r)
	switch {
	case dir != "" && files.DirExists(dir):
	case r.Issue != nil, r.Ticket != nil, r.Head != nil && !r.Head.Team:
		m.say("Nothing checked out there (f: an agent on it, i: one on your prompt)")
		return nil
	case pr != nil && prRow(pr):
		args, dir = append(args, "--pr", prName(pr)), ""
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

// gitKey: ctrl+s, anywhere: fugitive's status, in neovim, of the row's
// checkout. Whatever's open (a dialog, a prompt, a mode) is as it was once
// neovim's over
func (m *model) gitKey() tea.Cmd {
	dir := ""
	if p := m.pool; p != nil {
		if p.sel < len(p.rows) && files.DirExists(p.rows[p.sel].Worktree) {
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
	editor.Run
	over bool // over whatever's open
	err  error
}

// nvimOver: it quit; err: its status, if not 0
type nvimOver struct{ err error }

// neovim: the one helper (nvim_at, kitty_at) tells, run
func (m *model) neovim(helper string, args ...string) tea.Cmd {
	sh := m.sh
	return func() tea.Msg {
		var msg nvimReady
		out, err := sh(helper, args...)
		if err == nil && out != "" {
			err = json.Unmarshal([]byte(out), &msg.Run)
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
		return m.runJob(newJob(msg.Run))
	}
	j.open = msg.Open
	return m.runJob(j)
}

func (m *model) gotNvimOver(msg nvimOver) tea.Cmd {
	m.nvimUp = false
	// (what was told: a box to bring back, for as long as was left)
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

// A neovim suspended (ctrl+z in it) is kept as a shell's job: t goes back to
// it, ctrl+s shows fugitive's status over what it had; ctrl+, to the settings'
// own. Deck quitting: they go too, once told (my nvim keeps no swap file:
// what's unsaved is lost)

// nvimJob: a neovim of deck's, with what runs it (fish, deck agent hold)
type nvimJob struct {
	suspendable
	dir  string
	pr   string   // the pull request its worktree was taken for
	sock string   // its server's, to tell it what to open ("": none)
	open []string // the Ex commands it's told on its way back

	settings bool // on deck's settings (ctrl+,): no row's, dir ""
}

// where: what it's told as
func (j *nvimJob) where() string {
	if j.settings {
		return "deck's settings"
	}
	return filepath.Base(j.dir)
}

// newJob: r's neovim, not started yet, listening on a socket of its own
func newJob(r editor.Run) *nvimJob {
	j := &nvimJob{dir: r.Dir, pr: r.PR}
	line := r.Line
	if run := os.Getenv("XDG_RUNTIME_DIR"); run != "" {
		j.sock = filepath.Join(run, fmt.Sprintf("deck-nvim-%d-%d", os.Getpid(), time.Now().UnixNano()))
		line = append(line[:len(line):len(line)], "--listen", j.sock) // its arguments last, held or not
	}
	j.suspendable = newSuspendable(r.Dir, line)
	j.resumed = j.tell
	return j
}

// tell: its server told what to open, the files an agent wrote meanwhile
// read anew first. Nothing answering (a prompt up): left as it is
func (j *nvimJob) tell() {
	if j.sock == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "nvim", "--server", j.sock, "--remote-expr", vimExecute(append([]string{"silent! checktime"}, j.open...))).Run()
}

func vimExecute(cmds []string) string {
	quoted := make([]string, len(cmds))
	for i, c := range cmds {
		quoted[i] = "'" + strings.ReplaceAll(c, "'", "''") + "'"
	}
	return "execute([" + strings.Join(quoted, ",") + "])"
}

type nvimStopped struct{ job *nvimJob }

// suspendedIn: the neovim suspended in dir (nil: none)
func (m *model) suspendedIn(dir string) *nvimJob {
	for _, j := range m.nvims {
		if !j.settings && j.dir == dir {
			return j
		}
	}
	return nil
}

// suspendedOn: the neovim that t and ctrl+s on r go back to, one a row: its
// checkout or pull request's worktree. The last one suspended (nil: none)
func (m *model) suspendedOn(r *board.Row) *nvimJob {
	if r == nil || len(m.nvims) == 0 {
		return nil
	}
	dirs, pr := []string{m.checkoutOf(r)}, ""
	if dir := nvimDir(r); files.DirExists(dir) {
		dirs = append(dirs, dir)
	} else if p := detailRow(r); r.Issue == nil && r.Ticket == nil && p != nil && prRow(p) {
		pr = prName(p)
	}
	for _, j := range slices.Backward(m.nvims) {
		if j.settings { // (a row checked out nowhere: dir "" too)
			continue
		}
		if slices.Contains(dirs, j.dir) || pr != "" && j.pr == pr {
			return j
		}
	}
	return nil
}

func (m *model) runJob(j *nvimJob) tea.Cmd {
	var left []*nvimJob
	for _, o := range m.nvims {
		if o != j {
			left = append(left, o)
		}
	}
	m.nvims = left
	m.nvimUp, m.nvimSince, m.title = true, time.Now(), nvimTitle
	return tea.Sequence(tea.SetWindowTitle(nvimTitle), m.job(j, func(stopped bool, err error) tea.Msg {
		if stopped {
			return nvimStopped{j}
		}
		return nvimOver{err}
	}))
}

func (m *model) gotNvimStopped(msg nvimStopped) tea.Cmd {
	cmd := m.gotNvimOver(nvimOver{})
	msg.job.open = nil
	m.nvims = append(m.nvims, msg.job)
	return cmd
}

// jobsMark: the neovims suspended, on the bottom line ("": none)
func (m *model) jobsMark() string {
	switch n := len(m.nvims); n {
	case 0:
		return ""
	case 1:
		return theme.Green.Render(glyphs.Nvim)
	default:
		return theme.Green.Render(glyphs.Nvim + " " + itoa(n))
	}
}

// nvimRunner: what m.job is
func nvimRunner(give func(func() error) error) func(*nvimJob, func(bool, error) tea.Msg) tea.Cmd {
	run := suspendRunner(give)
	return func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd { return run(&j.suspendable, done) }
}

// nvimSpot: where t opens a file: its path at line (the new code's), its old
// path at oldLine (the old code's, opened when the work deleted the file
// from the checkout). "", 0: no such side
type nvimSpot struct {
	path, from    string
	line, oldLine int
}

// nvimFile: the file t opens: line mode's, the cursor's line (on a
// removed one, the nearest added or kept one down, then up); on a diff's
// tab (Code, New), the file atop, at its first line in sight. ok
// false: none (another tab, the list alone)
func (m *model) nvimFile(r *board.Row) (s nvimSpot, ok bool) {
	var codes []diff.Row
	at := -1
	t := m.shownTab()
	switch {
	case m.lineOn():
		codes, at = m.paneCodes, m.lines.at
	case !m.detailShown() || !codeTab(t):
		return s, false
	case m.focused(): // a file at a time
		codes = m.paneCodes
		at = inSight(codes, m.scroll)
	default:
		i := m.fileAtop()
		if i < 0 {
			return s, false
		}
		for _, c := range m.tabCache.marks.Codes {
			if c.Path == m.paneFiles[i].Path {
				codes = append(codes, c)
			}
		}
		at = inSight(codes, m.scroll)
	}
	if at < 0 || at >= len(codes) {
		return s, false
	}
	s.path = codes[at].Path
	s.line = nearest(codes, at, func(c diff.Row) diff.Ref { return c.Right })
	s.oldLine = nearest(codes, at, func(c diff.Row) diff.Ref { return c.Left })
	if d := m.tabDiffOf(r, t); d != nil { // renamed: its old path
		for _, f := range d.Files {
			if f.Path == s.path && f.From != "" {
				s.from = f.From
			}
		}
	}
	return s, true
}

// inSight: the first of codes' lines under a window scrolled so (its file's
// head pinned atop), else the last one above it; -1: none (its head alone:
// that)
func inSight(codes []diff.Row, scroll int) int {
	last := -1
	for i, c := range codes {
		if c.File {
			continue
		}
		if c.At >= scroll+hunkTop {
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
func nearest(codes []diff.Row, at int, side func(diff.Row) diff.Ref) int {
	path := codes[at].Path
	for _, dir := range []int{1, -1} {
		for i := at; i >= 0 && i < len(codes) && codes[i].Path == path; i += dir {
			if ref := side(codes[i]); ref.Side != "" && ref.Num > 0 {
				return ref.Num
			}
		}
	}
	return 0
}
