package main

import (
	"deck/ui"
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

	in := ui.NewInput("")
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
	for name, f := range map[string]*textinput.Model{"filter": &m.filter, "picker": &p.Filter} {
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

// A paste taller than the box. The textarea scrolled over what it drew
// before the paste: it couldn't
func TestPasteShowsTheCursor(t *testing.T) {
	var b strings.Builder
	for i := range 3 * ui.PromptLines {
		fmt.Fprintf(&b, "pasted line %d\n", i)
	}
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(b.String()), Paste: true}
	for _, middle := range []bool{false, true} {
		m, _ := demoModel(t)
		m.ask = &ask{Prompt: ui.Prompt{Input: ui.NewInput("")}, plain: true}
		m.ask.Input.Focus()
		if middle {
			typed(m, "before after")
			for range len("after") {
				m.Update(tea.KeyMsg{Type: tea.KeyLeft})
			}
		}
		m.viewAsk(120, 40) // drawn before it, a line
		m.Update(paste)
		if v := m.viewAsk(120, 40); !strings.Contains(v, ui.CursorMark) {
			t.Errorf("dialog, in the middle %v: the cursor out of sight", middle)
		}
	}
	m, _ := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	press(m, "i")
	if m.inlineOn(m.selected()) == nil {
		t.Fatal("no inline prompt")
	}
	m.View()
	m.Update(paste)
	if m.View(); ui.CursorAt.Load() == nil { // the frame's cursor, its mark taken out
		t.Error("Agent tab: the cursor out of sight")
	}
}

// openBoxes: the boxes typed in, each its own way
var openBoxes = map[string]func(*testing.T) *model{
	"dialog": func(t *testing.T) *model {
		m := onAPI(t)
		m.ask = &ask{Prompt: ui.Prompt{Input: ui.NewInput("")}, plain: true}
		m.ask.Input.Focus()
		return m
	},
	"inline": func(t *testing.T) *model {
		m := onAPI(t)
		press(m, "i")
		return m
	},
	"comment": func(t *testing.T) *model {
		m, _ := boxedModel(t, "k1")
		press(m, "c")
		return m
	},
	"answer": func(t *testing.T) *model {
		m := answerModel(t, `{"id":"p1","tool":"AskUserQuestion","input":{"questions":[`+
			`{"question":"Which one?","header":"Pick","options":[{"label":"A"},{"label":"B"}]}]}}`)
		press(m, "i", "3")
		return m
	},
}

func onAPI(t *testing.T) *model {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	pick(t, m, "api")
	return m
}

// The wheel over a box: its text scrolled, its cursor along, to its very ends
func TestWheelOnBox(t *testing.T) {
	var b strings.Builder
	for i := range 3 * ui.PromptLines {
		fmt.Fprintf(&b, "typed %02d\n", i)
	}
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(b.String() + "its end"), Paste: true}
	for name, open := range openBoxes {
		t.Run(name, func(t *testing.T) {
			m := open(t)
			m.Update(paste)
			_, in := m.inBox()
			wantIn(t, screen(m), "typed 29", "its end")
			y := screenRow(m, "typed 29")
			wheel := func(times int, b tea.MouseButton) string {
				for range times {
					m.Update(tea.MouseMsg{X: m.boxAt.X + 20, Y: y, Button: b, Action: tea.MouseActionPress})
				}
				return screen(m)
			}
			if v := wheel(1, tea.MouseButtonWheelUp); strings.Contains(v, "its end") || !strings.Contains(v, "typed 18") || in.Line() != 27 {
				t.Errorf("by %d, on line %d:\n%s", wheelLines, in.Line(), v)
			}
			if strings.Contains(m.frame, ui.BoxMark) {
				t.Error("its marks on screen")
			}
			scrolled := m.scroll
			if v := wheel(20, tea.MouseButtonWheelUp); !strings.Contains(v, "typed 00") || strings.Contains(v, "typed 10") || in.Line() != 0 || m.scroll != scrolled {
				t.Errorf("at its top, on line %d:\n%s", in.Line(), v)
			}
			m.Update(tea.KeyMsg{Type: tea.KeyHome})
			typed(m, "here ")
			wantIn(t, screen(m), "here typed 00")
			if v := wheel(20, tea.MouseButtonWheelDown); !strings.Contains(v, "its end") || in.Line() != 30 {
				t.Errorf("at its end, on line %d:\n%s", in.Line(), v)
			}
		})
	}
}

func TestClickOnBox(t *testing.T) {
	long := strings.Repeat("wrapped words ", 12)
	for name, open := range openBoxes {
		t.Run(name, func(t *testing.T) {
			m := open(t)
			s, in := m.inBox()
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("one two\n日本 three\n\n" + long + "\nits end"), Paste: true})
			click := func(row, cell int) {
				screen(m)
				m.Update(tea.MouseMsg{X: m.boxAt.X + s.Gutter + cell, Y: m.boxAt.From + row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			}
			at := func() string {
				screen(m)
				c := ui.CursorAt.Load()
				if c == nil {
					return "none"
				}
				return fmt.Sprint(c[0]-m.boxAt.From, " ", c[1]-m.boxAt.X-s.Gutter)
			}
			for _, c := range []struct {
				row, cell int
				want      string
			}{{0, 4, "0 4"}, {1, 2, "1 2"}, {1, 3, "1 2"}, {0, 30, "0 7"}, {2, 5, "2 0"}, {4, 8, "4 8"}, {3, 0, "3 0"}, {0, -2, "0 0"}} {
				if click(c.row, c.cell); at() != c.want {
					t.Errorf("click on %d %d: at %s, want %s", c.row, c.cell, at(), c.want)
				}
			}
			click(3, in.Width()-1) // the end of a row going on under it: there still
			if got := at(); !strings.HasPrefix(got, "3 ") {
				t.Errorf("a wrapped row's end: at %s", got)
			}
			click(0, 4)
			typed(m, "and ")
			wantIn(t, screen(m), "one and two")
		})
	}
}

func BenchmarkLongPrompt(b *testing.B) {
	a := &ask{Prompt: ui.Prompt{Input: ui.NewInput("")}}
	a.Input.Focus()
	a.Input.SetWidth(90)
	a.Input.SetValue(strings.Repeat("a line of a long paste, some words in it\n", 1000))
	for b.Loop() {
		a.Fit()
		a.inputLines()
	}
}
