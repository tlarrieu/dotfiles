package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// lendModel: a program counting what it's told
type lendModel struct {
	exec func(*exec.Cmd, tea.ExecCallback) tea.Cmd
	told chan string
}

func (m lendModel) Init() tea.Cmd { return nil }
func (m lendModel) View() string  { return "frame" }
func (m lendModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case *exec.Cmd:
		return m, m.exec(msg, func(err error) tea.Msg { return nvimOver{err} })
	case nvimOver:
		if msg.err != nil {
			m.told <- msg.err.Error()
		}
		m.told <- "over"
	case string:
		m.told <- msg
		return m, tea.SetWindowTitle(msg)
	}
	return m, nil
}

// What runs in deck's terminal: deck's loop going on meanwhile, nothing of
// its written there; its own again after, drawn anew
func TestLend(t *testing.T) {
	dir := t.TempDir()
	in, keys, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer keys.Close()
	defer in.Close()
	screen := filepath.Join(dir, "screen")
	f, err := os.Create(screen)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	drawn := func() string { b, _ := os.ReadFile(screen); return string(b) }
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not %s: %q", what, drawn())
			}
		}
	}

	out := &cursorOutput{File: f}
	m := &lendModel{told: make(chan string, 8)}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithInput(in), tea.WithOutput(out), tea.WithoutSignalHandler())
	m.exec = lend(lender(p, out))
	ended := make(chan struct{})
	go func() { defer close(ended); _, _ = p.Run() }()
	defer func() { p.Quit(); <-ended }()
	told := func(want string) {
		t.Helper()
		select {
		case got := <-m.told:
			if got != want {
				t.Fatalf("told %q, want %q", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("not told %q: its loop held up", want)
		}
	}
	until("drawn", func() bool { return strings.Contains(drawn(), "frame") })

	up, quit := filepath.Join(dir, "up"), filepath.Join(dir, "quit")
	p.Send(exec.Command("sh", "-c", `touch "$1"; until [ -e "$2" ]; do sleep 0.01; done`, "sh", up, quit))
	until("run", func() bool { _, err := os.Stat(up); return err == nil })
	before := drawn()
	p.Send("one")
	told("one")
	p.Send("two")
	told("two")
	time.Sleep(100 * time.Millisecond) // (some frames' worth)
	if after := drawn(); after != before {
		t.Errorf("written over it: %q", after[len(before):])
	}
	_ = os.WriteFile(quit, nil, 0o600)
	told("over")
	until("drawn anew", func() bool { return strings.Contains(drawn()[len(before):], "frame") })
}

// Neovim up: the row it covers not seen, its agent not watched (its done
// notified), what's typed not deck's; an agent asked for meanwhile, shown
// once it's over
func TestBehindNvim(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127")
	m.Update(nil)
	r := m.selected()
	if m.looking != r.Key {
		t.Fatalf("looking at %q", m.looking)
	}
	m.nvimUp = true
	m.Update(nil)
	r.Comments++
	m.Update(nil)
	if m.looking != "" || !m.unseen(r) {
		t.Errorf("seen behind neovim: looking at %q", m.looking)
	}
	if press(m, "j"); m.selected() != r {
		t.Error("a key taken behind neovim")
	}
	session := ""
	for _, x := range m.rows {
		if x.Session != "" && x != r {
			session = x.Session
		}
	}
	m.Update(showMsg(session))
	if m.wanted != session || m.selected() != r {
		t.Errorf("asked for: wanted %q, on %s", m.wanted, m.selected().Key)
	}
	m.Update(nvimOver{})
	if m.wanted != "" || m.selected().Session != session {
		t.Errorf("neovim over: wanted %q, on %s", m.wanted, m.selected().Key)
	}
}
