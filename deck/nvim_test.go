package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// checkedOut: the selected row checked out in a directory of its own, a.rb
// in it
func checkedOut(t *testing.T, m *model) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.rb"), []byte("one\ndeux\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.selected().Dir, m.selected().Session = dir, ""
	return dir
}

// t in line mode: neovim on the cursor's line, a removed one's nearest
// new line (down), its old line along (for a file the work deleted, see
// nvimOpen.pick)
func TestNvimLine(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	drawn(m, "c", "j") // (two, removed)
	press(m, "t")
	if got, want := s.lastOf("nvim_at"), "nvim_at --file a.rb --line 2 --old-line 2 "+dir; got != want {
		t.Errorf("ran %q, want %q", got, want)
	}
	if !m.lineOn() {
		t.Error("line mode left")
	}
}

// A pull request checked out nowhere: its own worktree (nvim_at --pr), at
// the head its diff is of
func TestNvimPR(t *testing.T) {
	m, s := linesModel(t, 150)
	m.selected().Dir, m.selected().Session = "", ""
	drawn(m, "c", "j")
	press(m, "t")
	if got, want := s.lastOf("nvim_at"), "nvim_at --pr acme/api#4127 --head abc123 --file a.rb --line 2 --old-line 2"; got != want {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// The file picked: in the checkout, as asked; gone from it, its old path
// at its old line, at the base
func TestNvimPick(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.rb"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o := nvimOpen{dir: dir}
	o.pick("a.rb", 3, "", 2)
	if o.file != "a.rb" || o.line != 3 || o.rev != "" {
		t.Errorf("there: %+v", o)
	}
	o = nvimOpen{dir: dir}
	o.pick("b.rb", 3, "old/b.rb", 7)
	if o.file != "old/b.rb" || o.line != 7 || o.rev != "HEAD" { // (no git there: HEAD)
		t.Errorf("gone: %+v", o)
	}
}

// t on the Code tab, full screen: the file shown, at its first line in
// sight; beside the list, the file atop
func TestNvimCodeTab(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	press(m, "t")
	if got := s.lastOf("nvim_at"); !strings.HasPrefix(got, "nvim_at --file a.rb --line ") || !strings.HasSuffix(got, " "+dir) {
		t.Errorf("full screen: ran %q", got)
	}
	press(m, "tab")
	_ = m.View()
	press(m, "t")
	if got := s.lastOf("nvim_at"); !strings.HasPrefix(got, "nvim_at --file a.rb --line ") {
		t.Errorf("beside the list: ran %q", got)
	}
}

// t elsewhere: neovim alone, where the agent is; nothing checked
// out: why told, nothing run
func TestNvimRow(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "agent:1")
	r := m.selected()
	r.Dir = t.TempDir()
	showTab(m, tabAgent)
	press(m, "t")
	if got := s.lastOf("nvim_at"); got != "nvim_at "+r.Dir {
		t.Errorf("an agent's: ran %q", got)
	}
	r.Dir, r.Session = filepath.Join(r.Dir, "gone"), ""
	ran := len(s.called)
	press(m, "t")
	if len(s.called) != ran || !strings.Contains(m.note, "hecked out") {
		t.Errorf("nothing checked out: ran %q, told %q", s.called[ran:], m.note)
	}
	press(m, "T")
	if len(s.called) != ran || !strings.HasPrefix(m.note, "No agent there") {
		t.Errorf("T without an agent: ran %q, told %q", s.called[ran:], m.note)
	}
}

// What neovim's told to open: the file, at its line (escaped as Ex has
// it), its old revision through fugitive
func TestNvimOpen(t *testing.T) {
	for _, c := range []struct {
		open nvimOpen
		want string
	}{
		{nvimOpen{dir: "/w"}, ""},
		{nvimOpen{dir: "/w", file: "a b.rb"}, `drop /w/a\ b.rb`},
		{nvimOpen{dir: "/w", file: "a.rb", line: 12}, "drop +12 /w/a.rb"},
		{nvimOpen{dir: "/w", file: "%x#.rb", rev: "abc", line: 3}, `Gedit abc:\%x\#.rb|3`},
	} {
		if got := strings.Join(c.open.excmds(), "|"); got != c.want {
			t.Errorf("%+v: %q, want %q", c.open, got, c.want)
		}
	}
	line := nvimOpen{dir: "/w", file: "a.rb", line: 2}.command()
	if got := strings.Join(line, " "); got != "fish -c nvim $argv -- -c drop +2 /w/a.rb" {
		t.Errorf("command: %q", got)
	}
	t.Setenv("DECK_BIN", "/opt/it's/deck")
	line = nvimOpen{dir: "/w", file: "a.rb"}.held("acme/api#4127")
	if got := strings.Join(line, " "); got != `fish -c '/opt/it\'s/deck' agent hold $argv -- /w acme/api#4127 -- -c drop /w/a.rb` {
		t.Errorf("held: %q", got)
	}
}

// The neovim to reuse: open in dir (not a sibling sharing its prefix), its
// OS window's active tab first
func TestNvimIn(t *testing.T) {
	var ls []kittyOS
	add := func(window int64, active bool, id, pid int, cwd, at, cmd string) {
		o := kittyOS{Window: window}
		o.Tabs = append(o.Tabs, struct {
			Active  bool `json:"is_active"`
			Windows []struct {
				ID      int    `json:"id"`
				Cwd     string `json:"cwd"`
				Running []struct {
					Pid     int      `json:"pid"`
					Cwd     string   `json:"cwd"`
					Cmdline []string `json:"cmdline"`
				} `json:"foreground_processes"`
			} `json:"windows"`
		}{Active: active})
		w := &o.Tabs[0]
		w.Windows = append(w.Windows, struct {
			ID      int    `json:"id"`
			Cwd     string `json:"cwd"`
			Running []struct {
				Pid     int      `json:"pid"`
				Cwd     string   `json:"cwd"`
				Cmdline []string `json:"cmdline"`
			} `json:"foreground_processes"`
		}{ID: id, Cwd: cwd})
		w.Windows[0].Running = append(w.Windows[0].Running, struct {
			Pid     int      `json:"pid"`
			Cwd     string   `json:"cwd"`
			Cmdline []string `json:"cmdline"`
		}{pid, at, []string{cmd}})
		ls = append(ls, o)
	}
	add(1, false, 10, 100, "/w-2", "/w-2", "/usr/bin/nvim") // (a sibling)
	add(1, false, 11, 101, "/w/app", "/w/app", "fish")      // (no neovim)
	add(2, false, 12, 102, "/w/app", "/w/app", "nvim")
	add(3, true, 13, 103, "/w", "/w", "nvim")
	add(4, false, 14, 104, "/home", "/v", "nvim") // (deck's own terminal)
	if w, ok := nvimIn(ls, "/w"); !ok || w.id != 13 || w.pid != 103 || w.window != 3 {
		t.Errorf("anywhere: %+v %v", w, ok)
	}
	if w, ok := nvimIn(ls, "/v"); !ok || w.id != 14 {
		t.Errorf("in deck's terminal: %+v %v", w, ok)
	}
	if w, ok := nvimIn(ls, "/x"); ok {
		t.Errorf("none there: %+v", w)
	}
}

// The neovim told to run: in deck's terminal, where it says, deck back once
// it quits; one brought up elsewhere: nothing run; none: why told; a
// dialog opened meanwhile: not over it
func TestNvimHere(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	var ran []string
	m.exec = func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		ran = append(ran, c.Dir+": "+strings.Join(c.Args, " "))
		if !m.nvimUp {
			t.Error("not told neovim has the terminal")
		}
		return func() tea.Msg { return done(nil) }
	}
	press(m, "t")
	if len(ran) != 0 {
		t.Errorf("one brought up: ran %q", ran)
	}
	s.replies["nvim_at"] = `{"Dir":"` + dir + `","Line":["fish","-c","nvim $argv","--"]}`
	press(m, "t")
	if want := dir + ": fish -c nvim $argv --"; len(ran) != 1 || ran[0] != want || m.nvimUp {
		t.Errorf("ran %q, want %q; still up: %v", ran, want, m.nvimUp)
	}
	m.confirm = &confirm{title: "sure"}
	m.Update(m.neovim("nvim_at", dir)())
	if len(ran) != 1 {
		t.Error("run over a dialog")
	}
	m.confirm = nil
	s.replies["nvim_at"] = "!no such directory"
	press(m, "t")
	if len(ran) != 1 || !strings.Contains(m.note, "No neovim: no such directory") {
		t.Errorf("failed: ran %q, told %q", ran, m.note)
	}
}
