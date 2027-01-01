package main

import (
	"cmp"
	"deck/board"
	"deck/diff"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Notes on a work's code, kept in memory alone: deck quitting drops them. i
// sends the unsent ones to its agent, in one prompt.

// workNote: a note on lines of a work's diff. Outdated when its code isn't
// found again: sent all the same, at its file's top.
type workNote struct {
	id          int
	path        string
	first, last diff.Ref
	code        []ui.DiffLine
	text        string
	sent        bool
	outdated    bool
	fresh       bool // written on what's new: its signs and old lines are that diff's
}

// notesKey: its work's diff key, a pull request's its checkout's; "" for
// none.
func (m *model) notesKey(r *board.Row) string {
	return workKey(m.codeDir(r))
}

// notesHere: whether r's code can be noted on, for its agent: checked out here,
// and what's shown is what's there
func (m *model) notesHere(r *board.Row, tab int) bool {
	key := m.notesKey(r)
	d := m.diffs[key]
	return codeTab(tab) && key != "" && (d == nil || !d.code.Behind)
}

func (m *model) linesHere(r *board.Row) bool {
	tab := m.shownTab()
	return codeTab(tab) && (diffPR(r) != nil || m.notesHere(r, tab))
}

func (m *model) unsentNotes(r *board.Row) int {
	return count(m.workNotes[m.notesKey(r)], func(n *workNote) bool { return !n.sent })
}

// flatLine: numbers in the old code and the new; 0: not there.
type flatLine struct {
	ui.DiffLine
	old, new int
}

func flatFile(f diff.File) []flatLine {
	var out []flatLine
	for _, h := range f.Hunks {
		old := h.Old
		for _, l := range h.Lines {
			fl := flatLine{DiffLine: l}
			switch l.Sign {
			case '-':
				fl.old = l.Num
				old++
			case '+':
				fl.new = l.Num
			default:
				fl.old, fl.new = old, l.Num
				old++
			}
			out = append(out, fl)
		}
	}
	return out
}

func (l flatLine) on(ref diff.Ref) bool {
	if ref.Side == "LEFT" {
		return l.Sign != '+' && l.old == ref.Num
	}
	return l.Sign != '-' && l.new == ref.Num
}

func (l flatLine) at(side string) diff.Ref {
	if side == "LEFT" {
		return diff.Ref{Side: side, Num: l.old}
	}
	return diff.Ref{Side: side, Num: l.new}
}

func fileOf(d *rowDiff, path string) *diff.File {
	if d == nil {
		return nil
	}
	for i := range d.Files {
		if d.Files[i].Path == path {
			return &d.Files[i]
		}
	}
	return nil
}

// noteCode: nil if not there, or the file's head.
func noteCode(d *rowDiff, path string, first, last diff.Ref) []ui.DiffLine {
	f := fileOf(d, path)
	if f == nil || last.Side == "" {
		return nil
	}
	flat := flatFile(*f)
	from := slices.IndexFunc(flat, func(l flatLine) bool { return l.on(first) })
	to := slices.IndexFunc(flat, func(l flatLine) bool { return l.on(last) })
	if from < 0 || to < from {
		return nil
	}
	var out []ui.DiffLine
	for _, l := range flat[from : to+1] {
		out = append(out, ui.DiffLine{Sign: l.Sign, Num: l.Num, Text: l.Text})
	}
	return out
}

// saveNote: an existing note of mine there, not outdated, is rewritten and
// unsent again.
func (m *model) saveNote(r *board.Row, tab int, path string, first, last diff.Ref, text string) {
	key, fresh := m.notesKey(r), tab == tabNew
	if m.lines != nil {
		m.lines.anchor = -1
	}
	for _, n := range m.workNotes[key] {
		if n.path == path && n.first == first && n.last == last && !n.outdated && (n.fresh == fresh || n.onNew()) {
			n.text, n.sent = text, false
			return
		}
	}
	if m.workNotes == nil {
		m.workNotes = map[string][]*workNote{}
	}
	m.noteIDs++
	m.workNotes[key] = append(m.workNotes[key], &workNote{id: m.noteIDs, path: path, first: first, last: last,
		code: noteCode(m.tabDiffOf(r, tab), path, first, last), text: text, fresh: fresh})
}

func (m *model) workNote(r *board.Row, id int) *workNote {
	for _, n := range m.workNotes[m.notesKey(r)] {
		if n.id == id {
			return n
		}
	}
	return nil
}

// dropNote: x on a note: gone (nothing sent: nothing asked)
func (m *model) dropNote(r *board.Row, id int) {
	key := m.notesKey(r)
	m.workNotes[key] = slices.DeleteFunc(m.workNotes[key], func(n *workNote) bool { return n.id == id })
	delete(m.leftTexts, workNoteKey+itoa(id))
}

// rewriteNote: c on a note: a box under its lines, or a dialog when
// outdated.
func (m *model) rewriteNote(r *board.Row, id int) tea.Cmd {
	n := m.workNote(r, id)
	if n == nil {
		return nil
	}
	if !n.outdated {
		for i, c := range m.paneCodes {
			if c.Path == n.path && !c.File && (c.Left == n.last || c.Right == n.last) {
				cmd := m.linesBox(r, n.path, i, n.first, n.last, true)
				if a := m.ask; a != nil && a.talk != nil {
					a.talk.was = n.text // unchanged, esc keeps nothing
					if strings.TrimSpace(a.Input.Value()) == "" {
						a.Input.SetValue(n.text)
					}
				}
				return cmd
			}
		}
	}
	cmd := m.openText(n.path+", "+linesSaid(n.first, n.last), "a note, in markdown", func(text string) tea.Cmd {
		if n := m.workNote(r, id); n != nil && strings.TrimSpace(text) != "" {
			n.text, n.sent = text, false
		}
		return nil
	})
	if m.ask != nil {
		m.ask.lead = theme.Dim.Render("note on ") // as its box's glyph
		m.ask.Glyph(gAgents)
		m.ask.Input.SetValue(n.text)
		m.backTo(workNoteKey + itoa(id))
	}
	return cmd
}

// onNew: its lines are the new code's alone: the same ones in both diffs
func (n *workNote) onNew() bool { return n.first.Side != "LEFT" && n.last.Side != "LEFT" }

// followNotes: finds each note again by its code, in the work's re-fetched
// diff. Not found: kept as outdated, or dropped when sent. One on what was new,
// seen since: on all its code from then on
func (m *model) followNotes(key string, d *rowDiff) {
	notes := m.workNotes[key]
	if len(notes) == 0 {
		return
	}
	kept := notes[:0]
	for _, n := range notes {
		in := d
		if n.fresh {
			in = d.fresh
		}
		first, last, ok := findNote(in, n)
		if !ok && n.fresh {
			n.fresh = false
			if first, last, ok = findNew(d, n); ok {
				n.code = noteCode(d, n.path, first, last)
			}
		}
		if ok {
			n.first, n.last, n.outdated = first, last, false
			kept = append(kept, n)
		} else if !n.sent {
			n.outdated = true
			kept = append(kept, n)
		}
	}
	m.workNotes[key] = kept
}

// findNew: as findNote, by the new code's lines alone, whatever their signs
func findNew(d *rowDiff, n *workNote) (first, last diff.Ref, ok bool) {
	f := fileOf(d, n.path)
	if f == nil || !n.onNew() {
		return first, last, false
	}
	plainly := func(lines []ui.DiffLine) []ui.DiffLine {
		var out []ui.DiffLine
		for _, l := range lines {
			if l.Sign != '-' {
				out = append(out, ui.DiffLine{Sign: ' ', Num: l.Num, Text: l.Text})
			}
		}
		return out
	}
	bare := *n
	bare.code = plainly(n.code)
	in := diff.File{Path: f.Path}
	for _, h := range f.Hunks {
		in.Hunks = append(in.Hunks, diff.Hunk{Lines: plainly(h.Lines)})
	}
	return findNote(&rowDiff{Diff: diff.Diff{Files: []diff.File{in}}}, &bare)
}

// findNote: n's lines, found by code; ok false: not there.
func findNote(d *rowDiff, n *workNote) (first, last diff.Ref, ok bool) {
	f := fileOf(d, n.path)
	if f == nil || len(n.code) == 0 {
		return first, last, false
	}
	flat := flatFile(*f)
	best := -1
	for i := 0; i+len(n.code) <= len(flat); i++ {
		same := true
		for k, c := range n.code {
			if flat[i+k].Sign != c.Sign || flat[i+k].Text != c.Text {
				same = false
				break
			}
		}
		if !same {
			continue
		}
		end := flat[i+len(n.code)-1].at(n.last.Side).Num
		if best < 0 || abs(end-n.last.Num) < abs(flat[best+len(n.code)-1].at(n.last.Side).Num-n.last.Num) {
			best = i
		}
	}
	if best < 0 {
		return first, last, false
	}
	return flat[best].at(n.first.Side), flat[best+len(n.code)-1].at(n.last.Side), true
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// noteThreads: the one written anew is left out; it's in its box.
func (m *model) noteThreads(r *board.Row, tab int) []thread {
	if !m.notesHere(r, tab) {
		return nil
	}
	var b *talkBox
	if a := m.ask; a != nil && a.talk != nil && a.talk.row == r.Key && a.talk.code >= 0 {
		b = a.talk
	}
	var out []thread
	for _, n := range m.workNotes[m.notesKey(r)] {
		if n.fresh != (tab == tabNew) && (n.outdated || !n.onNew()) { // the other diff's alone
			continue
		}
		if b != nil && !n.outdated && b.path == n.path && b.first == n.first && b.last == n.last {
			continue
		}
		t := thread{note: n.id, noteSent: n.sent,
			Thread: pullrequest.Thread{Path: n.path, Line: n.last.Num, Side: n.last.Side, Body: n.text, Mine: true, Author: "me", Outdated: n.outdated}}
		t.Start = rangeStart(n.first, n.last)
		if n.outdated && len(n.code) > 0 {
			for _, l := range n.code {
				t.Hunk = append(t.Hunk, string(l.Sign)+l.Text)
			}
			if f := flatOf(n.code, n.first); f.old+f.new > 0 {
				t.HunkOld, t.HunkNew = f.old, f.new
			}
		}
		out = append(out, t)
	}
	return out
}

func flatOf(code []ui.DiffLine, first diff.Ref) flatLine {
	l := flatLine{DiffLine: code[0]}
	switch {
	case code[0].Sign == '-':
		l.old = code[0].Num
	case first.Side == "LEFT":
		l.old, l.new = first.Num, code[0].Num
	default:
		l.new = code[0].Num
	}
	return l
}

// notesPrompt: the unsent notes as one prompt, after the message if any.
// Outdated notes are told so.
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
				b.WriteString(string(l.Sign) + " " + l.Text + "\n")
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

// noteWhere: n's file and lines, as path:12-14; old-code lines say so.
func noteWhere(n *workNote) string {
	switch {
	case n.last.Side == "":
		return n.path
	case n.first == n.last:
		return fmt.Sprintf("%s:%d%s", n.path, n.last.Num, oldSaid(n.last))
	case n.first.Side == n.last.Side:
		return fmt.Sprintf("%s:%d-%d%s", n.path, n.first.Num, n.last.Num, oldSaid(n.last))
	}
	return fmt.Sprintf("%s:%d%s-%d%s", n.path, n.first.Num, oldSaid(n.first), n.last.Num, oldSaid(n.last))
}

func oldSaid(l diff.Ref) string {
	if l.Side == "LEFT" {
		return " (old)"
	}
	return ""
}

// sendNotes: i on the row sends the unsent notes to its agent in one prompt.
// Queued while it works; with none, one is spawned in place, in the row's
// checkout.
func (m *model) sendNotes(r *board.Row) tea.Cmd {
	var notes []*workNote
	for _, n := range m.workNotes[m.notesKey(r)] {
		if !n.sent {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 {
		m.say("No notes to send: c on lines in line mode to write one")
		return nil
	}
	if agentAt(r) != "" && m.inTerminal(agentAt(r)) {
		return nil
	}
	if agentAt(r) == "" && m.eggFor(r) != noEgg {
		m.warn("Its agent's on its way: i again once it's up")
		return nil
	}
	lead, glyph := theme.Bold.Render(ui.Plural(len(notes), "note"))+theme.Dim.Render(" to agent on "), gAgents
	if agentAt(r) == "" {
		lead, glyph = theme.Bold.Render(ui.Plural(len(notes), "note"))+theme.Dim.Render(" to a new agent in "), gAgentSpawning
	}
	ids := idsOf(notes)
	cmd := m.openText(r.Label(), "optional prompt", func(message string) tea.Cmd {
		var still []*workNote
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
	m.ask.Glyph(glyph)
	m.backTo("notes\x00" + r.Key)
	return cmd
}

func idsOf(notes []*workNote) []int {
	ids := make([]int, len(notes))
	for i, n := range notes {
		ids[i] = n.id
	}
	return ids
}

// notesSentMsg: the notes' ids sent to the agent in session; err: not sent.
type notesSentMsg struct {
	key, notes string
	row        string
	session    string
	turn       int
	ids        []int
	err        error
	busy       string
	queued     bool
	seen       codeSeen // read, as I sent notes on it
}

func (m *model) notesTo(r *board.Row, notes []*workNote, prompt string) tea.Cmd {
	ids, seen := idsOf(notes), m.codeNow(r)
	if agentAt(r) == "" {
		exited := m.run([]string{"AGENT_DIR=" + m.codeDir(r), "AGENT_IN_PLACE=yes"}, "agent-spawn", prompt)
		if exited == nil {
			return nil
		}
		m.spawnFor(r, prompt)
		m.notesSent(r.Key, m.notesKey(r), ids)
		msg := notesSpawned{row: r.Key, notes: m.notesKey(r), ids: ids, at: m.spawns[r.Key], seen: seen}
		return func() tea.Msg {
			msg.err = <-exited
			return msg
		}
	}
	if sel := m.selected(); sel != nil && sel.Key == r.Key && r.Lead == nil {
		m.setTab(tabAgent)
	}
	session, sh := agentAt(r), m.sh
	queued := false
	if state, ok := m.agentState(session); ok {
		queued = state == "running"
	}
	m.sends++
	id := m.sends
	m.pending[session] = append(m.pending[session], pendingPrompt{id: id, text: prompt, at: time.Now(), queued: queued})
	msg := notesSentMsg{key: syncKey(r), row: r.Key, notes: m.notesKey(r), session: session, turn: id, ids: ids, seen: seen}
	return m.workOn(r, func() tea.Msg {
		if out, err := sh("agent_free", session); err != nil {
			if busy := cmp.Or(strings.TrimSpace(out), "gone"); !freeEnough(busy) {
				msg.err, msg.busy = err, busy
				return msg
			}
			msg.queued = true
		}
		msg.err = m.sendPieces(session, []ui.Piece{{Text: prompt}}, false)
		return msg
	})
}

// notesSpawned: the notes' ids, for the agent spawned; err: not started.
type notesSpawned struct {
	row, notes string
	ids        []int
	at         time.Time
	err        error
	seen       codeSeen
}

// gotNotesSpawned: a failed spawn leaves its notes unsent again.
func (m *model) gotNotesSpawned(msg notesSpawned) tea.Cmd {
	if msg.err == nil {
		return m.markCode(msg.seen)
	}
	for _, n := range m.workNotes[msg.notes] {
		if slices.Contains(msg.ids, n.id) {
			n.sent = false
		}
	}
	m.notSpawned(msg.row, msg.at)
	m.failed("Notes not sent: their agent didn't start")
	return nil
}

// notesSent: marks them sent. Line mode stays on until then (i works from
// it).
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

func (m *model) gotNotesSent(msg notesSentMsg) tea.Cmd {
	m.release(msg.key)
	if msg.err == nil {
		m.setQueued(msg.session, msg.turn, msg.queued)
		m.notesSent(msg.row, msg.notes, msg.ids)
		return m.markCode(msg.seen)
	}
	m.dropPending(msg.session, msg.turn)
	if msg.busy != "" {
		m.failed("Notes not sent: the agent is %s (see its Agent tab)", msg.busy)
		return nil
	}
	m.failed("Notes not sent: %s", msg.err.Error())
	return nil
}
