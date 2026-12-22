package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"deck/board"
	"deck/source"
)

// What's new since I last looked: a row's activity (see rowActivity) told
// apart from what it was when I last looked at it (selected, the details
// shown), its sparkles last of its icons until I do; in its Discussion
// tab, what was said since my previous look, marked new. A row first
// seen: seen then (what came before it, not new). Kept across runs (see
// seenFile)

// seenMark: when I last looked at a row, its activity then
type seenMark struct {
	at  time.Time
	sig string
}

// seenKeep: how long a row's mark is kept, not looked at again (it gone:
// merged, closed)
const seenKeep = 30 * 24 * time.Hour

// rowActivity: what tells a row's new activity apart: a pull request's
// comments and threads counted, a ticket's last update ("": none told, a
// Sentry issue's, local work's)
func rowActivity(r *board.Row) string {
	switch {
	case r.Ticket != nil:
		return strconv.FormatInt(r.Since.Unix(), 10)
	case prRow(r):
		return fmt.Sprintf("%d/%d", r.Threads, r.Comments)
	}
	return ""
}

// unseen: r's activity new since I last looked at it (not while I do)
func (m *model) unseen(r *board.Row) bool {
	e, ok := m.seen[r.Key]
	return ok && r.Key != m.looking && e.sig != rowActivity(r)
}

// seedSeen: the rows not seen yet, seen now (as they are)
func (m *model) seedSeen() {
	added := false
	for _, r := range m.rows {
		if _, ok := m.seen[r.Key]; !ok {
			if sig := rowActivity(r); sig != "" {
				m.seen[r.Key] = seenMark{m.now, sig}
				added = true
			}
		}
	}
	if added {
		m.saveSeen()
	}
}

// look: after each message, the row I look at (selected, the details
// shown) seen: when I last did kept for its tab (lookSince), its mark now;
// while I look, its activity as it comes
func (m *model) look() {
	cur := ""
	r := m.selected()
	if r != nil && m.detailShown() && !m.help && !m.nvimUp && rowActivity(r) != "" {
		cur = r.Key
	}
	if cur == "" {
		m.looking = ""
		return
	}
	e, ok := m.seen[cur]
	if cur != m.looking {
		m.looking, m.lookSince = cur, e.at
		m.seen[cur] = seenMark{m.now, rowActivity(r)}
		m.saveSeen()
		return
	}
	if sig := rowActivity(r); !ok || e.sig != sig {
		m.seen[cur] = seenMark{e.at, sig}
		m.saveSeen()
	}
}

// newSince: said after since (my previous look at its row; zero: none),
// a mark after its head; mine (from deck or not): never new
func newSince(at, since time.Time, mine bool) string {
	if mine || since.IsZero() || !at.After(since) {
		return ""
	}
	return accent.Render(" · new")
}

// seenFile: where the marks are kept, a line each: its row's key, when, its
// activity, tab apart
func seenFile() string {
	return filepath.Join(source.StateHome(), "deck", "seen")
}

// loadSeen: the marks kept (none: none yet)
func loadSeen(file string) map[string]seenMark {
	out := map[string]seenMark{}
	readMarks(file, func(key, a, b string) {
		if at, err := strconv.ParseInt(a, 10, 64); err == nil {
			out[key] = seenMark{time.Unix(at, 0), b}
		}
	})
	return out
}

// readMarks: a marks file's lines (seen's, levels'), each its key and
// two fields, tab apart (others: skipped); none: none
func readMarks(file string, each func(key, a, b string)) {
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if parts := strings.Split(sc.Text(), "\t"); len(parts) == 3 {
			each(parts[0], parts[1], parts[2])
		}
	}
}

// writeMarks: a marks file written over with lines, sorted (its
// directory made; written aside, then renamed into place)
func writeMarks(file string, lines []string) {
	sort.Strings(lines)
	if os.MkdirAll(filepath.Dir(file), 0o700) != nil {
		return
	}
	tmp := file + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600) == nil {
		_ = os.Rename(tmp, file)
	}
}

// saveSeen: the marks to keep, on the clock's next tick (see flushSeen): a
// row looked at on each move of the cursor, their file written over each
// time else
func (m *model) saveSeen() { m.seenDirty = true }

// flushSeen: the marks kept (but those seenKeep old), when they're kept
// (m.seenFile: "" in tests, a snapshot), changed since they last were
func (m *model) flushSeen() {
	if !m.seenDirty || m.seenFile == "" {
		return
	}
	m.seenDirty = false
	var lines []string
	for k, e := range m.seen {
		if m.now.Sub(e.at) < seenKeep {
			lines = append(lines, fmt.Sprintf("%s\t%d\t%s", k, e.at.Unix(), e.sig))
		}
	}
	writeMarks(m.seenFile, lines)
}

// sessions: the tickets whose agent (Linear's, delegated to) is done since
// I last looked at them needing me, as my own agents do once done; looked
// at (on either of its rows: the stages', the projects'), as the board
// had it. Not looked at ever: as the board has it (a session done before
// deck knew it, not new)
func (m *model) sessions() {
	if m.sessionBase == nil {
		m.sessionBase = map[*board.Row]board.Level{}
	}
	listed := map[*board.Row]bool{}
	for _, r := range m.rows {
		listed[r] = true
		base, flagged := m.sessionBase[r]
		if flagged {
			r.SetLevel(base)
			delete(m.sessionBase, r)
		}
		if m.sessionDone(r) {
			m.sessionBase[r] = r.Level
			if board.Done.Over(r.Level) {
				r.SetLevel(board.Done)
			}
		}
	}
	for r := range m.sessionBase { // (rows no longer listed)
		if !listed[r] {
			delete(m.sessionBase, r)
		}
	}
}

// sessionDone: whether r's ticket's agent session is done since I last
// looked at it (not looking now)
func (m *model) sessionDone(r *board.Row) bool {
	t := r.Ticket
	if t == nil || t.Session != "done" || r.Key == m.looking {
		return false
	}
	var last time.Time
	for _, key := range []string{board.TicketKey(t.ID), "space:" + t.ID} {
		if key == m.looking {
			return false
		}
		if e, ok := m.seen[key]; ok && e.at.After(last) {
			last = e.at
		}
	}
	return !last.IsZero() && last.Before(t.SessionAt)
}
