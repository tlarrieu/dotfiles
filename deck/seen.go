package main

import (
	"bufio"
	"deck/board"
	"deck/files"
	"deck/source"
	"deck/theme"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// What's new since I last looked at a row: its activity, and in its
// Activity tab what was said since, marked new. A row first seen: seen
// then, nothing new. Kept across runs (seenFile)

type seenMark struct {
	at  time.Time
	sig string
}

// seenKeep: how long a mark is kept while its row isn't looked at (merged or
// closed rows, say)
const seenKeep = 30 * 24 * time.Hour

// rowActivity: when someone else last spoke on a pull request, a ticket's
// last update, someone else's last word on a project I follow (unix; "0":
// not told yet); "" for rows with none (a Sentry
// issue's, local work's)
func rowActivity(r *board.Row) string {
	switch {
	case r.Ticket != nil:
		return strconv.FormatInt(r.Since.Unix(), 10)
	case r.Head != nil && !r.Head.Team:
		s := r.Head
		switch {
		case s.Others && !s.Pinned && !s.Duty, s.Progress < 0: // none of mine; not told yet
			return "0"
		case s.Said.IsZero():
			return "-1"
		}
		return strconv.FormatInt(s.Said.Unix(), 10)
	case prRow(r):
		return strconv.FormatInt(r.Said, 10)
	}
	return ""
}

// toldAt: ok false: not told, or an older deck's mark (counts)
func toldAt(sig string) (at int64, ok bool) {
	at, err := strconv.ParseInt(sig, 10, 64)
	return at, err == nil && at != 0
}

func (m *model) unseen(r *board.Row) bool {
	if newsRow(r) { // looked at or not: until space
		return m.isNew(r)
	}
	return r.Key != m.looking && m.saidSince(r)
}

func (m *model) isNew(r *board.Row) bool {
	if m.isBack(r) {
		return true
	}
	if r.Ticket != nil {
		r = toldRow(r)
		// Its last update may be mine, or a label's: its details tell, once there
		if d := m.tickets[r.Ticket.ID]; d != nil && d.has() {
			return m.newsOf(r).new
		}
	}
	return m.saidSince(r) || m.newsOf(r).new
}

// backSig: back from the archive: new, whatever was said
const backSig = "1"

func (m *model) isBack(r *board.Row) bool { return newsRow(r) && m.seen[toldRow(r).Key].sig == backSig }

// newMark: "": none
func (m *model) newMark(r *board.Row) string {
	switch {
	case !m.unseen(r):
		return ""
	case m.isBack(r) && !m.newsOf(r).any():
		return gBack
	}
	return gUnseen
}

func (m *model) markSeen(r *board.Row) { m.seeNow(r) }

// seeNow: marks r's pull request or ticket seen; undo: what I said there didn't
// go. Nothing on another row
func (m *model) seeNow(r *board.Row) (undo func()) {
	r = toldRow(r)
	if _, ok := m.seen[r.Key]; !ok || !newsRow(r) {
		return func() {}
	}
	keys := []string{r.Key}
	if r.Ticket != nil { // in the projects' view too
		keys = ticketKeys(r.Ticket.ID)
	}
	was := map[string]seenMark{}
	for _, key := range keys {
		if e, ok := m.seen[key]; ok {
			was[key], m.seen[key] = e, seenMark{m.now, rowActivity(r)}
		}
	}
	m.saveSeen()
	return func() {
		maps.Copy(m.seen, was)
		m.saveSeen()
	}
}

// answerNow: I said something on r: a mention of me there, answered. nil: none
func (m *model) answerNow(r *board.Row) (undo func()) {
	if !r.Asks() {
		return nil
	}
	return m.editNow(syncKey(r), isAnswered)
}

func isAnswered(r *board.Row) { r.Answered = true }

// saidSince: later alone: a comment deleted takes it back
func (m *model) saidSince(r *board.Row) bool {
	at, told := toldAt(rowActivity(r))
	was, known := toldAt(m.seen[r.Key].sig)
	return told && known && at > was
}

// lookKey: before a ticket's key: when I last looked at it
const lookKey = "look:"

func ticketKeys(id string) []string {
	return append(board.TwinKeys(id), board.TicketKey(id), "space:"+id)
}

func (m *model) seedSeen() {
	added := false
	for _, r := range m.rows {
		sig := rowActivity(r)
		e, ok := m.seen[r.Key]
		_, known := toldAt(e.sig)
		_, told := toldAt(sig)
		switch {
		case !ok && sig != "":
			m.seen[r.Key] = seenMark{m.now, sig}
			added = true
		case ok && !known && told: // nothing to compare it to: from now on
			m.seen[r.Key] = seenMark{e.at, sig}
			added = true
		}
	}
	if added {
		m.saveSeen()
	}
}

// look: after each message, marks the row I look at as seen; while I look,
// its activity is seen as it comes. A pull request's, a ticket's: seen by space
// alone (a ticket's look kept apart: its agent's done till then)
func (m *model) look() {
	cur := ""
	r := m.selected()
	if r != nil {
		r = ownRow(r) // seen on one of a ticket's rows: on all
	}
	if r != nil && m.detailShown() && !m.help && !m.nvimUp && rowActivity(r) != "" {
		cur = r.Key
	}
	if cur == "" {
		m.looking = ""
		return
	}
	e, ok := m.seen[cur]
	if ok && newsRow(r) {
		if r.Ticket != nil && cur != m.looking {
			m.seen[lookKey+cur] = seenMark{at: m.now}
			m.saveSeen()
		}
		m.looking, m.lookSince = cur, e.at
		return
	}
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

// newSince: said after since (my previous look at its row; zero: none); mine
// (from deck or not) are never new
func newSince(at, since time.Time, mine bool) string {
	if mine || since.IsZero() || !at.After(since) {
		return ""
	}
	return theme.Accent.Render(" · new")
}

// seenFile: where the marks are kept, a line each: row key, when, activity,
// tab-separated
func seenFile() string {
	return filepath.Join(source.StateHome(), "deck", "seen")
}

func loadSeen(file string) map[string]seenMark {
	out := map[string]seenMark{}
	readMarks(file, func(key, a, b string) {
		if at, err := strconv.ParseInt(a, 10, 64); err == nil {
			out[key] = seenMark{time.Unix(at, 0), b}
		}
	})
	return out
}

// readMarks: a marks file's lines: key and two tab-separated fields (others
// skipped)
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

func writeMarks(file string, lines []string) {
	sort.Strings(lines)
	if os.MkdirAll(filepath.Dir(file), 0o700) != nil {
		return
	}
	_ = files.Write(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

// keepMarks: all, another deck's since taken in. line "": one not kept
func keepMarks[V comparable](file string, kept **files.Kept[V], all map[string]V, load func(string) map[string]V, line func(string, V) string) {
	if *kept == nil {
		*kept = files.Keep(map[string]V{})
	}
	_ = files.Locked(file+".lock", func() error {
		(*kept).Merge(all, load(file))
		var lines []string
		for k, v := range all {
			if l := line(k, v); l != "" {
				lines = append(lines, l)
			}
		}
		writeMarks(file, lines)
		(*kept).Wrote(all, load(file))
		return nil
	})
}

// saveSeen: marks are kept on the clock's next tick, not at once
func (m *model) saveSeen() { m.seenDirty = true }

// flushSeen: the marks kept, but those older than seenKeep; "" seenFile: not
// kept (as in tests)
func (m *model) flushSeen() {
	if !m.seenDirty || m.seenFile == "" {
		return
	}
	m.seenDirty = false
	keepMarks(m.seenFile, &m.seenKept, m.seen, loadSeen, func(k string, e seenMark) string {
		if m.now.Sub(e.at) >= seenKeep {
			return ""
		}
		return fmt.Sprintf("%s\t%d\t%s", k, e.at.Unix(), e.sig)
	})
}

// sessions: the tickets whose delegated agent is done since I last looked,
// needing me, as my own agents do; looked at on any of its rows. Never
// looked at: as the board has it (a session done before deck knew it, not
// new)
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
	for r := range m.sessionBase {
		if !listed[r] {
			delete(m.sessionBase, r)
		}
	}
}

func (m *model) sessionDone(r *board.Row) bool {
	t := r.Ticket
	if t == nil || r.Twin != nil || t.Session != "done" || r.Key == m.looking {
		return false
	}
	var last time.Time
	for _, key := range ticketKeys(t.ID) {
		if key == m.looking {
			return false
		}
		for _, k := range []string{key, lookKey + key} {
			if e, ok := m.seen[k]; ok && e.at.After(last) {
				last = e.at
			}
		}
	}
	return !last.IsZero() && last.Before(t.SessionAt)
}
