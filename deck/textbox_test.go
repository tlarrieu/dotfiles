package main

import (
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
