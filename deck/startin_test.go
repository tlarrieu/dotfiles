package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

func startModel(t *testing.T) (*model, *stubs, string) {
	t.Helper()
	conf, home := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", conf)
	t.Setenv("HOME", home)
	_ = os.MkdirAll(filepath.Join(conf, "deck"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, "git", "blog"), 0o755)
	putFile(t, filepath.Join(conf, "deck", "settings.json"),
		`{"agents": {"projects": [{"name": "api", "short": "a"}, {"name": "blog", "path": "~/git/blog"}, {"name": "gone", "path": "/no/such"}]}}`)
	m, s := demoModel(t)
	return m, s, filepath.Join(home, "git", "blog")
}

func checkout(branch string, changed int) string {
	return fmt.Sprintf(`{"Branch": %q, "Default": "master", "Changed": %d, "Origin": true}`, branch, changed)
}

func (s *stubs) spawned() string {
	for _, r := range s.ran {
		if strings.Contains(r, "agent-spawn") {
			return r
		}
	}
	return ""
}

func TestStartInProject(t *testing.T) {
	for name, c := range map[string]struct {
		at, behind string
		asked      bool // first, whether to start where it is
		toDefault  bool
		started    bool
	}{
		"on master":          {at: checkout("master", 0), toDefault: true, started: true},
		"changes on master":  {at: checkout("master", 2), behind: "uncommitted changes", toDefault: true, started: true},
		"elsewhere, clean":   {at: checkout("wip", 0), toDefault: true, started: true},
		"elsewhere, changes": {at: checkout("wip", 2), asked: true, started: true},
		"not switched":       {at: checkout("wip", 0), behind: "!uncommitted changes on wip", toDefault: true},
		"no default branch":  {at: `{}`, started: true},
	} {
		t.Run(name, func(t *testing.T) {
			m, s, dir := startModel(t)
			s.replies["work_checkout"], s.replies["work_to_default"] = c.at, c.behind
			press(m, "ctrl+b")
			if v := screen(m); !strings.Contains(v, "blog  "+gAgentSpawning+" new") || !strings.Contains(v, "no such directory") || len(m.picker.Items) != 2 {
				t.Fatalf("listed:\n%s", v)
			}
			press(m, "enter")
			if m.ask == nil || m.confirm != nil || s.times("work_to_default") != 0 {
				t.Fatalf("no prompt, or switched before it's sent: %q", s.called)
			}
			press(m, "g", "o", "enter")
			if (m.confirm != nil) != c.asked {
				t.Fatalf("asked: %v", m.confirm)
			}
			if c.asked {
				wantIn(t, screen(m), "on wip, not master", "2 files")
				if s.spawned() != "" {
					t.Fatal("started unasked")
				}
				press(m, "n")
				if s.spawned() != "" || len(m.coming) != 0 || len(m.leftTexts) != 1 {
					t.Errorf("no: ran %q, its row %v, its prompt kept %v", s.ran, m.coming, m.leftTexts)
				}
				press(m, "ctrl+b", "enter", "enter", "y")
			}
			if got := s.times("work_to_default " + dir); (got == 1) != c.toDefault {
				t.Errorf("to master: %d times", got)
			}
			if got := s.times("git_fresh_default " + dir); (got == 1) != c.toDefault {
				t.Errorf("fetched %d times", got)
			}
			want := ""
			if c.started {
				want = "AGENT_DIR=" + dir + " AGENT_IN_PLACE=yes agent-spawn go"
			}
			if got := s.spawned(); got != want {
				t.Errorf("ran %q, want %q", got, want)
			}
			if c.behind != "" && c.started && !strings.Contains(m.note, "not updated from origin: "+c.behind) {
				t.Errorf("told %q", m.note)
			}
			if !c.started && (len(s.failed) != 1 || len(m.leftTexts) != 1) {
				t.Errorf("told %q, its prompt kept: %v", s.failed, m.leftTexts)
			}
		})
	}
}

func TestStartInProjectEscaped(t *testing.T) {
	m, s, _ := startModel(t)
	s.replies["work_checkout"] = checkout("wip", 0)
	press(m, "ctrl+b", "enter", "esc")
	if m.ask != nil || s.times("work_to_default") != 0 || s.spawned() != "" {
		t.Errorf("ran %q %q", s.called, s.ran)
	}
}

