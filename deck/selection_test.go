package main

import (
	"deck/turns"
	"deck/ui"
	"math"
	"strings"
	"testing"
	"time"

	"deck/transcript"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

const longLine = "go test ./track -run TestSomethingWithAVeryLongName -count=1 | tail -20"

const copiedMd = "The **parser** trips on a `null` there, so each of the later stages fails in turn.\n\n" +
	"- one item long enough to be wrapped over more than a line of it\n  - under it\n- [x] done\n1. first\n\n" +
	"> quoted, it too long enough to be wrapped over more than a line\n\n" +
	"```sh\n" + longLine + "\n\n  indented\n```\n\n" +
	"| a | b |\n|---|---|\n| one | two and a cell far too long for the width it is given here |\n\n" +
	"See https://example.com/a/path/that/is/really/long/enough/to/be/broken/over/lines.html."

const copiedPlain = "The parser trips on a null there, so each of the later stages fails in turn.\n\n" +
	"- one item long enough to be wrapped over more than a line of it\n  - under it\n- [x] done\n1. first\n\n" +
	"quoted, it too long enough to be wrapped over more than a line\n\n" +
	longLine + "\n\n  indented\n\n" +
	"a   │ b\n---\none │ two and a cell far too long for the width it is given here\n\n" +
	"See https://example.com/a/path/that/is/really/long/enough/to/be/broken/over/lines.html."

// A turn copied: as said, whatever the width it's drawn in
func TestCopiedText(t *testing.T) {
	entries := []transcript.Entry{{Kind: transcript.Prompt, Text: "Why does it fail, and since when does it? Look\n  at the logs\tfirst"},
		{Kind: transcript.Text, Text: copiedMd}}
	for _, colors := range []bool{false, true} {
		if colors {
			colorsOn(t, termenv.TrueColor)
		}
		for _, width := range []int{34, 50, 90} {
			_, _, card := turns.Draw(entries, width, turns.View{})
			for i, l := range card {
				if ui.Width(l) != width {
					t.Errorf("%d wide: line %d: %d: %q", width, i, ui.Width(l), ansi.Strip(l))
				}
			}
			p := ui.SelectPane{Lines: card}
			got := p.Text(ui.Spot{Line: 1, Col: 0}, ui.Spot{Line: len(card) - 2, Col: math.MaxInt32})
			got = strings.Replace(got, ruleOf(got), "---", 1)
			if want := "Why does it fail, and since when does it? Look\n  at the logs    first\n\n" + copiedPlain; got != want {
				t.Errorf("%d wide:\n%s\nwant:\n%s", width, got, want)
			}
			if left := strings.Join(ui.Uncopied(card), ""); strings.Contains(left, ui.CopyMark) {
				t.Errorf("marks left: %q", left)
			}
		}
	}
}

// ruleOf: a table's, under its header: as wide as its columns
func ruleOf(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "─┼─") {
			return l
		}
	}
	return "\x00"
}

// selecting: a demo's agent, having said these, its tab full screen
func selecting(t *testing.T, height int, entries ...transcript.Entry) (m *model, clip *[]string) {
	t.Helper()
	m, _ = demoModel(t)
	clip = &[]string{}
	m.clip = func(text string) error { *clip = append(*clip, text); return nil }
	for i, r := range m.visible {
		if r.Session != "" && r.Agent != "running" {
			m.move(i)
			break
		}
	}
	r := m.selected()
	m.logs[r.Session] = &agentLog{entries: entries, static: true, whole: true}
	m.detailFull = true
	m.setTab(tabAgent)
	resize(m, 60, height)
	m.View()
	return m, clip
}

func textAt(t *testing.T, m *model, text string) (x, y int) {
	t.Helper()
	for y, l := range strings.Split(screen(m), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return ui.Width(l[:i]), y
		}
	}
	t.Fatalf("no %q on:\n%s", text, screen(m))
	return 0, 0
}

func pointer(m *model, action tea.MouseAction, x, y int) {
	_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: action})
	if action == tea.MouseActionRelease && cmd != nil {
		if msg := cmd(); msg != nil {
			m.Update(msg)
		}
	}
	m.View()
}

