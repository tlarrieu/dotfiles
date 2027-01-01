package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
	"deck/glyphs"
)

// checkedOut: the selected row, in a directory of its own, a.rb in it
func checkedOut(t *testing.T, m *model) string {
	t.Helper()
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "a.rb"), "one\ndeux\nthree\n")
	m.selected().Dir, m.selected().Session = dir, ""
	return dir
}

// t in line mode opens neovim on the cursor's line; a removed line goes to
// the nearest new line below, its old line along.
func TestNvimLine(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	drawn(m, "c", "j")
	press(m, "t")
	if got, want := s.lastOf("nvim_at"), "nvim_at --file a.rb --line 2 --old-line 2 "+dir; got != want {
		t.Errorf("ran %q, want %q", got, want)
	}
	if !m.lineOn() {
		t.Error("line mode left")
	}
}

// A pull request checked out nowhere gets its own worktree (nvim_at --pr),
// at the head its diff is of.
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
	if o.file != "old/b.rb" || o.line != 7 || o.rev != "HEAD" { // no git there: HEAD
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

// ctrl+s: fugitive in the row's checkout, a pull request's its agent's, line
// mode on or not; nothing checked out: told, no worktree made for it
func TestNvimGit(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	want := "nvim_at --git " + dir
	if press(m, "ctrl+s"); s.lastOf("nvim_at") != want {
		t.Errorf("ran %q, want %q", s.lastOf("nvim_at"), want)
	}
	drawn(m, "c", "j")
	ran := len(s.called)
	if press(m, "ctrl+s"); len(s.called) == ran || s.lastOf("nvim_at") != want {
		t.Errorf("in line mode: ran %q", s.called[ran:])
	}
	r := m.selected()
	r.Dir = ""
	m.rows = append(m.rows, &board.Row{Key: "co", Parent: r, Child: true, Dir: dir})
	ran = len(s.called)
	if press(m, "ctrl+s"); len(s.called) == ran || s.lastOf("nvim_at") != want {
		t.Errorf("its agent's checkout: ran %q", s.called[ran:])
	}
	m.rows = m.rows[:len(m.rows)-1]
	ran = len(s.called)
	if press(m, "ctrl+s"); len(s.called) != ran || !strings.Contains(m.note, "hecked out nowhere") {
		t.Errorf("not checked out: ran %q, told %q", s.called[ran:], m.note)
	}
	got, err := nvimAt([]string{"--git", dir})
	if line := strings.Join(got.Line, " "); err != nil || got.Dir != dir || line != "fish -c nvim $argv -- -c 0Git -c silent! normal ]/" {
		t.Errorf("run: %+v %v", got, err)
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

// Deck back once it quits; a dialog opened meanwhile isn't run over
func TestNvimHere(t *testing.T) {
	m, s := linesModel(t, 150)
	dir := checkedOut(t, m)
	var ran []string
	t.Setenv("XDG_RUNTIME_DIR", "") // no socket
	m.job = func(j *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
		ran = append(ran, j.cmd.Dir+": "+strings.Join(j.cmd.Args, " "))
		if !m.nvimUp {
			t.Error("not told neovim has the terminal")
		}
		return func() tea.Msg { return done(false, nil) }
	}
	m.Update(m.neovim("kitty_at", dir)())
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
	if len(ran) != 1 || !strings.Contains(s.last(s.failed), "No neovim: no such directory") {
		t.Errorf("failed: ran %q, told %q", ran, s.last(s.failed))
	}
}

// ctrl+s from anywhere, whatever's open: neovim run, and deck just as it was
// once it's over, its board reloaded meanwhile
func TestNvimGitAnywhere(t *testing.T) {
	note := func(m *model) { m.say("told") }
	for _, c := range []struct {
		name string
		talk bool
		open func(t *testing.T, m *model)
	}{
		{"the list", false, func(t *testing.T, m *model) { press(m, "tab") }},
		{"full screen, scrolled", false, func(t *testing.T, m *model) { press(m, "j", "j") }},
		{"line mode, a range", false, func(t *testing.T, m *model) { drawn(m, "c", "j", "v", "j") }},
		{"a line's comment", false, func(t *testing.T, m *model) { drawn(m, "c", "c"); typed(m, "Half a thought") }},
		{"comment mode", true, func(t *testing.T, m *model) {}},
		{"a reply", true, func(t *testing.T, m *model) { press(m, "c"); typed(m, "Half a thought") }},
		{"a new comment", true, func(t *testing.T, m *model) { press(m, "C"); typed(m, "Half a thought") }},
		{"a picker, filtered", false, func(t *testing.T, m *model) { press(m, "a"); typed(m, "b") }},
		{"a question", false, func(t *testing.T, m *model) {
			m.confirm = &confirm{title: "Sure?", lines: []string{"Really"}, yes: "Yes", onYes: func() tea.Cmd { return nil }}
		}},
		{"the filter", false, func(t *testing.T, m *model) { press(m, "tab", "ctrl+f"); typed(m, "inv") }},
		{"help", false, func(t *testing.T, m *model) { press(m, "g", "?") }},
		{"a chord", false, func(t *testing.T, m *model) { press(m, "z") }},
		{"a note told", false, func(t *testing.T, m *model) { note(m) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var m *model
			var s *stubs
			if c.talk {
				m, s = boxedModel(t, "k1")
			} else {
				m, s = linesModel(t, 150)
			}
			dir := checkedOut(t, m)
			s.replies["work_uncommitted"] = `{"Files":0}`
			ran, over := 0, (func(error) tea.Msg)(nil)
			m.job = func(_ *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
				ran++
				over = func(err error) tea.Msg { return done(false, err) }
				return nil
			}
			c.open(t, m)
			m.View()
			before := m.View()
			s.replies["nvim_at"] = `{"Dir":"` + dir + `","Line":["fish"]}`
			press(m, "ctrl+s")
			if s.lastOf("nvim_at") != "nvim_at --git "+m.checkoutOf(m.selected()) || ran != 1 || !m.nvimUp {
				t.Fatalf("not run: %q, %d, %q", s.lastOf("nvim_at"), ran, m.note)
			}
			m.nvimSince = m.nvimSince.Add(-time.Minute)
			m.noteUntil = m.noteUntil.Add(-time.Minute)
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
			now := m.now
			m.Update(boardMsg{rows: m.rows, status: m.status})
			m.now, m.loadedAt = now, now
			_, cmd := m.Update(over(nil))
			drain(m, cmd)
			resize(m, m.width, m.height)
			m.View()
			if after := m.View(); after != before {
				t.Errorf("before:\n%s\nafter:\n%s", ansi.Strip(before), ansi.Strip(after))
			}
		})
	}
}

// In the worktrees' view, the worktree selected there; in a peek, its own row's
func TestNvimGitElsewhere(t *testing.T) {
	m, s := demoModel(t)
	wt := t.TempDir()
	m.pool = &poolView{loaded: true, sizes: map[string]int64{}, rows: []poolRow{{repo: "acme/api"}, {repo: "acme/api"}}, sel: 1}
	m.pool.rows[1].Worktree = wt
	if press(m, "ctrl+s"); s.lastOf("nvim_at") != "nvim_at --git "+wt || m.pool == nil {
		t.Errorf("worktrees: ran %q", s.lastOf("nvim_at"))
	}
	m.pool.sel = 0
	ran := len(s.called)
	if press(m, "ctrl+s"); len(s.called) != ran || !strings.Contains(m.note, "nowhere") {
		t.Errorf("none there: ran %q, told %q", s.called[ran:], m.note)
	}
	m.pool = nil
	pickKey(t, m, "pr:acme/api#4127")
	dir := checkedOut(t, m)
	press(m, "j")
	m.openPeek("https://github.com/acme/api/pull/4127")
	if press(m, "ctrl+s"); s.lastOf("nvim_at") != "nvim_at --git "+dir || len(m.peeks) != 1 {
		t.Errorf("a peek: ran %q, want %q, %d peeks", s.lastOf("nvim_at"), dir, len(m.peeks))
	}
}

// An agent's prompt half typed, its request's card open: as they were too
func TestNvimGitOverAgent(t *testing.T) {
	for name, open := range map[string]func(t *testing.T) *model{
		"its prompt": func(t *testing.T) *model {
			m, _ := demoModel(t)
			pick(t, m, "api")
			press(m, "i")
			typed(m, "Half a thought")
			return m
		},
		"its card, a no half typed": func(t *testing.T) *model {
			m := answerModel(t, bashAsk)
			press(m, "i", "j", "j", "enter")
			typed(m, "use wg")
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, dir := open(t), t.TempDir()
			m.selected().Dir = dir
			sh := m.sh
			m.sh = func(fn string, args ...string) (string, error) {
				switch fn {
				case "work_uncommitted":
					return `{"Files":0}`, nil
				case "nvim_at":
					return `{"Dir":"` + dir + `","Line":["fish"]}`, nil
				}
				return sh(fn, args...)
			}
			over := (func(error) tea.Msg)(nil)
			m.job = func(_ *nvimJob, done func(bool, error) tea.Msg) tea.Cmd {
				over = func(err error) tea.Msg { return done(false, err) }
				return nil
			}
			drain(m, m.fetchDetails())
			m.View()
			before := m.View()
			if press(m, "ctrl+s"); over == nil {
				t.Fatalf("not run: %q", m.note)
			}
			_, cmd := m.Update(over(nil))
			drain(m, cmd)
			if after := m.View(); after != before {
				t.Errorf("before:\n%s\nafter:\n%s", ansi.Strip(before), ansi.Strip(after))
			}
			if m.ask == nil && m.answer == nil {
				t.Error("closed")
			}
		})
	}
}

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
