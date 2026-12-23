package main

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// notesModel: the demo's local work (no pull request), checked out here,
// its Code tab full screen on linesDiff, its agent up or not (session)
func notesModel(t *testing.T, session string) (*model, *stubs) {
	t.Helper()
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	s.replies["work_diff"] = linesDiff
	s.replies["work_pending"] = "# base pushed\n" + linesDiff
	s.replies["agent_free"] = ""
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = session, t.TempDir()
	if !workDiff(r) {
		t.Fatalf("not local work: %+v", r)
	}
	drain(m, m.fetchDetails())
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	return m, s
}

// noteOn: a note on the cursor's line, j times down from the first
func noteOn(t *testing.T, m *model, down int, text string) {
	t.Helper()
	if !m.lineOn() {
		drawn(m, "c")
	}
	for m.lines.at > 1 || m.lines.stop != "" { // (its first line)
		drawn(m, "k")
	}
	for range down {
		drawn(m, "j")
	}
	drawn(m, "c")
	if m.ask == nil || !strings.HasPrefix(ansi.Strip(m.ask.lead+m.ask.heading), "note on a.rb") || m.ask.talk == nil {
		t.Fatalf("not a note's box: %v", m.ask != nil)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAnnotation+"  a note for the agent") { // (its glyph, as the note kept: no title)
		t.Fatalf("not the note's glyph before its input:\n%s", v)
	}
	typed(m, text)
	drawn(m, "enter")
}

// c on a work's Code tab: line mode; c on a line a note, kept here (no
// GitHub), drawn under it, counted in the bottom line; c on it written
// anew (esc, unchanged: nothing left), x dropping it
func TestWorkNotes(t *testing.T) {
	m, s := notesModel(t, "")
	noteOn(t, m, 2, "Say two")
	if s.lastOf("github_draft_comment") != "" {
		t.Fatal("drafted on GitHub")
	}
	notes := m.workNotes[notesKey(m.selected())]
	if len(notes) != 1 || notes[0].first != (lineRef{"RIGHT", 2}) || len(notes[0].code) != 1 || notes[0].code[0].text != "deux" {
		t.Fatalf("notes: %+v", notes)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if code, said := lineOf(lines, "deux"), lineOf(lines, gAnnotation+"  Say two"); code < 0 || said <= code || lineOf(lines, gAnnotation+" note") >= 0 { // (no head: its glyph before its text)
		note := said
		t.Fatalf("not under its line (%d, %d, %d):\n%s", code, note, said, strings.Join(lines, "\n"))
	}
	if got := lines[len(lines)-1]; !strings.Contains(got, "1 note") {
		t.Errorf("not counted: %q", got)
	}
	lineOnStop(t, m, "note\x00"+itoa(notes[0].id))
	drawn(m, "c")
	if m.ask == nil || m.ask.input.Value() != "Say two" {
		t.Fatalf("not written anew: %v", m.ask != nil)
	}
	drawn(m, "esc")
	if len(m.talkDrafts) != 0 {
		t.Errorf("left as a draft: %+v", m.talkDrafts)
	}
	lineOnStop(t, m, "note\x00"+itoa(notes[0].id))
	drawn(m, "c")
	m.ask.input.SetValue("Say two, in English")
	drawn(m, "enter")
	if notes := m.workNotes[notesKey(m.selected())]; len(notes) != 1 || notes[0].text != "Say two, in English" {
		t.Fatalf("not written anew: %+v", notes)
	}
	lineOnStop(t, m, "note\x00"+itoa(notes[0].id))
	drawn(m, "x")
	if n := len(m.workNotes[notesKey(m.selected())]); n != 0 || m.confirm != nil {
		t.Errorf("not dropped: %d", n)
	}
}

// i (in line mode: on still, esc on the message back in it, left once
// they're sent), notes unsent: a message asked, then it and the notes to the agent, in
// one prompt (their files, lines, code); marked sent, dimmed, kept
func TestWorkNotesSent(t *testing.T) {
	m, s := notesModel(t, "1")
	noteOn(t, m, 2, "Say two")
	noteOn(t, m, 6, "Why onze?") // (past the first note too)
	drawn(m, "i")
	at := m.lines.at
	drawn(m, "esc")
	if m.ask != nil || !m.lineOn() || m.lines.at != at {
		t.Fatalf("esc: not back in line mode where it was: %v %+v", m.ask != nil, m.lines)
	}
	drawn(m, "i")
	if !m.lineOn() {
		t.Error("line mode left before they're sent")
	}
	if m.ask == nil || ansi.Strip(m.ask.lead) != "2 notes to agent on " || !strings.Contains(ansi.Strip(m.View()), gAgents+"  optional prompt") {
		t.Fatalf("no message asked: %v", m.ask != nil)
	}
	typed(m, "Look")
	drawn(m, "enter")
	want := "agent_prompt 1 Look\n\nNotes on your changes (2):\n\na.rb:2\n```\n+ deux\n```\nSay two\n\na.rb:11\n```\n+ onze\n```\nWhy onze?"
	if got := s.last(s.called); got != want {
		t.Fatalf("sent %q, want %q", got, want)
	}
	if m.lines != nil || m.shownTab() != tabAgent {
		t.Errorf("line mode not left, its Agent tab not shown (%d)", m.shownTab())
	}
	if m.unsentNotes(m.selected()) != 0 || len(m.workNotes[notesKey(m.selected())]) != 2 {
		t.Errorf("not marked sent: %+v", m.workNotes)
	}
	showTab(m, tabDiff)
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAnnotation+"  ") || strings.Contains(v, "note · sent") { // (sent: dimmed, no head)
		t.Errorf("not drawn as sent:\n%s", v)
	}
	drawn(m, "i") // (none unsent: its prompt, as ever)
	if m.ask == nil || !m.ask.pane {
		t.Errorf("not its prompt: %v", m.ask != nil)
	}
}