func dragOver(m *model, x, y, toX, toY int) {
	m.clicked.At = time.Time{} // not a double click
	pointer(m, tea.MouseActionPress, x, y)
	pointer(m, tea.MouseActionMotion, toX, toY)
	pointer(m, tea.MouseActionRelease, toX, toY)
}

func said2(prompt, text string) []transcript.Entry {
	return []transcript.Entry{{Kind: transcript.Prompt, Text: prompt}, {Kind: transcript.Text, Text: text}}
}

func TestSelect(t *testing.T) {
	m, clip := selecting(t, 45, append(said2("First one", "Alpha beta gamma"),
		said2("Second one", "Before it all\n\n```sh\n"+longLine+"\nmake it so\n```\n\nafter it all")...)...)
	last := func() string {
		if len(*clip) == 0 {
			return ""
		}
		return (*clip)[len(*clip)-1]
	}
	x, y := textAt(t, m, "beta")
	dragOver(m, x, y, x+3, y)
	if last() != "beta" || m.note != "Copied 4 characters" {
		t.Errorf("a word dragged over: %q, %q", last(), m.note)
	}
	if m.picking == nil {
		t.Error("let go: not lit still")
	}
	dragOver(m, x+3, y, x, y)
	if last() != "beta" {
		t.Errorf("backwards: %q", last())
	}
	dragOver(m, x, y, x+3, m.height-3) // on into the next turns
	if last() != "beta gamma" {
		t.Errorf("out of its card: %q", last())
	}
	dragOver(m, x+3, y, 0, 0)
	if last() != "First one\n\nAlpha beta" {
		t.Errorf("up, to its card's top: %q", last())
	}
	cx, cy := textAt(t, m, "make it so")
	dragOver(m, cx+4, cy, 0, 0)
	if last() != longLine+"\nmake" && last() != longLine+"\nmake " && last() != longLine+"\nmake i" {
		t.Errorf("code: out of its block, or cut: %q", last())
	}
	bx, by := textAt(t, m, "Before")
	ax, ay := textAt(t, m, "after")
	dragOver(m, bx, by, ax+4, ay)
	if last() != "Before it all\n\n"+longLine+"\nmake it so\n\nafter" {
		t.Errorf("over code: %q", last())
	}

	n := len(*clip)
	pointer(m, tea.MouseActionPress, x, y)
	pointer(m, tea.MouseActionRelease, x, y)
	if len(*clip) != n || m.picking != nil {
		t.Errorf("a click: copied, or lit: %q", (*clip)[n:])
	}
	m.clicked.At = time.Time{}
	for i, want := range []string{"", "beta", "Alpha beta gamma"} {
		pointer(m, tea.MouseActionPress, x+1, y)
		pointer(m, tea.MouseActionRelease, x+1, y)
		if want != "" && last() != want {
			t.Errorf("clicked %d times: %q, want %q", i+1, last(), want)
		}
	}
	press(m, "g")
	if m.picking != nil {
		t.Error("a key: still lit")
	}
	if strings.Contains(m.View(), ui.CopyMark) {
		t.Error("marks shown")
	}
}

// A URL broken over lines: whole, its sentence's end left out
func TestSelectURL(t *testing.T) {
	const url = "https://example.com/a/path/that/is/really/long/enough/to/be/broken/over/lines.html"
	m, _ := selecting(t, 30, said2("Where?", "See "+url+".")...)
	x, y := textAt(t, m, "really")
	from, to, ok := m.agentPane.WordAt(mustSpot(t, m, x, y))
	if got := m.agentPane.Text((&ui.Selection{From: from, To: to}).Ends()); !ok || got != url {
		t.Errorf("%q", got)
	}
}

func mustSpot(t *testing.T, m *model, x, y int) ui.Spot {
	t.Helper()
	s, ok := m.agentPane.SpotAt(x-m.detailLeft(), y)
	if !ok {
		t.Fatalf("no line at %d, %d", x, y)
	}
	return s
}

