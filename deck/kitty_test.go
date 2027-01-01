package main

import (
	"deck/ui"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The frame drawn: its images' marks dropped, where they were noted; a
// click there opens the image, elsewhere not
func TestClickPic(t *testing.T) {
	frame := "top\n  " + ui.PicMark("https://x.y/a.png", 3) + "\x1b[38;5;1mabc\x1b[39m  rest"
	out, spots := ui.NotePics(frame)
	if out != "top\n  \x1b[38;5;1mabc\x1b[39m  rest" || len(spots) != 1 || spots[0] != (ui.PicSpot{Y: 1, X: 2, End: 5, Url: "https://x.y/a.png"}) {
		t.Fatalf("%q, %+v", out, spots)
	}
	m, _ := demoModel(t)
	opened := opens(m)
	m.focus = func(string) bool { return false }
	m.picSpots = spots
	click := func(x, y int) tea.Cmd {
		return m.clickPic(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	if cmd := click(5, 1); cmd != nil {
		t.Error("past it: opened")
	}
	cmd := click(3, 1)
	if cmd == nil {
		t.Fatal("on it: not opened")
	}
	cmd()
	if len(*opened) != 1 || (*opened)[0] != "browser-kiosk https://x.y/a.png" {
		t.Errorf("opened %q", *opened)
	}
}

// A link in the details, drawn: a plain click on it opens it
func TestClickLink(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
	opened := opens(m)
	m.focus = func(string) bool { return false }
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabActivity)
	m.View()
	const url = "https://en.wikipedia.org/wiki/ISO_4217"
	for _, s := range m.picSpots {
		if s.Url == url {
			cmd := m.clickPic(tea.MouseMsg{X: s.X, Y: s.Y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			if cmd == nil {
				t.Fatal("not opened")
			}
			cmd()
			if len(*opened) != 1 || (*opened)[0] != "browser-kiosk "+url {
				t.Errorf("opened %q", *opened)
			}
			return
		}
	}
	t.Errorf("no link noted: %+v", m.picSpots)
}

// opens: what m opens, recorded in place of running it
func opens(m *model) *[]string {
	opened := new([]string)
	m.act = func(_ []string, name string, args ...string) (<-chan error, error) {
		*opened = append(*opened, name+" "+strings.Join(args, " "))
		return nil, nil
	}
	return opened
}
