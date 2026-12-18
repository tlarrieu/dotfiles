package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The window titled by what deck shows: the details (always: beside the
// list, full), a diff's tab, neovim reviewing; back to the details', after
func TestWindowTitle(t *testing.T) {
	m, _, _, done := reviewing(t)
	check := func(what, want string) {
		t.Helper()
		if m.title != want {
			t.Errorf("%s: titled %q, want %q", what, m.title, want)
		}
	}
	press(m, "j")
	check("the details beside it", detailsTitle)
	press(m, "tab")
	check("the details full", detailsTitle)
	press(m, "tab")

	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	_, _ = m.Update(nil)
	check("its Code tab", codeTitle)
	showTab(m, tabDiscussion)
	_, _ = m.Update(nil)
	check("its Discussion tab", detailsTitle)
	m.selected().Dir = t.TempDir()
	press(m, "d", "d")
	check("reviewing", reviewTitle)
	drain(m, func() tea.Msg { return (*done)(nil) })
	check("reviewed", detailsTitle)
}

// A title resizing the window (the details' to a diff's): the frame
// drawn last held, till its new size is told (else drawn at the old,
// then the new); resizeHold past, drawn anew whatever the size
func TestResizeHold(t *testing.T) {
	m, s := demoModel(t)
	m.holdResize = true
	s.replies["github_pr_diff"] = sampleDiff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiscussion)
	_, _ = m.Update(nil)
	before := m.View()
	m.setTab(tabDiff)
	_, cmd := m.Update(nil)
	if m.title != codeTitle || m.View() != before {
		t.Fatalf("not held, resizing (%q)", m.title)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	if v := m.View(); v == before {
		t.Error("held still, resized")
	}
	// Back: held again; past resizeHold (the size the same), drawn anew
	m.setTab(tabDiscussion)
	_, _ = m.Update(nil)
	if !m.heldFrame() || cmd == nil {
		t.Fatal("not held, back")
	}
	m.holdUntil = time.Now().Add(-time.Millisecond) // (as resizeHeldMsg comes)
	_, _ = m.Update(resizeHeldMsg{})
	if m.heldFrame() || !strings.Contains(ansi.Strip(m.View()), "Discussion") {
		t.Error("held past resizeHold")
	}
}
