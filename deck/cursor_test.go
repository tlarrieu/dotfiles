package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// cursorLine: the frame's line the cursor is on, and its column (the mark
// gone from the frame)
func cursorLine(t *testing.T, m *model) (string, int) {
	t.Helper()
	frame := m.View()
	if strings.Contains(frame, cursorMark) {
		t.Fatal("the mark stayed in the frame")
	}
	at := cursorAt.Load()
	if at == nil {
		t.Fatal("no cursor")
	}
	return ansi.Strip(strings.Split(frame, "\n")[at[0]]), at[1]
}

// before: what the line shows left of col
func before(line string, col int) string { return ansi.Truncate(line, col, "") }

func TestCursorInFilter(t *testing.T) {
	m, _ := demoModel(t)
	m.View()
	if cursorAt.Load() != nil {
		t.Fatal("a cursor with nothing to type in")
	}
	press(m, "é")
	line, col := cursorLine(t, m)
	if got := before(line, col); !strings.HasSuffix(got, sepRight+gCapLeft+gFilter+" ") { // (in the strip, after the bottom line's blocks)
		t.Fatalf("empty: cursor after %q", got)
	}
	typed(m, "api")
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	line, col = cursorLine(t, m)
	if got := before(line, col); !strings.HasSuffix(got, gFilter+" ap") {
		t.Fatalf("cursor after %q", got)
	}
}

func TestCursorInPrompt(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "api") // its agent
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

// After each frame, the cursor where it is; hidden once there's none, then
// left alone; never on quitting
func TestCursorOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	o := &cursorOutput{File: f}
	cursorAt.Store(&[2]int{2, 4})
	o.Write([]byte("a"))
	cursorAt.Store(nil)
	o.Write([]byte("b"))
	o.Write([]byte("c"))
	cursorAt.Store(&[2]int{0, 0})
	o.Write([]byte("\x1b[?1049l"))
	f.Close()
	got, _ := os.ReadFile(path)
	if want := "a\x1b[3;5H" + ansi.ShowCursor + "b" + ansi.HideCursor + "c\x1b[?1049l"; string(got) != want {
		t.Fatalf("wrote %q, want %q", got, want)
	}
	cursorAt.Store(nil)
}

// Left as Bubble Tea leaves (a string written, no frame): the images freed
func TestCursorOutputFrees(t *testing.T) {
	picsOn(t)
	path := filepath.Join(t.TempDir(), "out")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	o := &cursorOutput{File: f}
	sendPic(1, "/tmp/x.png")
	_, _ = o.WriteString("title")
	_, _ = o.WriteString("\x1b[?1049l")
	f.Close()
	if got, _ := os.ReadFile(path); string(got) != "title\x1b_Ga=d,d=I,i=1,q=2\x1b\\\x1b[?1049l" {
		t.Errorf("wrote %q", got)
	}
}
