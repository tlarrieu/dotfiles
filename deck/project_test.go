package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deck/board"
	"deck/source"
)

// projectModel: the demo's rows, a checkout of its own; agent: a row of an
// agent's there
func projectModel(t *testing.T) (m *model, s *stubs, dir string, agent func(session string, since time.Time) *board.Row) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	m, s = demoModel(t)
	dir, _ = filepath.EvalSymlinks(t.TempDir())
	_ = os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	_ = os.MkdirAll(source.AgentsDir(), 0o755)
	return m, s, dir, func(session string, since time.Time) *board.Row {
		_ = os.WriteFile(filepath.Join(source.AgentsDir(), session), []byte("idle 1 0 - - - p /none 0 - "+dir+" - claude - yes\n"), 0o644)
		return &board.Row{Key: "agent:" + session, Session: session, Agent: "idle", Dir: dir, Stage: board.StAgent, Since: since}
	}
}

// A project with no agent: one started right there, once, shown as its row
// comes; from below its checkout too
func TestProjectStarted(t *testing.T) {
	m, s, dir, agent := projectModel(t)
	m.Update(projectMsg{dir: filepath.Join(dir, "sub")})
	want := "AGENT_DIR=" + dir + " AGENT_IN_PLACE=yes agent-spawn"
	if got := strings.TrimSpace(s.last(s.ran)); got != want {
		t.Fatalf("ran %q, want %q", got, want)
	}
	ran := len(s.ran)
	m.Update(projectMsg{dir: dir, next: true})
	if len(s.ran) != ran {
		t.Errorf("asked again: another started: %q", s.ran[ran:])
	}
	m.Update(boardMsg{rows: append(m.rows, agent("new", time.Now()))})
	if r := m.selected(); r == nil || r.Session != "new" || m.shownTab() != tabAgent || m.startedIn != "" {
		t.Errorf("not shown: on %+v", r)
	}
	m.Update(projectMsg{dir: dir})
	if len(s.ran) != ran || m.selected().Session != "new" {
		t.Errorf("there already: ran %q", s.ran[ran:])
	}
}

// A few agents there: the one needing me, else the latest; asked again from
// deck, the next; from elsewhere: the first again
func TestProjectAgents(t *testing.T) {
	m, s, dir, agent := projectModel(t)
	old, late := agent("old", time.Now().Add(-time.Hour)), agent("late", time.Now())
	m.setRows(append(m.rows, old, late), board.Status{}, false)
	ran := len(s.ran)
	on := func(next bool, want string) {
		t.Helper()
		m.Update(projectMsg{dir: dir, next: next})
		if got := m.selected().Session; got != want {
			t.Errorf("next %v: on %q, want %q", next, got, want)
		}
	}
	on(false, "late")
	on(false, "late")
	on(true, "old")
	on(true, "late")
	old.NeedsMe = true
	on(false, "old")
	if len(s.ran) != ran {
		t.Errorf("one started: %q", s.ran[ran:])
	}

	// Typing: nothing lost; behind neovim: once it's over
	press(m, "ctrl+f")
	m.Update(projectMsg{dir: dir, next: true})
	if !m.filtering || m.selected().Session != "old" {
		t.Error("shown over a dialog")
	}
	m.filtering, m.nvimUp = false, true
	m.Update(projectMsg{dir: dir, next: true})
	if m.selected().Session != "old" {
		t.Error("shown behind neovim")
	}
	m.Update(nvimOver{})
	if m.selected().Session != "late" {
		t.Errorf("neovim over: on %q", m.selected().Session)
	}
}

// None to start one in: told
func TestProjectNone(t *testing.T) {
	m, s, dir, _ := projectModel(t)
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	ran := len(s.ran)
	for d, want := range map[string]string{home: "No current project", filepath.Join(dir, "gone"): "No such project"} {
		m.note = ""
		if d != home {
			d = "/nowhere/gone"
		}
		m.Update(projectMsg{dir: d})
		if len(s.ran) != ran || !strings.Contains(m.note, want) {
			t.Errorf("%s: ran %q, told %q", d, s.ran[ran:], m.note)
		}
	}
}

// What awesome leaves for deck: a project's path; an agent's session
func TestAsked(t *testing.T) {
	for asked, want := range map[string]any{"/w/app": projectMsg{"/w/app", false}, "/w/a b\nnext": projectMsg{"/w/a b", true}, "s1": showMsg("s1")} {
		if got := askedMsg(asked); got != want {
			t.Errorf("%q: %+v, want %+v", asked, got, want)
		}
	}
}
