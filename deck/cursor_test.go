package main

import (
	"deck/glyphs"
	"deck/ui"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// cursorLine: the frame's line the cursor is on, and its column
func cursorLine(t *testing.T, m *model) (string, int) {
	t.Helper()
	frame := m.View()
	if strings.Contains(frame, ui.CursorMark) {
		t.Fatal("the mark stayed in the frame")
	}
	at := ui.CursorAt.Load()
	if at == nil {
		t.Fatal("no cursor")
	}
	return ansi.Strip(strings.Split(frame, "\n")[at[0]]), at[1]
}

func before(line string, col int) string { return ansi.Truncate(line, col, "") }

func TestCursorInFilter(t *testing.T) {
	m, _ := demoModel(t)
	m.View()
	if ui.CursorAt.Load() != nil {
		t.Fatal("a cursor with nothing to type in")
	}
	press(m, "ctrl+f")
	line, col := cursorLine(t, m)
	if got := before(line, col); !strings.HasSuffix(got, " "+glyphs.Filter+"  ") {
		t.Fatalf("empty: cursor after %q", got)
	}
	typed(m, "api")
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	line, col = cursorLine(t, m)
	if got := before(line, col); !strings.HasSuffix(got, glyphs.Filter+"  ap") {
		t.Fatalf("cursor after %q", got)
	}
}

func TestCursorInPrompt(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api")
	press(m, "i")
	typed(m, "ab")
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	line, col := cursorLine(t, m)
	if got := before(line, col); !strings.HasSuffix(got, gAgents+"  a") {
		t.Fatalf("cursor after %q", got)
	}
	if !strings.Contains(line, gAgents+"  ab") {
		t.Fatalf("the text moved: %q", line)
	}
}
