package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Back at the top (G, then g): the first section's header and its first
// subsection's in sight, the cursor's row under them
func TestScrollBackToHeaders(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 16})
	press(m, "G")
	m.View() // scrolled down (the offset moves as the list draws)
	press(m, "g", "g")
	lines := strings.Split(ansi.Strip(m.viewList(120)), "\n")
	if !strings.Contains(lines[0], "Inbox") || !strings.Contains(lines[2], "E-invoicing") ||
		!strings.Contains(lines[3], "Export invoices as Factur-X") {
		t.Errorf("top:\n%s", strings.Join(lines[:5], "\n"))
	}
}

// A filter matching a child alone: its parent shown too (else the child,
// under no header, would be selectable but never drawn)
func TestFilterKeepsParent(t *testing.T) {
	m, _ := demoModel(t)
	m.filter.SetValue("detached")
	m.refilter()
	if len(m.visible) != 2 || m.visible[0].Key != "pr:acme/api#4127" || m.visible[1].Key != "place:1" {
		var keys []string
		for _, r := range m.visible {
			keys = append(keys, r.Key)
		}
		t.Errorf("visible: %v", keys)
	}
}

// Skills (or an image) answered for an earlier prompt: not in the one open
func TestAskAnswersStayTheirs(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "linear:INV-31")
	press(m, "s")
	open := m.ask
	m.Update(askMsg{&ask{}, skillsMsg{{"stale", "from an earlier prompt"}}})
	if len(open.skills) > 0 && open.skills[0].name == "stale" {
		t.Errorf("an earlier prompt's skills: %v", open.skills)
	}
	m.Update(askMsg{open, skillsMsg{{"fresh", "its own"}}})
	if len(open.skills) != 1 || open.skills[0].name != "fresh" {
		t.Errorf("its own skills: %v", open.skills)
	}
}

// A rerun asked while a refresh runs (a push, during r): run after it,
// not dropped
func TestRerunAfterRefresh(t *testing.T) {
	m, _ := demoModel(t)
	m.refreshing = true
	m.Update(doneMsg{rerun: []string{"local-work"}})
	if len(m.rerun) != 1 {
		t.Fatalf("rerun dropped: %v", m.rerun)
	}
	_, cmd := m.Update(refreshedMsg{})
	if cmd == nil || !m.refreshing || len(m.rerun) != 0 {
		t.Errorf("not rerun: refreshing %v, pending %v", m.refreshing, m.rerun)
	}
}

// The wheel over the details: them scrolled, three lines a notch; over
// the list beside them, or with a dialog up: nothing
func TestWheelScrollsDetails(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	pickKey(t, m, "pr:acme/api#4127")
	m.setTab(tabChecks)
	wheel := func(x int, b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: x, Y: 5, Button: b, Action: tea.MouseActionPress})
	}
	wheel(100, tea.MouseButtonWheelDown)
	if m.scroll != 3 {
		t.Errorf("over the details, down: %d", m.scroll)
	}
	wheel(10, tea.MouseButtonWheelDown)
	if m.scroll != 3 {
		t.Errorf("over the list: %d", m.scroll)
	}
	wheel(100, tea.MouseButtonWheelUp)
	if m.scroll != 0 {
		t.Errorf("over the details, up: %d", m.scroll)
	}
	press(m, "s")
	wheel(100, tea.MouseButtonWheelDown)
	if m.ask == nil || m.scroll != 0 {
		t.Errorf("under a prompt: %d", m.scroll)
	}
}

// The details hidden: the wheel moves the cursor a row, as j, k
func TestWheelMovesCursor(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.detailOpen = false
	from := m.cursor
	wheel := func(b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: 10, Y: 5, Button: b, Action: tea.MouseActionPress})
	}
	wheel(tea.MouseButtonWheelDown)
	wheel(tea.MouseButtonWheelDown)
	if m.cursor != from+2 {
		t.Errorf("down twice: %d, from %d", m.cursor, from)
	}
	wheel(tea.MouseButtonWheelUp)
	if m.cursor != from+1 {
		t.Errorf("then up: %d, from %d", m.cursor, from)
	}
}

// Sentry's issues: in the inbox, after Plan's projects, under a Sentry
// subsection of their own (their glyph, their count: the unlinked ones)
func TestSentryInInbox(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 200})
	frame := ansi.Strip(m.viewList(120))
	inbox, sentry, build := strings.Index(frame, gInbox+" Inbox"), strings.Index(frame, gLevel+" Sentry"), strings.Index(frame, "Build")
	if inbox < 0 || sentry < inbox || build < sentry ||
		sentry < strings.LastIndex(frame[:build], gProject) {
		t.Errorf("no Sentry subsection after the projects, in the inbox:\n%s", frame)
	}
	if line := strings.SplitN(frame[sentry:], "\n", 2)[0]; !strings.HasSuffix(strings.TrimSpace(line), "2") {
		t.Errorf("Sentry's count: %q", line)
	}
}
