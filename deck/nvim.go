package main

import (
	"cmp"
	"context"
	"deck/agents"
	"deck/work"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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
	if (r.Dir == "" || !dirExists(r.Dir)) && r.Session != "" {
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
	case dir != "" && dirExists(dir):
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

// where: what it's told as, and the key back to it
func (j *nvimJob) where() (name, key string) {
	if j.settings {
		return "deck's settings", "ctrl+,"
	}
	return filepath.Base(j.dir), "t there"
}

// newJob: r's neovim, not started yet, listening on a socket of its own
func newJob(r running) *nvimJob {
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
	if dir := nvimDir(r); dirExists(dir) {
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
	name, key := msg.job.where()
	m.say("Neovim suspended in %s · %s: back to it", name, key)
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
	var codes []codeRow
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
	if d := m.tabDiffOf(r, t); d != nil { // renamed: its old path
		for _, f := range d.files {
			if f.path == s.path && f.from != "" {
				s.from = f.from
			}
		}
	}
	return s, true
}

// inSight: the first of codes' lines under a window scrolled so (its file's
// head pinned atop), else the last one above it; -1: none (its head alone:
// that)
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

// What they run: nvim_at, a helper of its own, tells it

// running: a neovim run in deck's terminal, in Dir. Without Dir, a kitty
// window is brought up.
type running struct {
	Dir  string
	Line []string
	Open []string
	PR   string // owner/repo#number; "": none
}

// nvimAt: the neovim run in a directory, in deck's terminal. A --file
// deleted from the work opens --old-file at --old-line, read-only at the
// base. --pr: the agent slot's worktree at the head.
func nvimAt(args []string) (r running, err error) {
	fs := flag.NewFlagSet("nvim_at", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pr, head := fs.String("pr", "", ""), fs.String("head", "", "")
	file, line := fs.String("file", "", ""), fs.Int("line", 0, "")
	oldFile, oldLine := fs.String("old-file", "", ""), fs.Int("old-line", 0, "")
	git := fs.Bool("git", false, "")
	if err := fs.Parse(args); err != nil {
		return r, err
	}
	dir := strings.TrimSuffix(fs.Arg(0), "/")
	hold := false
	if *pr != "" && dir == "" {
		if dir = agents.HeldFor(*pr); dir == "" {
			if dir, err = prWorktree(*pr, *head); err != nil {
				return r, err
			}
			hold = true
		}
	}
	if !dirExists(dir) {
		return r, errors.New("no such directory: " + dir)
	}
	open := nvimOpen{dir: dir, git: *git}
	open.pick(*file, *line, *oldFile, *oldLine)
	if hold {
		return running{Dir: dir, Line: open.held(*pr), Open: open.excmds(), PR: *pr}, nil
	}
	r = running{Dir: dir, Line: open.command(), Open: open.excmds()}
	if *git {
		r.Open = []string{"below Git", "silent! normal ]/"}
	}
	return r, nil
}

// prWorktree: an agent slot's worktree, detached at pr's head. The commit is
// fetched as PRRefs/<number> when the clone lacks it.
func prWorktree(pr, head string) (string, error) {
	repo, number, ok := strings.Cut(pr, "#")
	if !ok || repo == "" || number == "" {
		return "", fmt.Errorf("not a pull request: %s", pr)
	}
	ctx := context.Background()
	clone, err := work.Clone(ctx, repo)
	if err != nil {
		return "", err
	}
	if head == "" || exec.Command("git", "-C", clone, "cat-file", "-e", head+"^{commit}").Run() != nil {
		if err := work.Prefetch(ctx, clone, repo, number); err != nil {
			return "", fmt.Errorf("could not fetch %s: %v", pr, err)
		}
		out, err := exec.Command("git", "-C", clone, "rev-parse", work.PRRefs+"/"+number).Output()
		if err != nil {
			return "", fmt.Errorf("no head fetched for %s", pr)
		}
		head = strings.TrimSpace(string(out))
	}
	_, wt, _, err := agents.Worktree(clone, head, "")
	return wt, err
}

// nvimOpen: what neovim opens: a file in dir (relative; "": none) at a line
// (0: its top). rev: its revision there, read-only ("": the file itself).
// git: fugitive's status alone, on its first file; ctrl+s there closes it,
// back to deck.
type nvimOpen struct {
	dir, file, rev string
	line           int
	git            bool
}

// pick: opens file at line if it's in dir; else oldFile at oldLine, its base
// revision.
func (o *nvimOpen) pick(file string, line int, oldFile string, oldLine int) {
	if file != "" {
		if _, err := os.Stat(filepath.Join(o.dir, file)); err == nil {
			o.file, o.line = file, line
			return
		}
	}
	if oldFile = cmp.Or(oldFile, file); oldFile != "" {
		o.file, o.line, o.rev = oldFile, oldLine, baseRev(o.dir)
	}
}

func (o nvimOpen) held(pr string) []string {
	bin := cmp.Or(source.Bin(), "deck")
	line := []string{"fish", "-c", "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(bin) + "' agent hold $argv", "--",
		o.dir, pr, "--"}
	for _, c := range o.excmds() {
		line = append(line, "-c", c)
	}
	return line
}

// excmds: Ex commands opening it; none without a file.
func (o nvimOpen) excmds() []string {
	switch {
	case o.git:
		return []string{"0Git", "silent! normal ]/"}
	case o.file == "":
		return nil
	case o.rev != "":
		cmds := []string{"Gedit " + vimEscape(o.rev+":"+o.file)}
		if o.line > 0 {
			cmds = append(cmds, strconv.Itoa(o.line))
		}
		return cmds
	case o.line > 0:
		return []string{"drop +" + strconv.Itoa(o.line) + " " + vimEscape(filepath.Join(o.dir, o.file))}
	}
	return []string{"drop " + vimEscape(filepath.Join(o.dir, o.file))}
}

// command: a new neovim's command line, through fish for its PATH.
func (o nvimOpen) command() []string {
	line := []string{"fish", "-c", "nvim $argv", "--"}
	for _, c := range o.excmds() {
		line = append(line, "-c", c)
	}
	return line
}

// vimEscape: a path escaped as fnameescape does, for an Ex command.
func vimEscape(path string) string {
	var b strings.Builder
	for _, r := range path {
		if strings.ContainsRune(" \t\n*?[{`$\\%#'\"|!<", r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// baseRev: the commit dir's work forked from, else HEAD.
func baseRev(dir string) string {
	out, err := exec.Command("git", "-C", dir, "merge-base", "HEAD", "origin/HEAD").Output()
	if base := strings.TrimSpace(string(out)); err == nil && base != "" {
		return base
	}
	return "HEAD"
}