// A turn taller than the window: scrolled as the mouse is held past its edge,
// no further than its card; its prompt, pinned, copied as any line
func TestSelectScrolls(t *testing.T) {
	var all []string
	for i := range 60 {
		all = append(all, "line "+itoa(i))
	}
	m, clip := selecting(t, 24, append(said2("Before", "Nothing"), said2("Count", strings.Join(all, "\n"))...)...)
	x, y := textAt(t, m, "line 59")
	m.clicked.At = time.Time{}
	pointer(m, tea.MouseActionPress, x+6, y)
	pointer(m, tea.MouseActionMotion, 1, 0)
	if m.picking.Edge != -1 || !m.picking.Ticking {
		t.Fatalf("held over the top: edge %d", m.picking.Edge)
	}
	n := 0
	for ; m.picking.Ticking && n < 300; n++ {
		m.Update(ui.EdgeMsg{})
		m.View()
	}
	pointer(m, tea.MouseActionRelease, 1, 0)
	if got, want := (*clip)[0], "Count\n\n"+strings.Join(all, "\n"); got != want {
		t.Errorf("all of it, in %d ticks: %d lines: %.60q", n, strings.Count(got, "\n")+1, got)
	}
	if n >= 300 {
		t.Error("scrolled on, past its card")
	}

	m.scroll = 5
	m.View()
	x, y = textAt(t, m, "Count")
	dragOver(m, x, y, x+4, y)
	if got := (*clip)[1]; got != "Count" {
		t.Errorf("its pinned prompt: %q", got)
	}
}

// More said while selecting: what's selected stays under the mouse, back at
// the end once let go
func TestSelectHeld(t *testing.T) {
	m, clip := selecting(t, 20, said2("Go", strings.Repeat("a word\n", 30)+"the end")...)
	session := m.selected().Session
	x, y := textAt(t, m, "the end")
	m.clicked.At = time.Time{}
	pointer(m, tea.MouseActionPress, x, y)
	pointer(m, tea.MouseActionMotion, x+2, y)
	log := m.logs[session]
	log.entries = append(log.entries, said2("", "more\n\nand more")[1])
	log.width = 0
	m.View()
	if _, now := textAt(t, m, "the end"); now != y {
		t.Errorf("moved from row %d to %d", y, now)
	}
	pointer(m, tea.MouseActionRelease, x+2, y)
	if len(*clip) != 1 || (*clip)[0] != "the" || m.scroll != 0 {
		t.Errorf("%q, scroll %d", *clip, m.scroll)
	}
}

// A tool's line cut: whole, its name with it when it's in the selection
func TestCopiedTools(t *testing.T) {
	const command = "grep -rn something_long_enough app/models/declarations | sort | uniq"
	entries := append(said2("Go", "First"), transcript.Entry{Kind: transcript.Tool, Name: "Bash", Text: command, Input: `{"command": "` + command + `"}`},
		transcript.Entry{Kind: transcript.Result, Text: "a result far too long for the width it is given, by far"})
	for _, open := range []bool{false, true} {
		_, _, card := turns.Draw(entries, 50, turns.View{Open: open})
		p := ui.SelectPane{Lines: card}
		for i, l := range card {
			switch c := ui.CopiedOf(l); {
			case strings.Contains(l, "grep"):
				if got := p.Text(ui.Spot{Line: i, Col: 0}, ui.Spot{Line: i, Col: 50}); got != "Bash "+command {
					t.Errorf("open %v, all: %q", open, got)
				}
				if got := p.Text(ui.Spot{Line: i, Col: c.At + 5}, ui.Spot{Line: i, Col: 50}); got != command[5:] {
					t.Errorf("open %v, from its middle: %q", open, got)
				}
				if got := p.Text(ui.Spot{Line: i, Col: 0}, ui.Spot{Line: i, Col: c.At + 4}); got != "Bash grep" {
					t.Errorf("open %v, its start: %q", open, got)
				}
			case strings.Contains(l, "a result"):
				if got := p.Text(ui.Spot{Line: i, Col: 0}, ui.Spot{Line: i, Col: 50}); got != entries[3].Text {
					t.Errorf("open %v, its result: %q", open, got)
				}
			}
		}
	}
}
