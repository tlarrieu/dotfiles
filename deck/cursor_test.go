package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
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

// cursorModel: an input alone, as deck's are drawn
type cursorModel struct{ in textinput.Model }

func (m cursorModel) Init() tea.Cmd { return nil }
func (m cursorModel) View() string {
	return "head\n" + placeCursor("> "+typedIn(m.in.Value(), m.in.Position(), 20)) + "\nfoot"
}
func (m cursorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.in, cmd = m.in.Update(msg)
	return m, cmd
}

// The cursor moved, nothing else changed: moved on the terminal at once
// (Bubble Tea writes no frame the same as its last)
func TestCursorMovedAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	in := textinput.New()
	in.Focus()
	in.SetValue("api")
	keys, stdin := io.Pipe()
	defer stdin.Close()
	p := tea.NewProgram(cursorModel{in}, tea.WithAltScreen(), tea.WithInput(keys), tea.WithOutput(&cursorOutput{File: f}), tea.WithoutSignalHandler())
	ended := make(chan struct{})
	go func() { defer close(ended); _, _ = p.Run() }()
	defer func() { p.Quit(); <-ended; cursorAt.Store(nil) }()
	at := func(what string, col int) {
		t.Helper()
		want := fmt.Sprintf(";%dH%s", col, ansi.ShowCursor)
		var out []byte
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if out, _ = os.ReadFile(path); strings.HasSuffix(string(out), want) {
				return
			}
		}
		t.Fatalf("%s: not at column %d: %q", what, col, out)
	}
	at("drawn", 6)
	p.Send(tea.KeyMsg{Type: tea.KeyCtrlA})
	at("ctrl+a", 3)
	p.Send(tea.KeyMsg{Type: tea.KeyCtrlE})
	at("ctrl+e", 6)
	p.Send(tea.KeyMsg{Type: tea.KeyLeft})
	at("←", 5)
}

// Typed past its room: its end in sight, the cursor's spot always
func TestTypedIn(t *testing.T) {
	for _, c := range []struct {
		at   int
		want string
	}{{10, "…ghij|"}, {8, "…gh|ij"}, {6, "…|ghij"}, {2, "…|cde…"}, {0, "|abcd…"}} {
		if got := strings.ReplaceAll(typedIn("abcdefghij", c.at, 5), cursorMark, "|"); got != c.want {
			t.Errorf("at %d: %q, want %q", c.at, got, c.want)
		}
	}
	if got := typedIn("api", 1, 5); got != "a"+cursorMark+"pi" {
		t.Errorf("all in sight: %q", got)
	}
}
