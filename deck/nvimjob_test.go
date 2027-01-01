package main

import (
	"bytes"
	"deck/glyphs"
	"deck/ui"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
)

// jobsModel: neovim's jobs stubbed: those run, each suspended at once, or
// over (over)
func jobsModel(t *testing.T) (m *model, s *stubs, ran *[]*nvimJob, over *bool) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	m, s = demoModel(t)
	ran, over = new([]*nvimJob), new(bool)
	m.job = func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
		*ran = append(*ran, j)
		return func() tea.Msg { return done(!*over, nil) }
	}
	return m, s, ran, over
}

// ready: neovim told to run in dir, on what open opens
func ready(m *model, dir string, open ...string) {
	_, cmd := m.Update(nvimReady{running: running{Dir: dir, Line: []string{"fish", "-c", "nvim $argv", "--"}, Open: open}})
	drain(m, cmd)
}

// t gets the same one back, on the file asked; once it's over, a new one
func TestNvimSuspended(t *testing.T) {
	m, _, ran, over := jobsModel(t)
	ready(m, "/w/one", "drop a.rb")
	if m.nvimUp || len(m.nvims) != 1 || !strings.Contains(m.note, "suspended in one") {
		t.Fatalf("up %v, %d kept, told %q", m.nvimUp, len(m.nvims), m.note)
	}
	first := (*ran)[0]
	if args := first.cmd.Args; args[len(args)-2] != "--listen" || args[len(args)-1] != first.sock {
		t.Errorf("not listening: %q", args)
	}
	ready(m, "/w/two")
	if len(m.nvims) != 2 || (*ran)[1] == first {
		t.Fatalf("elsewhere: %d kept", len(m.nvims))
	}
	opened := ""
	run := m.job
	m.job = func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
		opened = strings.Join(j.open, "|")
		return run(j, done)
	}
	ready(m, "/w/one", "drop +3 b.rb")
	if (*ran)[2] != first || opened != "drop +3 b.rb" || len(m.nvims) != 2 {
		t.Errorf("back: the same %v, on %q, %d kept", (*ran)[2] == first, opened, len(m.nvims))
	}
	press(m, "ctrl+z") // a box discarded brought back alone
	if len(*ran) != 3 {
		t.Error("ctrl+z in deck: neovim run")
	}
	*over = true
	ready(m, "/w/one")
	if opened != "" {
		t.Errorf("back on no file: on %q", opened)
	}
	if len(m.nvims) != 1 || m.nvims[0].dir != "/w/two" {
		t.Errorf("over: %d kept", len(m.nvims))
	}
	ready(m, "/w/one")
	if (*ran)[4] == first {
		t.Error("over, run again")
	}
}

// One a row: ctrl+s in the one suspended there shows fugitive's status over
// what it has
func TestNvimSuspendedGit(t *testing.T) {
	m, s, ran, _ := jobsModel(t)
	var opened []string
	run := m.job
	m.job = func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
		opened = j.open
		return run(j, done)
	}
	sh := m.sh
	m.sh = func(fn string, args ...string) (string, error) {
		if fn != "nvim_at" {
			return sh(fn, args...)
		}
		_, _ = sh(fn, args...)
		r, err := nvimAt(args)
		out, _ := json.Marshal(r)
		return string(out), err
	}
	pickKey(t, m, "agent:1")
	m.selected().Dir = t.TempDir()
	for _, keys := range [][2]string{{"t", "ctrl+s"}, {"ctrl+s", "t"}} {
		*ran, m.nvims = nil, nil
		press(m, keys[0])
		press(m, keys[1])
		if len(*ran) != 2 || (*ran)[0] != (*ran)[1] || len(m.nvims) != 1 {
			t.Errorf("%s then %s: %d run, %d kept", keys[0], keys[1], len(*ran), len(m.nvims))
		}
		if git := len(opened) > 0 && opened[0] == "below Git"; git != (keys[1] == "ctrl+s") {
			t.Errorf("%s then %s: on %q", keys[0], keys[1], opened)
		}
	}
	*ran, m.nvims = nil, nil
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir, m.selected().Session = "", ""
	own := t.TempDir()
	_, cmd := m.Update(nvimReady{running: running{Dir: own, Line: []string{"fish"}, PR: "acme/api#4127"}})
	drain(m, cmd)
	press(m, "ctrl+s")
	press(m, "t")
	if len(*ran) != 3 || (*ran)[2] != (*ran)[0] || (*ran)[1] != (*ran)[0] || !strings.HasSuffix(s.lastOf("nvim_at"), " "+own) {
		t.Errorf("the pull request's own: %d run, last %q", len(*ran), s.lastOf("nvim_at"))
	}
}

