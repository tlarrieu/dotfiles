package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// ctrl+left/right: a word back, a word on, in every text box (the
// prompt's textarea, the filters' textinput)
func TestCtrlArrowsAcrossWords(t *testing.T) {
	ctrlLeft, ctrlRight := tea.KeyMsg{Type: tea.KeyCtrlLeft}, tea.KeyMsg{Type: tea.KeyCtrlRight}

	in := promptInput("")
	in.Focus()
	in.SetValue("one two three")
	in, _ = in.Update(ctrlLeft)
	if got := in.LineInfo().ColumnOffset; got != 8 {
		t.Fatalf("prompt, ctrl+left: column %d, want 8", got)
	}
	in, _ = in.Update(ctrlLeft)
	in, _ = in.Update(ctrlRight)
	if got := in.LineInfo().ColumnOffset; got != 7 {
		t.Fatalf("prompt, ctrl+right: column %d, want 7", got)
	}

	m, _ := demoModel(t)
	p := newPicker(nil, "", nil, false, nil)
	for name, f := range map[string]*textinput.Model{"filter": &m.filter, "picker": &p.filter} {
		f.Focus()
		f.SetValue("one two three")
		*f, _ = f.Update(ctrlLeft)
		if got := f.Position(); got != 8 {
			t.Fatalf("%s, ctrl+left: position %d, want 8", name, got)
		}
		*f, _ = f.Update(ctrlLeft)
		*f, _ = f.Update(ctrlRight)
		if got := f.Position(); got != 7 {
			t.Fatalf("%s, ctrl+right: position %d, want 7", name, got)
		}
	}
}

// A paste taller than the box (its rows: promptLines at most), at its end
// or in the middle of what's typed: the cursor in sight where it lands, in
// a comment's dialog as in the Agent tab's prompt (the textarea scrolled to
// it over what it drew before the paste, a line: it couldn't)
func TestPasteShowsTheCursor(t *testing.T) {
	var b strings.Builder
	for i := range 3 * promptLines {
		fmt.Fprintf(&b, "pasted line %d\n", i)
	}
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(b.String()), Paste: true}
	for _, middle := range []bool{false, true} {
		m, _ := demoModel(t)
		m.ask = &ask{input: promptInput(""), plain: true}
		m.ask.input.Focus()
		if middle {
			typed(m, "before after")
			for range len("after") {
				m.Update(tea.KeyMsg{Type: tea.KeyLeft})
			}
		}
		m.viewAsk(120, 40) // (drawn before it, a line)
		m.Update(paste)
		if v := m.viewAsk(120, 40); !strings.Contains(v, cursorMark) {
			t.Errorf("dialog, in the middle %v: the cursor out of sight", middle)
		}
	}
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pick(t, m, "api")
	press(m, "i")
	if m.inlineOn(m.selected()) == nil {
		t.Fatal("no inline prompt")
	}
	m.View()
	m.Update(paste)
	if m.View(); cursorAt.Load() == nil { // (the frame's cursor, its mark taken out: see placeCursor)
		t.Error("Agent tab: the cursor out of sight")
	}
}
