package main

import (
	"deck/theme"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// g? shows the keys in place of the list; ?, esc go back.
func TestHelp(t *testing.T) {
	m, s := demoModel(t)
	press(m, "g", "?")
	if cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}); cmd == nil {
		t.Error("q on the help page: not quitting")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q on the help page: not quitting")
	}
	press(m, "esc")
	for _, back := range []string{"?", "esc"} {
		press(m, "g", "?")
		if !m.help || !strings.Contains(m.View(), "Actions") {
			t.Fatal("no help page")
		}
		press(m, "f")
		press(m, back)
		if m.help {
			t.Fatalf("%s: still on the help page", back)
		}
	}
	if len(s.ran) > 0 {
		t.Fatalf("ran %q from the help page", s.ran)
	}
	for _, width := range []int{30, 80, 170} {
		resize(m, width, 30)
		press(m, "g", "?")
		fitsWidth(t, strings.Split(m.View(), "\n"), width)
		press(m, "g", "?")
	}
}

// The help page's descriptions: dimmed, "agent" in them magenta, not
// dimmed (whole words: agents too, not "agentic")
func TestHelpDescAgent(t *testing.T) {
	colorsOn(t, termenv.TrueColor)
	word := theme.Magenta.Render("agent")
	if got, want := helpDesc("prompt agent"), theme.Dim.Render("prompt ")+word+theme.Dim.Render(""); got != want {
		t.Errorf("prompt agent: %q, want %q", got, want)
	}
	if got := helpDesc("close agent / dismiss failed"); !strings.HasPrefix(got, theme.Dim.Render("close ")+word) {
		t.Errorf("close agent: %q", got)
	}
	if got := helpDesc("agents"); got != theme.Dim.Render("")+theme.Magenta.Render("agents")+theme.Dim.Render("") {
		t.Errorf("agents: %q", got)
	}
	if got := helpDesc("agentic refresh"); got != theme.Dim.Render("agentic refresh") {
		t.Errorf("agentic: %q", got)
	}
	if ansi.Strip(helpDesc("comment (agent's work: note)")) != "comment (agent's work: note)" {
		t.Error("text changed")
	}
}
