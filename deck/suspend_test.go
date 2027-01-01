package main

import (
	"bytes"
	"deck/editor"
	"deck/ui"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"
)

// In a terminal of its own. Run as that terminal's process (DECK_JOB_DIR),
// this test plays deck
func TestNvimJobTerminal(t *testing.T) {
	if dir := os.Getenv("DECK_JOB_DIR"); dir != "" {
		playDeck(dir)
		return
	}
	if testing.Short() {
		t.Skip("drives neovim for a few seconds")
	}
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("no neovim")
	}
	dir := t.TempDir()
	// nothing alike: neovim draws what differs alone
	for f, text := range map[string]string{"a": "First", "b": "SECOND"} {
		putFile(t, filepath.Join(dir, f), text+"\n")
	}
	// not blocking: closed for good while it's read.
	raw, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Skip("no terminal: ", err)
	}
	master := os.NewFile(uintptr(raw), "ptmx")
	defer master.Close()
	n, err := unix.IoctlGetInt(raw, unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(raw, unix.TIOCSPTLCK, 0)
	}
	if err == nil {
		err = unix.IoctlSetWinsize(raw, unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 160})
	}
	if err != nil {
		t.Fatal(err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// under a shell, as kitty runs it.
	c := exec.Command("sh", "-c", `"$0" -test.run '^TestNvimJobTerminal$'; exit`, os.Args[0])
	c.Env = append(os.Environ(), "DECK_JOB_DIR="+dir, "XDG_RUNTIME_DIR="+dir, "TERM=xterm-256color")
	c.Stdin, c.Stdout, c.Stderr = slave, slave, slave
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	slave.Close()
	defer func() { _ = c.Process.Kill(); _ = c.Wait() }()

	read := make(chan []byte, 64)
	go func() {
		defer close(read)
		for {
			b := make([]byte, 65536)
			n, err := master.Read(b)
			if err != nil {
				return
			}
			read <- b[:n]
		}
	}()
	// until: what's drawn has it. The terminal's attributes are answered
	// when asked; neovim suspends once they are.
	var seen []byte
	until := func(what, want string) {
		t.Helper()
		end := time.After(15 * time.Second)
		for !bytes.Contains(seen, []byte(want)) {
			select {
			case b, ok := <-read:
				if !ok {
					t.Fatalf("%s: over, no %q: %q", what, want, seen)
				}
				if bytes.Contains(b, []byte("\x1b[c")) {
					_, _ = master.WriteString("\x1b[?62;4c")
				}
				seen = append(seen, b...)
			case <-end:
				t.Fatalf("%s: no %q: %q", what, want, seen)
			}
		}
		seen = nil
	}
	until("deck", "up:0 kept:0")
	_, _ = master.WriteString("a")
	until("neovim", "First")
	_, _ = master.WriteString("\x1a")
	until("suspended", "up:0 kept:1")
	_, _ = master.WriteString("b")
	until("back in it", "SECOND")
	_, _ = master.WriteString("\x1a")
	until("again", "up:0 kept:1")
	_, _ = master.WriteString("a")
	until("back in it again", "First")
	_, _ = master.WriteString(":qa!\r")
	until("over", "up:0 kept:0")

	_, _ = master.WriteString("a")
	until("neovim", "First")
	b, _ := os.ReadFile(filepath.Join(dir, "deck"))
	pid, err := strconv.Atoi(string(b))
	if err != nil {
		t.Fatal(err)
	}
	master.Close()
	for end := time.Now().Add(10 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the window closed: deck still there")
		}
	}
}

// jobDeck: deck's part in it: a and b, neovim on that file, as t would.
type jobDeck struct {
	*model
	dir string
}

func (d jobDeck) View() string {
	return fmt.Sprintf("up:%d kept:%d", map[bool]int{true: 1}[d.nvimUp], len(d.nvims))
}

func (d jobDeck) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && !d.nvimUp && (k.String() == "a" || k.String() == "b") {
		open := "edit " + k.String()
		out, _ := json.Marshal(editor.Run{Dir: d.dir, Line: []string{"sh", "-c", `nvim "$@"`, "sh", "--clean", "-c", open}, Open: []string{open}})
		d.sh = func(string, ...string) (string, error) { return string(out), nil }
		return d, d.neovim("nvim_at")
	}
	_, cmd := d.model.Update(msg)
	return d, cmd
}

func playDeck(dir string) {
	_ = os.WriteFile(filepath.Join(dir, "deck"), []byte(strconv.Itoa(os.Getpid())), 0o600)
	m := newDemo("")
	out := &ui.CursorOutput{File: os.Stdout}
	p := tea.NewProgram(jobDeck{m, dir}, tea.WithAltScreen(), tea.WithOutput(out))
	m.job = nvimRunner(lender(p, out))
	_, _ = p.Run()
}