// q, with neovims suspended, is told first.
func TestNvimSuspendedQuit(t *testing.T) {
	m, _, _, _ := jobsModel(t)
	ready(m, "/w/one")
	quits := func() bool {
		cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	if quits() || !strings.Contains(m.note, "suspended in one") {
		t.Errorf("q: quit, or told %q", m.note)
	}
	if !quits() {
		t.Error("q again: not quit")
	}
	m.quitBy = time.Now().Add(-time.Second)
	if quits() {
		t.Error("q long after: quit untold")
	}
}

// In the list, on the rows t goes back to one from: its checkout's, the pull
// request its worktree was taken for
func TestNvimSuspendedRows(t *testing.T) {
	m, _, _, over := jobsModel(t)
	marked := func() (out []string) {
		for i, r := range m.visible {
			line := strings.Split(ansi.Strip(m.row(r, m.measure(), 120, i == m.cursor)), "\n")[0]
			if strings.Contains(line, glyphs.Nvim) {
				out = append(out, r.Key)
			}
		}
		return out
	}
	pickKey(t, m, "agent:1")
	dir := t.TempDir()
	m.selected().Dir = dir
	if got := marked(); len(got) != 0 {
		t.Fatalf("none suspended: on %q", got)
	}
	ready(m, dir)
	if got := marked(); !slices.Equal(got, []string{"agent:1"}) {
		t.Errorf("its checkout's: on %q", got)
	}
	*over = true
	ready(m, dir)
	if got := marked(); len(got) != 0 {
		t.Errorf("over: on %q", got)
	}
	*over = false
	m.nvims = nil
	pickKey(t, m, "pr:acme/api#4127")
	m.selected().Dir, m.selected().Session = "", ""
	_, cmd := m.Update(nvimReady{running: running{Dir: t.TempDir(), Line: []string{"fish"}, PR: "acme/api#4127"}})
	drain(m, cmd)
	// the checkout under it too: not on this machine, t there the pull
	// request's
	if got := marked(); !slices.Equal(got, []string{"pr:acme/api#4127", "place:1"}) {
		t.Errorf("the pull request's own: on %q", got)
	}
}

func TestVimExecute(t *testing.T) {
	if got, want := vimExecute([]string{"a", "drop it's"}), "execute(['a','drop it''s'])"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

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
		out, _ := json.Marshal(running{Dir: d.dir, Line: []string{"sh", "-c", `nvim "$@"`, "sh", "--clean", "-c", open}, Open: []string{open}})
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
	m.job = jobRunner(lender(p, out))
	_, _ = p.Run()
}

// q is told of what's in memory alone, and of what's being sent
func TestQuitUnsaved(t *testing.T) {
	m, _ := demoModel(t)
	if lost := m.unsaved(); len(lost) != 0 {
		t.Fatalf("nothing to lose: %q", lost)
	}
	m.keepUnsent(talkBox{row: "a", key: "new"}, "Half a comment")
	m.leave("a", leftText{text: "Not yet"})
	m.workNotes = map[string][]*workNote{"w": {{text: "Rename"}, {text: "Told", sent: true}}}
	m.hold("a")
	if cmd := m.quit(); cmd != nil || m.note != "Quitting may lose: 2 unsent drafts, 1 unsent note, 1 change under way · q again: quit" {
		t.Errorf("told %q", m.note)
	}
	if m.quit() == nil {
		t.Error("q again: not quit")
	}
}
