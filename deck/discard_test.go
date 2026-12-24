package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// ctrl+c in a reply's box: closed, what's typed gone (no draft), said
// with its undo; ctrl+z: back as it was, on its row and tab; esc then:
// kept, as ever
func TestDiscardReply(t *testing.T) {
	m, s := boxedModel(t, "k1")
	press(m, "c")
	typed(m, "Half a thought")
	press(m, "ctrl+c")
	if m.ask != nil || len(m.talkDrafts) != 0 || !strings.Contains(m.note, "Comment discarded · ctrl+z") {
		t.Fatalf("ask %v, drafts %v, note %q", m.ask != nil, m.talkDrafts, m.note)
	}
	if strings.Contains(ansi.Strip(m.View()), "Half a thought") {
		t.Error("still shown")
	}
	showTab(m, tabMain) // (moved off its tab: back on it)
	press(m, "ctrl+z")
	if m.ask == nil || m.ask.talk == nil || m.ask.input.Value() != "Half a thought" || m.shownTab() != tabDiscussion {
		t.Fatalf("not back: %+v, tab %d", m.ask, m.shownTab())
	}
	typed(m, ", finished")
	press(m, "enter")
	if !strings.Contains(s.lastOf("github_draft_reply"), "Half a thought, finished") {
		t.Errorf("sent %q", s.lastOf("github_draft_reply"))
	}
}

// A draft left (esc), reopened, then ctrl+c: the draft gone too; ctrl+z:
// it kept again
func TestDiscardDraft(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	press(m, "c")
	typed(m, "Kept")
	press(m, "esc", "c")
	if m.ask == nil || m.ask.input.Value() != "Kept" {
		t.Fatalf("not back in its draft: %+v", m.ask)
	}
	press(m, "ctrl+c")
	if len(m.talkDrafts) != 0 {
		t.Fatalf("draft kept: %v", m.talkDrafts)
	}
	press(m, "ctrl+z")
	if len(m.talkDrafts) != 1 || m.ask == nil {
		t.Fatalf("not back: ask %v, drafts %v", m.ask != nil, m.talkDrafts)
	}
}

// An edit of mine discarded: its comment as it was, nothing sent nor kept
func TestDiscardEdit(t *testing.T) {
	m, s := boxedModel(t, "k2")
	press(m, "c")
	typed(m, " and more")
	n := len(s.called)
	press(m, "ctrl+c")
	if m.ask != nil || len(m.talkDrafts) != 0 || len(s.called) != n {
		t.Fatalf("ask %v, drafts %v, called %q", m.ask != nil, m.talkDrafts, s.called[n:])
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Fair: moving it") || strings.Contains(v, "and more") {
		t.Errorf("not as it was:\n%s", v)
	}
}

// Nothing typed: closed alone, nothing to bring back; past its time, or
// its row gone: ctrl+z brings nothing back (said why, the row gone)
func TestDiscardLimits(t *testing.T) {
	m, _ := boxedModel(t, "k1")
	press(m, "c", "ctrl+c")
	if m.ask != nil || m.discard != nil || strings.Contains(m.note, "discarded") {
		t.Fatalf("empty: ask %v, discard %v, note %q", m.ask != nil, m.discard, m.note)
	}
	press(m, "c")
	typed(m, "Late")
	press(m, "ctrl+c")
	m.discard.until = time.Now().Add(-time.Second)
	press(m, "ctrl+z")
	if m.ask != nil {
		t.Fatal("brought back past its time")
	}
	press(m, "c")
	typed(m, "Gone")
	press(m, "ctrl+c")
	m.discard.ask.talk.row = "pr:gone/repo#1"
	press(m, "ctrl+z")
	if m.ask != nil || !m.noteFailed || !strings.Contains(m.note, "no longer listed") {
		t.Fatalf("row gone: ask %v, note %q", m.ask != nil, m.note)
	}
}

// The Agent tab's prompt: discarded, its draft too; back with ctrl+z, its
// draft kept again
func TestDiscardPrompt(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	press(m, "i")
	typed(m, "Look again")
	press(m, "esc", "i")
	press(m, "ctrl+c")
	if m.ask != nil || len(m.drafts) != 0 || !strings.Contains(m.note, "Prompt discarded") {
		t.Fatalf("ask %v, drafts %v, note %q", m.ask != nil, m.drafts, m.note)
	}
	press(m, "ctrl+z")
	if m.ask == nil || !m.ask.pane || m.ask.input.Value() != "Look again" || m.drafts["1"].Text != "Look again" {
		t.Fatalf("not back: %+v, drafts %v", m.ask, m.drafts)
	}
}

// ctrl+c elsewhere: nothing, deck still running (q quits); a confirm, a
// picker, the filter: as esc
func TestCtrlCElsewhere(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "#4127")
	if cmd := m.key(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("the list: quit")
		}
	}
	pressStatus(m, "close")
	if m.confirm == nil {
		t.Fatal("no confirm")
	}
	n := len(s.called)
	press(m, "ctrl+c")
	if m.confirm != nil || len(s.called) != n {
		t.Fatalf("confirm: still open, or called %q", s.called[n:])
	}
	press(m, "s")
	if m.picker == nil {
		t.Fatal("no picker")
	}
	press(m, "ctrl+c")
	if m.picker != nil {
		t.Fatal("picker: still open")
	}
	press(m, "ctrl+f")
	typed(m, "round")
	press(m, "ctrl+c")
	if m.filtering || m.filter.Value() != "" {
		t.Fatalf("filter: %v %q", m.filtering, m.filter.Value())
	}
	press(m, "ctrl+z") // (nothing discarded: nothing)
	if m.ask != nil {
		t.Fatal("ctrl+z: a box opened")
	}
}

// ctrl+c in the peek: nothing, the peek kept, deck running
func TestCtrlCPeek(t *testing.T) {
	m, _ := demoModel(t)
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	if m.peekShown() == nil {
		t.Fatal("no peek")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if _, quit := msg.(tea.QuitMsg); quit {
				t.Fatal("quit")
			}
		}
	}
	if m.peekShown() == nil {
		t.Error("peek closed")
	}
}