// Two agents would share its files: gone to the one there
func TestStartInProjectAgentThere(t *testing.T) {
	m, s, dir := startModel(t)
	pick(t, m, "api-4")
	r := m.selected()
	r.Dir, r.Session = dir, "42"
	press(m, "g", "g", "ctrl+b")
	wantIn(t, screen(m), "blog  "+gAgents+" jump")
	press(m, "enter")
	if m.ask != nil || m.selected() != r || s.times("work_checkout") != 0 {
		t.Error("its agent there: not gone to")
	}
}

func TestStartInProjectNone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := demoModel(t)
	if press(m, "ctrl+b"); m.picker != nil || !strings.Contains(m.note, "agents.projects") {
		t.Errorf("told %q", m.note)
	}
}

// In the settings' order, a digit starting in one at once
func TestStartInProjectOrder(t *testing.T) {
	m, s, dir := startModel(t)
	other := t.TempDir()
	putFile(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "deck", "settings.json"),
		fmt.Sprintf(`{"agents": {"projects": [{"name": "zoo", "path": %q}, {"name": "blog", "path": "~/git/blog"}, {"name": "longer", "path": %q}]}}`, other, other+"/.."))
	s.replies["work_checkout"] = checkout("master", 0)
	press(m, "ctrl+b")
	inOrder(t, screen(m), "zoo     "+gAgentSpawning, "blog    "+gAgentSpawning, "longer  "+gAgentSpawning)
	press(m, "2")
	if m.picker != nil || m.ask == nil || s.lastOf("work_checkout") != "work_checkout "+dir {
		t.Errorf("ran %q", s.called)
	}
}

// Its row at once, whatever the wait for origin, till its agent's own
func TestStartInProjectRow(t *testing.T) {
	m, s, dir := startModel(t)
	key := comingKey + dir
	rows := slices.Clone(m.rows)
	sent := func() tea.Cmd {
		t.Helper()
		s.replies["work_checkout"] = checkout("master", 0)
		press(m, "ctrl+b", "enter")
		if m.ask == nil {
			t.Fatal("no prompt")
		}
		submit := m.ask.submit
		m.ask = nil
		return submit("Fix the feed\nand more")
	}
	there := func(when string, want bool) {
		t.Helper()
		if r := m.selected(); (r != nil && r.Key == key) != want || (m.visibleAt(key) >= 0) != want {
			t.Fatalf("%s: on %s, its row at %d", when, r.Key, m.visibleAt(key))
		}
	}

	ready := sent()
	there("sent", true)
	if m.eggFor(m.selected()) != eggSpawning || s.spawned() != "" {
		t.Errorf("no egg, or spawned already: %q", s.ran)
	}
	wantIn(t, screen(m), "Fix the feed", "and more")
	m.setRows(slices.Clone(rows), m.status, true)
	there("reloaded", true)

	pick(t, m, "web")
	press(m, "ctrl+b", "enter")
	there("picked again", true)
	if m.ask != nil {
		t.Fatal("picked again: a second one")
	}

	m.Update(ready())
	m.Update(projectSpawnedMsg{dir: dir})
	there("spawned", true)
	real := &board.Row{Key: "agent:77", Group: board.Mine, Stage: board.StAgent, Project: "blog", Title: "Feed", Agent: "running", Session: "77", Dir: dir}
	m.setRows(append(slices.Clone(rows), real), m.status, true)
	there("listed", false)
	if m.selected() != real || len(m.coming)+len(m.spawns)+len(m.spawnPrompts) != 0 {
		t.Errorf("listed: on %s, left %v %v", m.selected().Key, m.coming, m.spawns)
	}

	m.setRows(slices.Clone(rows), m.status, true)
	ready = sent()
	s.replies["work_to_default"] = "!no such branch"
	m.Update(ready())
	there("not switched", false)
	s.replies["work_to_default"] = ""
	ready = sent()
	m.Update(ready())
	m.Update(projectSpawnedMsg{dir: dir, err: errors.New("exit status 1")})
	there("not spawned", false)

	m.Update(sent()())
	m.Update(projectSpawnedMsg{dir: dir})
	m.Update(clockMsg(m.now.Add(showWait / 2)))
	there("not listed yet", true)
	m.Update(clockMsg(m.now.Add(showWait)))
	there("never listed", false)
}

// The prompt doesn't wait for git
func TestStartInProjectAtOnce(t *testing.T) {
	m, _, _ := startModel(t)
	sh, held := m.sh, make(chan struct{})
	defer close(held)
	m.sh = func(fn string, args ...string) (string, error) {
		if fn == "work_checkout" {
			<-held
		}
		return sh(fn, args...)
	}
	m.pickProject()
	if m.picker.OnDone(m.picker.Items[:1]); m.ask == nil {
		t.Error("no prompt yet")
	}
}
