package ui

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

// After each frame the cursor is where it is, hidden if none; never on
// quitting.
func TestCursorOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	o := &CursorOutput{File: f}
	CursorAt.Store(&[2]int{2, 4})
	o.Write([]byte("a"))
	CursorAt.Store(nil)
	o.Write([]byte("b"))
	o.Write([]byte("c"))
	CursorAt.Store(&[2]int{0, 0})
	o.Write([]byte("\x1b[?1049l"))
	f.Close()
	got, _ := os.ReadFile(path)
	if want := "a\x1b[3;5H" + ansi.ShowCursor + "b" + ansi.HideCursor + "c\x1b[?1049l"; string(got) != want {
		t.Fatalf("wrote %q, want %q", got, want)
	}
	CursorAt.Store(nil)
}

// Left as Bubble Tea leaves it: a string written, no frame; the images
// freed.
func TestCursorOutputFrees(t *testing.T) {
	picsOn(t)
	path := filepath.Join(t.TempDir(), "out")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	o := &CursorOutput{File: f}
	sendPic(1, "/tmp/x.png")
	_, _ = o.WriteString("title")
	_, _ = o.WriteString("\x1b[?1049l")
	f.Close()
	if got, _ := os.ReadFile(path); string(got) != "title\x1b_Ga=d,d=I,i=1,q=2\x1b\\\x1b[?1049l" {
		t.Errorf("wrote %q", got)
	}
}

type cursorModel struct{ in textinput.Model }

func (m cursorModel) Init() tea.Cmd { return nil }

func (m cursorModel) View() string {
	return "head\n" + PlaceCursor("> "+TypedIn(m.in.Value(), m.in.Position(), 20)) + "\nfoot"
}

func (m cursorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.in, cmd = m.in.Update(msg)
	return m, cmd
}

// Moved on the terminal at once; Bubble Tea writes no frame the same as its
// last.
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
	p := tea.NewProgram(cursorModel{in}, tea.WithAltScreen(), tea.WithInput(keys), tea.WithOutput(&CursorOutput{File: f}), tea.WithoutSignalHandler())
	ended := make(chan struct{})
	go func() { defer close(ended); _, _ = p.Run() }()
	defer func() { p.Quit(); <-ended; CursorAt.Store(nil) }()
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

// Typed past its room, its end and the cursor's spot stay in sight.
func TestTypedIn(t *testing.T) {
	for _, c := range []struct {
		at   int
		want string
	}{{10, "…ghij|"}, {8, "…gh|ij"}, {6, "…|ghij"}, {2, "…|cde…"}, {0, "|abcd…"}} {
		if got := strings.ReplaceAll(TypedIn("abcdefghij", c.at, 5), CursorMark, "|"); got != c.want {
			t.Errorf("at %d: %q, want %q", c.at, got, c.want)
		}
	}
	if got := TypedIn("api", 1, 5); got != "a"+CursorMark+"pi" {
		t.Errorf("all in sight: %q", got)
	}
}
