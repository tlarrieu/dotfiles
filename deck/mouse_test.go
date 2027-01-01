package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// On the row selected already: full screen, as tab. A right click: out of it
func TestClickAgainFull(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	at := pickKey(t, m, "pr:acme/api#4127")
	m.View()
	rowY := func(at int) int {
		for i, r := range m.shownRows {
			if r == at {
				return i
			}
		}
		t.Fatal("its row not on screen")
		return 0
	}
	y := rowY(at)
	click := func(b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: 10, Y: y, Button: b, Action: tea.MouseActionPress})
		m.View()
	}
	state := func() string {
		if m.full() {
			return "full"
		}
		return "split"
	}
	for i, c := range []struct {
		b    tea.MouseButton
		want string
	}{
		{tea.MouseButtonLeft, "full"}, {tea.MouseButtonRight, "split"}, {tea.MouseButtonRight, "split"},
		{tea.MouseButtonLeft, "full"}, {tea.MouseButtonRight, "split"},
	} {
		click(c.b)
		if got := state(); got != c.want {
			t.Fatalf("%d: %s, want %s", i, got, c.want)
		}
	}
	y = rowY(at + 1)
	click(tea.MouseButtonLeft)
	if got := state(); got != "split" || m.cursor != at+1 {
		t.Fatalf("another row: %s, cursor %d", got, m.cursor)
	}
}