// Its agent waiting on me: not sent, the notes left unsent, its Agent
// tab shown all the same
func TestWorkNotesBusy(t *testing.T) {
	m, s := notesModel(t, "1")
	noteOn(t, m, 2, "Say two")
	drawn(m, "esc", "i", "esc") // (from the row: esc, back off the mode)
	if m.ask != nil || m.lines != nil {
		t.Fatalf("esc: not back as it was: %v %+v", m.ask != nil, m.lines)
	}
	s.replies["agent_free"] = "!waiting on you"
	drawn(m, "c", "i", "enter")
	if m.shownTab() != tabAgent { // (its question there, to answer)
		t.Errorf("not on its Agent tab: %d", m.shownTab())
	}
	if !strings.Contains(s.last(s.failed), "the agent is waiting on you") || m.unsentNotes(m.selected()) != 1 {
		t.Errorf("sent: %q", s.last(s.failed))
	}
	if len(m.pending["1"]) != 0 {
		t.Errorf("a turn pending: %+v", m.pending["1"])
	}
}

// No agent on the row: one spawned in place, in its checkout, the notes
// its first prompt
func TestWorkNotesSpawn(t *testing.T) {
	m, s := notesModel(t, "")
	noteOn(t, m, 1, "Keep it")
	drawn(m, "esc", "esc", "i", "enter") // (off the mode first: i from the row)
	r := m.selected()
	want := "AGENT_DIR=" + r.Dir + " AGENT_IN_PLACE=yes agent-spawn A note on your changes:\n\na.rb:2 (old)\n```\n- two\n```\nKeep it"
	if got := s.last(s.ran); got != want {
		t.Fatalf("ran %q, want %q", got, want)
	}
	if _, ok := m.spawns[r.Key]; !ok || m.unsentNotes(r) != 0 || m.shownTab() != tabAgent {
		t.Errorf("no spawn told, or unsent: %v", m.spawns)
	}
}

// Its agent not started (no slot left, say): the notes unsent again
func TestWorkNotesNotSpawned(t *testing.T) {
	m, s := notesModel(t, "")
	s.exited = make(chan error, 1)
	s.exited <- errors.New("exit status 1")
	noteOn(t, m, 1, "Keep it")
	drawn(m, "esc", "esc", "i", "enter")
	r := m.selected()
	if _, ok := m.spawns[r.Key]; ok || m.unsentNotes(r) != 1 || !strings.Contains(s.last(s.failed), "Notes not sent") {
		t.Errorf("spawns %v, unsent %d, note %q", m.spawns, m.unsentNotes(r), s.last(s.failed))
	}
}

