package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Notes on an agent's work: line mode on a work row's Code tab (its
// Pending tab, its branch never pushed: all its work there), c on its
// lines (a range) a note on them, kept here (no pull request to draft
// it in), drawn under them as a thread of mine (see noteThreads); i on
// the row (in the mode too, left once they're sent), some unsent: them all to its agent, in one prompt (see sendNotes), each
// with its file, its lines, their code. Kept by the row's work (its
// diff's key), in memory alone: deck quitting drops them. Its diff
// fetched again (the agent at it still), each found again by its code
// (see followNotes)

// workNote: a note on lines of a work's diff: its file, its lines (first
// to last, as lineRef), their code as the diff had it (the other side's
// lines between too), its text; sent to its agent; its code not found
// since (outdated: at its file's top, sent all the same)
type workNote struct {
	id          int
	path        string
	first, last lineRef
	code        []diffLine
	text        string
	sent        bool
	outdated    bool
}

// notesKey: what r's notes are kept by: its work's diff's key ("": none,
// a pull request's, no work)
func notesKey(r *board.Row) string {
	if !workDiff(r) {
		return ""
	}
	return diffKey(r)
}

// notesHere: whether tab shows r's work, notes written on it: its Code
// tab; its Pending tab, its branch never pushed
func (m *model) notesHere(r *board.Row, tab int) bool {
	if notesKey(r) == "" {
		return false
	}
	switch tab {
	case tabDiff:
		return true
	case tabPending:
		p := m.pendingOf(r)
		return p != nil && p.unpushed
	}
	return false
}

// linesHere: whether line mode goes on r's tab shown: a pull request's
// Code tab, a work's notes' tabs (see notesHere)
func (m *model) linesHere(r *board.Row) bool {
	tab := m.shownTab()
	return tab == tabDiff && detailKey(r) != "" && !workDiff(r) || m.notesHere(r, tab)
}

// unsentNotes: how many of r's notes wait to be sent
func (m *model) unsentNotes(r *board.Row) int {
	n := 0
	for _, note := range m.workNotes[notesKey(r)] {
		if !note.sent {
			n++
		}
	}
	return n
}

// noteDiff: the diff r's tab shows its notes on (nil: none fetched)
func (m *model) noteDiff(r *board.Row, tab int) *rowDiff {
	if tab == tabPending {
		return m.pendingOf(r)
	}
	return m.diffs[diffKey(r)]
}

// flatLine: a line of a file's diff, its hunks one after the other, its
// numbers in the old code and the new (0: not there)
type flatLine struct {
	diffLine
	old, new int
}

// flatFile: f's lines, its hunks one after the other
func flatFile(f diffFile) []flatLine {
	var out []flatLine
	for _, h := range f.hunks {
		old := h.old
		for _, l := range h.lines {
			fl := flatLine{diffLine: l}
			switch l.sign {
			case '-':
				fl.old = l.num
				old++
			case '+':
				fl.new = l.num
			default:
				fl.old, fl.new = old, l.num
				old++
			}
			out = append(out, fl)
		}
	}
	return out
}

// on: whether l is ref's line
func (l flatLine) on(ref lineRef) bool {
	if ref.side == "LEFT" {
		return l.sign != '+' && l.old == ref.num
	}
	return l.sign != '-' && l.new == ref.num
}

// at: l's line on side (as ref has it)
func (l flatLine) at(side string) lineRef {
	if side == "LEFT" {
		return lineRef{side, l.old}
	}
	return lineRef{side, l.new}
}

// fileOf: d's file at path (nil: not in it)
func fileOf(d *rowDiff, path string) *diffFile {
	if d == nil {
		return nil
	}
	for i := range d.files {
		if d.files[i].path == path {
			return &d.files[i]
		}
	}
	return nil
}

// noteCode: the code of path's lines first to last in d, as it shows
// them (nil: not there; the whole file's: none either)
func noteCode(d *rowDiff, path string, first, last lineRef) []diffLine {
	f := fileOf(d, path)
	if f == nil || last.side == "" {
		return nil
	}
	flat := flatFile(*f)
	from := slices.IndexFunc(flat, func(l flatLine) bool { return l.on(first) })
	to := slices.IndexFunc(flat, func(l flatLine) bool { return l.on(last) })
	if from < 0 || to < from {
		return nil
	}
	var out []diffLine
	for _, l := range flat[from : to+1] {
		out = append(out, diffLine{sign: l.sign, num: l.num, text: l.text})
	}
	return out
}

// saveNote: text, a note on path's lines first to last (r's tab's diff),
// mine there already (not outdated) written anew, unsent again; else a
// new one
func (m *model) saveNote(r *board.Row, tab int, path string, first, last lineRef, text string) {
	key := notesKey(r)
	if m.lines != nil {
		m.lines.anchor = -1
	}
	for _, n := range m.workNotes[key] {
		if n.path == path && n.first == first && n.last == last && !n.outdated {
			n.text, n.sent = text, false
			m.say("Note written anew (%s): i to send them to the agent", linesSaid(first, last))
			return
		}
	}
	if m.workNotes == nil {
		m.workNotes = map[string][]*workNote{}
	}
	m.noteIDs++
	m.workNotes[key] = append(m.workNotes[key], &workNote{id: m.noteIDs, path: path, first: first, last: last,
		code: noteCode(m.noteDiff(r, tab), path, first, last), text: text})
	m.say("Note kept (%s): i to send them to the agent", linesSaid(first, last))
}

// workNote: r's note id (nil: gone)
func (m *model) workNote(r *board.Row, id int) *workNote {
	for _, n := range m.workNotes[notesKey(r)] {
		if n.id == id {
			return n
		}
	}
	return nil
}

// dropNote: x on a note: gone (nothing sent: nothing asked)
func (m *model) dropNote(r *board.Row, id int) {
	key := notesKey(r)
	m.workNotes[key] = slices.DeleteFunc(m.workNotes[key], func(n *workNote) bool { return n.id == id })
	m.say("Note dropped")
}

// rewriteNote: c on a note: written anew, in a box under its lines (in
// sight: line mode's file); outdated, not there: in a dialog
func (m *model) rewriteNote(r *board.Row, id int) tea.Cmd {
	n := m.workNote(r, id)
	if n == nil {
		return nil
	}
	if !n.outdated {
		for i, c := range m.paneCodes {
			if c.path == n.path && !c.file && (c.left == n.last || c.right == n.last) {
				cmd := m.linesBox(r, n.path, i, n.first, n.last)
				if a := m.ask; a != nil && a.talk != nil {
					a.talk.was = n.text // (unchanged, esc: nothing kept)
					if strings.TrimSpace(a.input.Value()) == "" {
						a.input.SetValue(n.text)
					}
				}
				return cmd
			}
		}
	}
	cmd := m.openText(n.path+", "+linesSaid(n.first, n.last), "a note, in markdown", func(text string) tea.Cmd {
		if n := m.workNote(r, id); n != nil && strings.TrimSpace(text) != "" {
			n.text, n.sent = text, false
			m.say("Note written anew: i to send them to the agent")
		}
		return nil
	})
	if m.ask != nil {
		m.ask.lead = dim.Render("note on ") // (as its box's glyph, see linesBox)
		m.ask.glyphPrompt(gAnnotation)
		m.ask.input.SetValue(n.text)
	}
	return cmd
}

// followNotes: the work's diff fetched again (key's: its Code tab's; its
// Pending tab's, its branch never pushed), each note found again by its
// code: the same lines, in order, the same sides, in its file's new diff
// (found more than once: the nearest its lines were), its lines there;
// not found (its file gone from the diff too): sent, dropped (dealt
// with); not sent, kept, outdated (its code as it was)
func (m *model) followNotes(key string, d *rowDiff) {
	if dir, ok := strings.CutPrefix(key, "pending:"); ok {
		if !d.unpushed {
			return
		}
		key = "work:" + dir
	}
	notes := m.workNotes[key]
	if len(notes) == 0 {
		return
	}
	kept := notes[:0]
	for _, n := range notes {
		if first, last, ok := findNote(d, n); ok {
			n.first, n.last, n.outdated = first, last, false
			kept = append(kept, n)
		} else if !n.sent {
			n.outdated = true
			kept = append(kept, n)
		}
	}
	m.workNotes[key] = kept
}

// findNote: n's lines in d, found by its code (ok false: not there)
func findNote(d *rowDiff, n *workNote) (first, last lineRef, ok bool) {
	f := fileOf(d, n.path)
	if f == nil || len(n.code) == 0 {
		return first, last, false
	}
	flat := flatFile(*f)
	best := -1
	for i := 0; i+len(n.code) <= len(flat); i++ {
		same := true
		for k, c := range n.code {
			if flat[i+k].sign != c.sign || flat[i+k].text != c.text {
				same = false
				break
			}
		}
		if !same {
			continue
		}
		end := flat[i+len(n.code)-1].at(n.last.side).num
		if best < 0 || abs(end-n.last.num) < abs(flat[best+len(n.code)-1].at(n.last.side).num-n.last.num) {
			best = i
		}
	}
	if best < 0 {
		return first, last, false
	}
	return flat[best].at(n.first.side), flat[best+len(n.code)-1].at(n.last.side), true
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// noteThreads: r's notes, as threads to draw on tab's diff (see
// diffTabHunks: under their lines; outdated, at their file's top, their
// code as it was); the one written anew in its box left out
func (m *model) noteThreads(r *board.Row, tab int) []thread {
	if !m.notesHere(r, tab) {
		return nil
	}
	var b *talkBox
	if a := m.ask; a != nil && a.talk != nil && a.talk.row == r.Key && a.talk.code >= 0 {
		b = a.talk
	}
	var out []thread
	for _, n := range m.workNotes[notesKey(r)] {
		if b != nil && !n.outdated && b.path == n.path && b.first == n.first && b.last == n.last {
			continue
		}
		t := thread{Path: n.path, Line: n.last.num, Side: n.last.side, Body: n.text, Mine: true, Author: "me",
			Note: n.id, NoteSent: n.sent, Outdated: n.outdated}
		if n.first != n.last && n.first.side == n.last.side {
			t.Start = n.first.num
		}
		if n.outdated && len(n.code) > 0 {
			for _, l := range n.code {
				t.Hunk = append(t.Hunk, string(l.sign)+l.text)
			}
			if f := flatOf(n.code, n.first); f.old+f.new > 0 {
				t.HunkOld, t.HunkNew = f.old, f.new
			}
		}
		out = append(out, t)
	}
	return out
}

// flatOf: code's first line's numbers, its first's ref telling one of them
func flatOf(code []diffLine, first lineRef) flatLine {
	l := flatLine{diffLine: code[0]}
	switch {
	case code[0].sign == '-':
		l.old = code[0].num
	case first.side == "LEFT":
		l.old, l.new = first.num, code[0].num
	default:
		l.new = code[0].num
	}
	return l
}

// notesPrompt: r's notes unsent, as one prompt: message (if any), then
// each in turn: its file and lines, their code as the diff showed it,
// the note (outdated: told so)
func notesPrompt(message string, notes []*workNote) string {
	var b strings.Builder
	if message = strings.TrimSpace(message); message != "" {
		b.WriteString(message + "\n\n")
	}
	if len(notes) == 1 {
		b.WriteString("A note on your changes:\n")
	} else {
		fmt.Fprintf(&b, "Notes on your changes (%d):\n", len(notes))
	}
	for _, n := range notes {
		b.WriteString("\n" + noteWhere(n) + "\n")
		if len(n.code) > 0 {
			b.WriteString("```\n")
			for _, l := range n.code {
				b.WriteString(string(l.sign) + " " + l.text + "\n")
			}
			b.WriteString("```\n")
		}
		if n.outdated {
			b.WriteString("(these lines have changed since)\n")
		}
		b.WriteString(strings.TrimSpace(n.text) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// noteWhere: n's file and lines (path:12-14; the old code's told so)
func noteWhere(n *workNote) string {
	switch {
	case n.last.side == "":
		return n.path
	case n.first == n.last:
		return fmt.Sprintf("%s:%d%s", n.path, n.last.num, oldSaid(n.last))
	case n.first.side == n.last.side:
		return fmt.Sprintf("%s:%d-%d%s", n.path, n.first.num, n.last.num, oldSaid(n.last))
	}
	return fmt.Sprintf("%s:%d%s-%d%s", n.path, n.first.num, oldSaid(n.first), n.last.num, oldSaid(n.last))
}

func oldSaid(l lineRef) string {
	if l.side == "LEFT" {
		return " (old)"
	}
	return ""
}

// sendNotes: i on the row, my notes on its work unsent: a message asked
// (optional), then it and the notes unsent to its agent, in one prompt
// (see notesPrompt): up, as the inline prompt sends (queued while it's at
// work, pending in its Agent tab until its transcript has it); none, one
// spawned in place, in the row's checkout, on it. The notes marked sent,
// kept on their lines; not sent: told why, left unsent
func (m *model) sendNotes(r *board.Row) tea.Cmd {
	var notes []*workNote
	for _, n := range m.workNotes[notesKey(r)] {
		if !n.sent {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 {
		m.say("No notes to send: c on lines in line mode to write one")
		return nil
	}
	if r.Session != "" && m.inTerminal(r.Session) {
		return nil
	}
	if r.Session == "" && m.eggFor(r) != noEgg {
		m.warn("Its agent's on its way: i again once it's up")
		return nil
	}
	lead := bold.Render(plural(len(notes), "note")) + dim.Render(" to agent on ") // (its row's label bold: as a new agent's, see openAgentAsk)
	if r.Session == "" {
		lead = bold.Render(plural(len(notes), "note")) + dim.Render(" to a new agent in ")
	}
	ids := make([]int, len(notes))
	for i, n := range notes {
		ids[i] = n.id
	}
	cmd := m.openText(r.Label(), "optional prompt", func(message string) tea.Cmd {
		var still []*workNote // (dropped meanwhile: not sent)
		for _, id := range ids {
			if n := m.workNote(r, id); n != nil && !n.sent {
				still = append(still, n)
			}
		}
		if len(still) == 0 {
			return nil
		}
		return m.notesTo(r, still, notesPrompt(message, still))
	})
	if m.ask != nil {
		m.ask.empty = true
	}
	m.ask.lead = lead
	m.ask.glyphPrompt(gAgents)
	return cmd
}

// notesSentMsg: notes ids sent to the agent in session (its pending turn,
// see pendingPrompt), or not (err)
type notesSentMsg struct {
	key, notes string
	row        string // (its row's key)
	session    string
	turn       int
	ids        []int
	err        error
	busy       string
	queued     bool
}

// notesTo: prompt (notes, r's) to its agent, else to one spawned in place;
// its Agent tab shown either way (see spawnFor)
func (m *model) notesTo(r *board.Row, notes []*workNote, prompt string) tea.Cmd {
	ids := make([]int, len(notes))
	for i, n := range notes {
		ids[i] = n.id
	}
	if r.Session == "" {
		exited := m.run([]string{"AGENT_DIR=" + r.Dir, "AGENT_IN_PLACE=yes"}, "agent-spawn", prompt)
		if exited == nil {
			return nil
		}
		m.spawnFor(r, prompt)
		m.notesSent(r.Key, notesKey(r), ids)
		m.say("An agent in %s, on %s", r.Label(), plural(len(ids), "note"))
		msg := notesSpawned{row: r.Key, notes: notesKey(r), ids: ids, at: m.spawns[r.Key]}
		return func() tea.Msg {
			msg.err = <-exited
			return msg
		}
	}
	if sel := m.selected(); sel != nil && sel.Key == r.Key { // (its Agent tab: them going in, as the inline prompt's)
		m.setTab(tabAgent)
	}
	session, sh := r.Session, m.sh
	queued := false
	if state, ok := m.agentState(session); ok {
		queued = state == "running"
	}
	m.sends++
	id := m.sends
	m.pending[session] = append(m.pending[session], pendingPrompt{id: id, text: prompt, at: time.Now(), queued: queued})
	msg := notesSentMsg{key: syncKey(r), row: r.Key, notes: notesKey(r), session: session, turn: id, ids: ids}
	return m.workOn(r, func() tea.Msg {
		if out, err := sh("agent_free", session); err != nil { // (at work: queued; waiting on me, gone: not)
			if busy := cmp.Or(strings.TrimSpace(out), "gone"); !freeEnough(busy) {
				msg.err, msg.busy = err, busy
				return msg
			}
			msg.queued = true
		}
		msg.err = m.sendPieces(session, []piece{{text: prompt}})
		return msg
	})
}

// notesSpawned: the agent spawned at at on row's notes ids started, or not
// (err)
type notesSpawned struct {
	row, notes string
	ids        []int
	at         time.Time
	err        error
}

// gotNotesSpawned: not started (why: notified, see agents.Spawn), its notes
// unsent again, i sending them anew
func (m *model) gotNotesSpawned(msg notesSpawned) {
	if msg.err == nil {
		return
	}
	for _, n := range m.workNotes[msg.notes] {
		if slices.Contains(msg.ids, n.id) {
			n.sent = false
		}
	}
	if at, ok := m.spawns[msg.row]; ok && at.Equal(msg.at) {
		delete(m.spawns, msg.row)
	}
	m.warn("Notes not sent: their agent didn't start")
}

// notesSent: key's notes ids marked sent (row's); line mode left, on it
// (i from it: on still until they're sent, see lineKey)
func (m *model) notesSent(row, key string, ids []int) {
	if m.lines != nil && m.lines.row == row {
		m.lines = nil
	}
	for _, n := range m.workNotes[key] {
		if slices.Contains(ids, n.id) {
			n.sent = true
		}
	}
}

func (m *model) gotNotesSent(msg notesSentMsg) {
	m.release(msg.key)
	if msg.err == nil {
		for i := range m.pending[msg.session] {
			if p := &m.pending[msg.session][i]; p.id == msg.turn {
				p.queued = msg.queued
			}
		}
		m.notesSent(msg.row, msg.notes, msg.ids)
		m.say("%s sent to the agent", plural(len(msg.ids), "note"))
		return
	}
	m.pending[msg.session] = slices.DeleteFunc(m.pending[msg.session], func(p pendingPrompt) bool { return p.id == msg.turn })
	if msg.busy != "" {
		m.warn("Notes not sent: the agent is %s (see its Agent tab)", msg.busy)
		return
	}
	m.warn("Notes not sent: %s", msg.err.Error())
}
