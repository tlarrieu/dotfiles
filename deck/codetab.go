package main

import (
	"deck/board"
	"deck/diff"
	"deck/files"
	"deck/theme"
	"deck/ui"
	"deck/work"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The Code tab, one of two diffs, 3 going from one to the other: Code, all of
// a row's work, and Unseen, what changed since I last marked it seen (space), or
// last reviewed it, or first had it shown when I never did. From where it's checked out, as it is
// there; checked out nowhere, or behind its pull request: GitHub's diff, Unseen
// then told from its clone here.

// codeDir: the checkout r's code is in ("": none); a pull request's, its
// agent's, else the only one
func (m *model) codeDir(r *board.Row) string {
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

// workKey: what a checkout's code is kept by; "": not there
func workKey(dir string) string {
	if dir == "" || !files.DirExists(dir) {
		return ""
	}
	return "work:" + dir
}

// newKey: what's new on a pull request, told from its clone
func newKey(r *board.Row) string {
	if key := detailKey(r); key != "" {
		return "new:" + key
	}
	return ""
}

func minePR(pr *board.Row) bool { return pr.Group != board.Review }

// checkedOut: r's code from its checkout; nil: not to be shown. Someone else's
// pull request: once I've changes of mine there, GitHub's diff else
func (m *model) checkedOut(r *board.Row) *rowDiff {
	d := m.diffs[workKey(m.codeDir(r))]
	if workDiff(r) {
		return d
	}
	pr := diffPR(r)
	if d == nil || !d.has() || d.code.Behind || pr == nil || !minePR(pr) && len(d.code.Local) == 0 {
		return nil
	}
	return d
}

// wholeOf: the diff r's Code tab shows; nil: not there yet
func (m *model) wholeOf(r *board.Row) *rowDiff {
	if d := m.checkedOut(r); d != nil || workDiff(r) {
		return d
	}
	return m.diffs[diffKey(r)]
}

// seeing: where what's new in r's code is told
func (m *model) seeing(r *board.Row) (key string, d *rowDiff) {
	if m.checkedOut(r) != nil || workDiff(r) {
		key = workKey(m.codeDir(r))
	} else {
		key = newKey(r)
	}
	return key, m.diffs[key]
}

// newOf: the Unseen tab's diff; nil: nothing new
func (m *model) newOf(r *board.Row) *rowDiff {
	if _, d := m.seeing(r); d != nil && d.fresh != nil && !shipped(r) {
		return d.fresh
	}
	return nil
}

// shipped: its code's no longer to be read
func shipped(r *board.Row) bool {
	pr := diffPR(r)
	return pr != nil && pr.Stage.Shipping()
}

// tabDiffOf: the diff tab shows
func (m *model) tabDiffOf(r *board.Row, tab int) *rowDiff {
	switch tab {
	case tabDiff:
		return m.wholeOf(r)
	case tabNew:
		return m.newOf(r)
	}
	return nil
}

// codeUnseen: whether r's Code tab has something to mark seen: new since, or
// never seen
func (m *model) codeUnseen(r *board.Row) bool {
	if m.newOf(r) != nil {
		return true
	}
	_, d := m.seeing(r)
	whole := m.wholeOf(r)
	return d != nil && d.code.Tree != "" && d.code.Seen == "" && !shipped(r) && whole != nil && len(whole.Files)+whole.Left > 0
}

// codeShown: whether r, not a pull request, has a Code tab. Local work's is
// there while it's fetched, so the tabs don't shift under it. A ticket's: not
// for what its pull requests show
func (m *model) codeShown(r *board.Row) bool {
	if !workDiff(r) {
		return false
	}
	d := m.wholeOf(r)
	switch {
	case d == nil:
		return noPR(r)
	case d.fresh != nil:
		return true
	case r.Ticket != nil && d.code.OnPR && len(d.code.Local) == 0:
		return false
	}
	return d.err != "" || len(d.Files)+d.Left > 0
}

// newUp: whether Unseen shows in the Code tab's place: by default; never put
// under me as I read the other
func (m *model) newUp(r *board.Row) bool {
	if m.newOf(r) == nil {
		return false
	}
	return m.tabRow != r.Key || m.tab == tabNew || m.tab != tabDiff && m.overNew != r.Key
}

func (m *model) withNew(r *board.Row, order []int) []int {
	if i := slices.Index(order, tabDiff); i >= 0 && m.newUp(r) {
		order[i] = tabNew
	}
	return order
}

// codeCount: tab's files; "": not there yet
func (m *model) codeCount(r *board.Row, tab int) string {
	if d := m.tabDiffOf(r, tab); d != nil && (tab == tabNew || !d.at.IsZero()) {
		return ui.PillCount(len(d.Files) + d.Left)
	}
	return ""
}

// codeName: the Code tab's, on both its sides, with the count of all of it:
// what's new since is its side pill's to tell
func (m *model) codeName(r *board.Row) string {
	return tabNames[tabDiff] + m.codeCount(r, tabDiff)
}

// prIn: the pull request a checkout is of: one diff for its row and its
// ticket's
func (m *model) prIn(dir string) *board.Row {
	if r := m.selected(); r != nil && diffPR(r) != nil && m.codeDir(r) == dir { // its own row, one of several maybe
		return diffPR(r)
	}
	for _, r := range m.rows {
		if prRow(r) && m.codeDir(r) == dir {
			return r
		}
	}
	return nil
}

// codeMark: the name what I saw of pr's code is kept by: my branch's, checked
// out or not
func codeMark(pr *board.Row) string {
	if minePR(pr) && pr.Branch != "" {
		return "branch:" + pr.Branch
	}
	return "pull:" + pr.Repo + "#" + itoa(pr.Number)
}

// headOf: pr's commit, as GitHub's diff was last fetched at. "": not known
func (m *model) headOf(pr *board.Row) string {
	if d := m.diffs[diffKey(pr)]; d != nil {
		return d.head
	}
	return ""
}

func parsedCode(out string) (*rowDiff, error) {
	var c work.Code
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		return nil, err
	}
	d := parseDiff(c.Whole)
	if fresh := parseDiff(c.Fresh); len(fresh.Files)+fresh.Left > 0 {
		d.fresh = fresh
	}
	c.Whole, c.Fresh = "", ""
	d.code = c
	d.markLocal()
	return d, nil
}

// codeMsgOf: failed: told what for too, or it'd be asked again at once
func codeMsgOf(key, head, what string, ask func() (string, error)) diffMsg {
	msg := diffMsg{key: key, d: &rowDiff{}}
	if out, err := ask(); err != nil {
		msg.err = what + whyOf(out, err)
	} else if d, err := parsedCode(out); err != nil {
		msg.err = what + err.Error()
	} else {
		msg.d = d
	}
	msg.d.askedHead = head
	return msg
}

// fetchWork: the shown row's code, where it's checked out: when missing, past
// diffFresh (failed: errRetry), or its pull request pushed to since
func (m *model) fetchWork() tea.Cmd {
	r := m.selected()
	dir := m.codeDir(r)
	key := workKey(dir)
	if key == "" || !m.detailShown() || m.fetching[key] || m.marking[key] {
		return nil
	}
	mark, base, head := "", "", ""
	if pr := m.prIn(dir); pr != nil {
		mark, base, head = codeMark(pr), pr.Base, m.headOf(pr)
	}
	var f *fetched
	if d := m.diffs[key]; d != nil {
		if f = &d.fetched; head != "" && d.askedHead != head {
			d.stale()
		}
	}
	if !m.stale(f, diffFresh) {
		return nil
	}
	m.fetching[key] = true
	sh, args := m.sh, append([]string{dir, mark, base, head}, m.ticketBranches(dir)...)
	return func() tea.Msg {
		began := time.Now()
		msg := codeMsgOf(key, head, "git diff failed: ", func() (string, error) { return sh("work_code", args...) })
		msg.took = time.Since(began)
		return msg
	}
}

// newRetry: no clone here, say: not asked again at each tick
const newRetry = 10 * time.Minute

// fetchNew: what's new on the shown pull request, not read from a checkout;
// again once pushed to
func (m *model) fetchNew() tea.Cmd {
	r := m.selected()
	pr := diffPR(r)
	if pr == nil || !m.detailShown() || shipped(r) || m.checkedOut(r) != nil {
		return nil
	}
	if d := m.diffs[workKey(m.codeDir(r))]; d == nil && workKey(m.codeDir(r)) != "" { // its checkout's first
		return nil
	}
	key, head := newKey(r), m.headOf(pr)
	if head == "" || m.fetching[key] || m.marking[key] {
		return nil
	}
	if d := m.diffs[key]; d != nil && !d.old && d.askedHead == head && (d.err == "" || m.now.Sub(d.tried) < newRetry) {
		return nil
	}
	m.fetching[key] = true
	sh, args := m.sh, []string{pr.Repo, itoa(pr.Number), codeMark(pr), pr.Base, head}
	return func() tea.Msg {
		return codeMsgOf(key, head, "", func() (string, error) { return sh("pr_code", args...) })
	}
}

// ticketBranches: the pull requests' branches, for a ticket's checkout: what's
// on them is on their Code tabs, not the ticket's too. By dir, as its code is
// kept: the pull request sharing the checkout may fetch it first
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

// codeSeen: code as it was shown: what's marked is that, not what's been
// written since
type codeSeen struct{ key, dir, mark, tree, base string }

func (m *model) codeNow(r *board.Row) codeSeen {
	key, d := m.seeing(r)
	if d == nil || d.code.Tree == "" {
		return codeSeen{}
	}
	return codeSeen{key, d.code.Dir, d.code.Mark, d.code.Tree, d.code.Base}
}

type codeMarkedMsg struct {
	seen  codeSeen
	at    string
	fresh *rowDiff
	was   string
	err   string
}

// seeCode: space on the Code tab
func (m *model) seeCode(r *board.Row) tea.Cmd {
	if m.codeUnseen(r) {
		return m.markCode(m.codeNow(r))
	}
	if _, d := m.seeing(r); d != nil && d.err != "" {
		m.say("Can't tell what's new in its code: %s", firstLine(d.err))
	} else if d != nil && d.code.Seen != "" {
		m.say("Nothing new in its code")
	}
	return nil
}

// seeFirst: code never marked seen is once its tab shows it: what's new is told
// from there. Tried once: failing, it'd be again at each tick
func (m *model) seeFirst() tea.Cmd {
	r := m.selected()
	if r == nil || !m.detailShown() || m.shownTab() != tabDiff || m.newOf(r) != nil || !m.codeUnseen(r) {
		return nil
	}
	s := m.codeNow(r)
	if m.marking[s.key] || m.firstSeen[s] {
		return nil
	}
	if m.firstSeen == nil {
		m.firstSeen = map[codeSeen]bool{}
	}
	m.firstSeen[s] = true
	return m.markCode(s)
}

// markCode: seen at once; its git ref behind. Nothing for the zero codeSeen
func (m *model) markCode(s codeSeen) tea.Cmd {
	d := m.diffs[s.key]
	if s.tree == "" || m.marking[s.key] {
		return nil
	}
	if m.marking == nil {
		m.marking = map[string]bool{}
	}
	m.marking[s.key] = true
	msg := codeMarkedMsg{seen: s}
	if d != nil {
		if msg.fresh, msg.was = d.fresh, d.code.Seen; d.code.Tree == s.tree {
			d.fresh, d.code.Seen = nil, "marking"
		}
	}
	sh := m.sh
	return func() tea.Msg {
		out, err := sh("work_mark", s.dir, s.mark, s.tree, s.base)
		if msg.at = strings.TrimSpace(out); err != nil {
			msg.err = whyOf(out, err)
		}
		return msg
	}
}

func (m *model) gotCodeMarked(msg codeMarkedMsg) tea.Cmd {
	key := msg.seen.key
	delete(m.marking, key)
	d := m.diffs[key]
	if msg.err != "" {
		if d != nil && d.code.Seen == "marking" {
			d.fresh, d.code.Seen = msg.fresh, msg.was
		}
		m.failed("Its code isn't marked seen: %s", msg.err)
		return nil
	}
	if d == nil {
		return nil
	}
	d.code.Seen = msg.at
	if d.code.Tree != msg.seen.tree { // written to since
		d.stale()
	}
	return tea.Batch(m.fetchWork(), m.fetchNew())
}

// landedMarking: d, asked before its code was marked seen: told from the
// older mark
func (m *model) landedMarking(key string, d *rowDiff) {
	if was := m.diffs[key]; m.marking[key] && was != nil && was.code.Seen == "marking" {
		d.code.Seen = "marking"
		if d.fresh = nil; d.code.Tree != was.code.Tree {
			d.stale()
		}
	}
}

// Local lines, and GitHub's comments on a checkout's: its lines' numbers
// aren't those of the pull request's diff

// markLocal: d's lines not pushed told apart, its files' counted
func (d *rowDiff) markLocal() {
	for i := range d.Files {
		f := &d.Files[i]
		local, ok := d.code.Local[f.Path]
		if !ok {
			continue
		}
		f.Unpushed = f.Note == "binary"
		from := f.Path
		if f.From != "" {
			from = f.From
		}
		pushed := d.code.Pushed[from].Hunks
		for _, h := range f.Hunks {
			for k := range h.Lines {
				l := &h.Lines[k]
				switch l.Sign {
				case '+':
					l.Local = slices.ContainsFunc(local.Hunks, func(h work.Hunk) bool { return l.Num >= h.New && l.Num < h.New+h.NewN })
				case '-':
					l.Local = !slices.ContainsFunc(pushed, func(h work.Hunk) bool { return l.Num >= h.Old && l.Num < h.Old+h.OldN })
				}
				f.Local += ui.B2i(l.Local)
			}
		}
	}
}

// pushedFile: where a file pushed as path is now, its lines not pushed
func pushedFile(local map[string]work.FileHunks, path string) (string, []work.Hunk) {
	if f, ok := local[path]; ok && f.From == path {
		return path, f.Hunks
	}
	for to, f := range local {
		if f.From == path {
			return to, f.Hunks
		}
	}
	return path, nil
}

// movedLine: a line's number on the other side of hunks (back: new to old). ok
// false: it's in one: not there
func movedLine(hunks []work.Hunk, n int, back bool) (int, bool) {
	by := 0
	for _, h := range hunks {
		at, size, to := h.Old, h.OldN, h.NewN
		if back {
			at, size, to = h.New, h.NewN, h.OldN
		}
		switch {
		case size == 0 && n > at, size > 0 && n >= at+size:
			by += to - size
		case size > 0 && n >= at:
			return 0, false
		}
	}
	return n + by, true
}

// placed: GitHub's threads on d, the diff of a checkout, or of what's new
// (fresh: its old code isn't the pull request's). Those whose lines changed
// here: outdated, as GitHub will have them
func placed(ts []thread, d *rowDiff, checkout, fresh bool) []thread {
	out := slices.Clone(ts)
	for i := range out {
		t := &out[i]
		if t.Outdated {
			continue
		}
		var hunks []work.Hunk
		if checkout {
			t.Path, hunks = pushedFile(d.code.Local, t.Path)
		}
		switch {
		case t.Line <= 0:
		case t.Side == "LEFT":
			t.Outdated = fresh || checkout && !d.code.SameBase
		case checkout:
			line, ok := movedLine(hunks, t.Line, false)
			if !ok {
				t.Outdated = true
				continue
			}
			if start, ok := movedLine(hunks, t.Start, false); t.Start > 0 && ok {
				t.Start = start
			} else {
				t.Start = 0
			}
			t.Line = line
		}
	}
	return out
}

// onGitHub: lines of tab's diff, as the pull request's has them. why: they
// aren't there
func (m *model) onGitHub(r *board.Row, tab int, path string, first, last diff.Ref) (string, diff.Ref, diff.Ref, string) {
	const local = "Not pushed yet: GitHub can't take a comment there"
	gh, d := m.diffs[diffKey(r)], m.checkedOut(r)
	if d == nil && tab != tabNew {
		return path, first, last, ""
	}
	at := func(l diff.Ref) (diff.Ref, string) {
		if l.Side == "LEFT" {
			switch {
			case tab == tabNew:
				return l, "Code as I last saw it, not the pull request's: comment on it with all its code (3)"
			case !d.code.SameBase:
				return l, "Its base isn't the pull request's yet: push first"
			}
			from := path
			if f := fileOf(d, path); f != nil && f.From != "" {
				from = f.From
			}
			if _, kept := movedLine(d.code.Pushed[from].Hunks, l.Num, false); kept {
				return l, local
			}
			return l, ""
		}
		if d == nil {
			return l, ""
		}
		n, ok := movedLine(d.code.Local[path].Hunks, l.Num, true)
		if !ok {
			return l, local
		}
		return diff.Ref{Side: l.Side, Num: n}, ""
	}
	was := path
	if last.Side != "" {
		var why string
		if first, why = at(first); why != "" {
			return "", first, last, why
		}
		if last, why = at(last); why != "" {
			return "", first, last, why
		}
	}
	if d != nil {
		if f, ok := d.code.Local[path]; ok {
			was = f.From
		}
	}
	if gh == nil || gh.Left > 0 || gh.Capped() { // GitHub tells
		return was, first, last, ""
	}
	f := fileOf(gh, was)
	if f == nil {
		return "", first, last, local
	}
	for _, ref := range []diff.Ref{first, last} {
		if ref.Side != "" && !slices.ContainsFunc(flatFile(*f), func(l flatLine) bool { return l.on(ref) }) {
			return "", first, last, "Not in the pull request's diff: GitHub can't take a comment there"
		}
	}
	return was, first, last, ""
}

// diffContent: the Code tab's lines, or Unseen's. Said while fetching, and when
// failed, unless fetched once already (that one is shown).
func (m *model) diffContent(r *board.Row, tab, width int) []string {
	d := m.tabDiffOf(r, tab)
	m.paneHunks, m.paneFiles = nil, nil // its own, once built
	switch {
	case d == nil:
		from := "GitHub"
		if workDiff(r) {
			from = filepath.Base(r.Dir)
		}
		return underCard([]string{m.spin.View() + theme.Blue.Render("fetching its diff from "+from)}, width)
	case d.err != "" && len(d.Files) == 0: // failed again after a fetch: the last one shown meanwhile
		return underCard(ui.Wrap(d.err, width-4, theme.Red), width)
	}
	view := m.codeView(r)
	if tab == tabNew {
		view.Viewed = nil // of all its code
	}
	return m.diffBuilt(r, tab, width, d, append(m.diffThreads(r, tab), m.lineMarks(r, tab)...), view)
}

// diffThreads: what's said on tab's diff: GitHub's threads, then my notes
func (m *model) diffThreads(r *board.Row, tab int) []thread {
	var out []thread
	if det := m.details[detailKey(r)]; det != nil && !workDiff(r) {
		out = unfolded(det.Threads, m.talkOpen())
		if d := m.checkedOut(r); d != nil || tab == tabNew {
			out = placed(out, d, d != nil, tab == tabNew)
		}
	}
	return append(slices.Clip(out), m.noteThreads(r, tab)...)
}