// The work's diff again: each note found by its code, moved; not found,
// sent: dropped, not sent: outdated, at its file's top
func TestFollowNotes(t *testing.T) {
	m, _ := notesModel(t, "1")
	noteOn(t, m, 2, "Say two")
	noteOn(t, m, 6, "Why onze?") // (past the first note too)
	r := m.selected()
	notes := m.workNotes[notesKey(r)]
	notes[1].sent = true
	moved := "diff --git a/a.rb b/a.rb\n--- a/a.rb\n+++ b/a.rb\n" +
		"@@ -1,3 +1,5 @@\n+zero\n+half\n one\n-two\n+deux\n three\n"
	m.gotDiff(diffMsg{key: diffKey(r), d: parseDiff(moved)})
	if got := m.workNotes[notesKey(r)]; len(got) != 1 || got[0].last != (lineRef{"RIGHT", 4}) || got[0].outdated {
		t.Fatalf("not followed: %+v", got)
	}
	gone := "diff --git a/a.rb b/a.rb\n--- a/a.rb\n+++ b/a.rb\n@@ -1,3 +1,3 @@\n one\n-two\n+dos\n three\n"
	m.gotDiff(diffMsg{key: diffKey(r), d: parseDiff(gone)})
	if got := m.workNotes[notesKey(r)]; len(got) != 1 || !got[0].outdated {
		t.Fatalf("not outdated: %+v", got)
	}
	m.gen++
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if head, note, code := lineOf(lines, "a.rb"), lineOf(lines, "outdated"), lineOf(lines, "dos"); note < head || code < note {
		t.Errorf("not at its file's top (%d, %d, %d):\n%s", head, note, code, strings.Join(lines, "\n"))
	}
	if !strings.Contains(notesPrompt("", got(m)), "(these lines have changed since)") {
		t.Error("not told changed")
	}
}

func got(m *model) []*workNote { return m.workNotes[notesKey(m.selected())] }

// Its branch never pushed: its Pending tab shows all of it, notes there
// as on the Code tab
func TestWorkNotesPending(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	s.replies["work_diff"] = linesDiff
	s.replies["work_pending"] = "# base unpushed\n" + linesDiff
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	drain(m, m.fetchDetails())
	showTab(m, tabPending)
	press(m, "tab")
	_ = m.View()
	if !m.notesHere(r, tabPending) {
		t.Fatal("no notes on its Pending tab")
	}
	noteOn(t, m, 2, "Say two")
	if v := ansi.Strip(m.View()); !strings.Contains(v, gAnnotation+"  Say two") || m.unsentNotes(r) != 1 {
		t.Fatalf("not drawn:\n%s", v)
	}
	lineOnStop(t, m, "note\x00"+itoa(got(m)[0].id))
	drawn(m, "x")
	if m.unsentNotes(r) != 0 {
		t.Error("its stop not reached on the Pending tab")
	}
}

// a note's box open on a line, or left: the line barred, as a note kept
// is; ctrl+c dropping it (nothing kept, its bar gone), ctrl+z back
func TestWorkNoteBoxMarked(t *testing.T) {
	m, _ := notesModel(t, "")
	drawn(m, "c")
	for m.lines.at > 1 || m.lines.stop != "" {
		drawn(m, "k")
	}
	drawn(m, "j", "j", "c")
	typed(m, "Say two")
	barred := func() bool {
		l := lineOf(strings.Split(ansi.Strip(m.View()), "\n"), "deux")
		return l >= 0 && strings.Contains(strings.Split(ansi.Strip(m.View()), "\n")[l], "▎")
	}
	if !barred() {
		t.Fatalf("its line not barred:\n%s", ansi.Strip(m.View()))
	}
	drawn(m, "ctrl+c")
	if m.ask != nil || len(m.talkDrafts) != 0 || len(m.workNotes[notesKey(m.selected())]) != 0 {
		t.Fatalf("not dropped: %v %+v", m.ask != nil, m.talkDrafts)
	}
	if barred() {
		t.Error("still barred once dropped")
	}
	drawn(m, "ctrl+z")
	if m.ask == nil || m.ask.input.Value() != "Say two" || !barred() {
		t.Fatalf("not back: %v", m.ask != nil)
	}
	drawn(m, "enter")
	notes := m.workNotes[notesKey(m.selected())]
	lineOnStop(t, m, "note\x00"+itoa(notes[0].id))
	drawn(m, "c")
	m.ask.input.SetValue("Say three")
	drawn(m, "ctrl+c")
	if notes := m.workNotes[notesKey(m.selected())]; m.ask != nil || len(notes) != 1 || notes[0].text != "Say two" {
		t.Fatalf("a note kept, written anew, then dropped: %v %+v", m.ask != nil, notes)
	}
}
