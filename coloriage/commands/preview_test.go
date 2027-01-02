package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deck/ui"

	tea "github.com/charmbracelet/bubbletea"
)

// home: one of its own, set on a theme, light; what's run there logged
func home(t *testing.T, theme string) (log func() string) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir("..")
	t.Setenv("HOME", dir)
	bin, calls := filepath.Join(dir, "bin"), filepath.Join(dir, "calls")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pkill", "awesome-client", "gsettings"} {
		script := "#!/bin/sh\necho " + name + " >>'" + calls + "'\n"
		if name == "gsettings" {
			script = "#!/bin/sh\necho \"'prefer-light'\"\n"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	if err := build(theme); err != nil {
		t.Fatal(err)
	}
	return func() string {
		b, _ := os.ReadFile(calls)
		return string(b)
	}
}

// files: all of the home's but what's run, by path
func files(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(os.Getenv("HOME"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "calls" {
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func changed(a, b map[string]string) (names []string) {
	for path, text := range a {
		if b[path] != text {
			names = append(names, path)
		}
	}
	return
}

func started(t *testing.T) *preview {
	t.Helper()
	p, err := newPreview()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPreviewPutBack(t *testing.T) {
	log := home(t, "gruvbox")
	// by hand since: put back as it was, not as rendered
	kitty := filepath.Join(os.Getenv("HOME"), ".config", "kitty", "light-theme.auto.conf")
	if err := os.WriteFile(kitty, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := files(t)
	p := started(t)
	if at := p.current(names()); at != "gruvbox" {
		t.Errorf("current: %q", at)
	}
	for _, name := range []string{"nord", "dracula"} {
		p.want(name)
		if err := p.show(name); err != nil {
			t.Fatal(err)
		}
	}
	// the previewed apps' alone, in this mode
	if got := changed(was, files(t)); len(got) != len(previewed) || strings.Contains(strings.Join(got, " "), "dark") {
		t.Errorf("shown in %q", got)
	}
	if n := strings.Count(log(), "awesome-client"); n != 2 {
		t.Errorf("repainted %d times", n)
	}
	if err := p.close(true); err != nil {
		t.Fatal(err)
	}
	if got := changed(was, files(t)); got != nil {
		t.Errorf("not put back: %q", got)
	}
	p.want("nord")
	if _ = p.show("nord"); changed(was, files(t)) != nil {
		t.Error("shown once over")
	}
}

func TestPreviewUntouched(t *testing.T) {
	log := home(t, "gruvbox")
	p := started(t)
	p.want("nord")
	if err := p.show("dracula"); err != nil { // another wanted since
		t.Fatal(err)
	}
	if err := p.close(true); err != nil || log() != "" {
		t.Errorf("nothing shown, yet run: %q, %v", log(), err)
	}
}

func typed(m *picking, text string) {
	for _, r := range text {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// The theme picked shown once settled on alone; enter takes it, esc none.
func TestPicking(t *testing.T) {
	log := home(t, "gruvbox")
	m := newPicking(started(t))
	m.Update(tea.WindowSizeMsg{Width: 108, Height: 28})
	if m.at != "gruvbox" || m.shown[m.sel].name != "gruvbox" || !m.shown[m.sel].current {
		t.Errorf("not on the current one: %q", m.at)
	}
	typed(m, "nord")
	if m.at != "nord" || len(m.shown) != 1 || !strings.Contains(m.View(), "nord") {
		t.Fatalf("on %q", m.at)
	}
	if _, cmd := m.Update(settledMsg("dracula")); cmd != nil {
		t.Error("one passed by, shown")
	}
	_, cmd := m.Update(settledMsg("nord"))
	m.Update(cmd())
	if m.why != "" || !strings.Contains(log(), "awesome-client") {
		t.Errorf("not shown: %q", m.why)
	}
	if !quits(m.key(tea.KeyMsg{Type: tea.KeyEsc})) || m.chosen != "" {
		t.Errorf("esc: %q", m.chosen)
	}
	// the only card in the middle
	if left, top := m.grid.left(0, 1), m.grid.top; left != (108-cardWide)/2 || top != (28-cardHigh)/2 {
		t.Errorf("at %d, %d", left, top)
	}
	// under the cards, off the window's edge
	if lines := strings.Split(m.View(), "\n"); !strings.Contains(lines[len(lines)-2], "nord") || len(lines) != 28 {
		t.Errorf("the filter: %q", lines)
	}
	typed(m, "x")
	if m.key(tea.KeyMsg{Type: tea.KeyEnter}) != nil || m.chosen != "" {
		t.Errorf("enter on none: %q", m.chosen)
	}
	m.key(tea.KeyMsg{Type: tea.KeyBackspace})
	if !quits(m.key(tea.KeyMsg{Type: tea.KeyEnter})) || m.chosen != "nord" {
		t.Errorf("enter: %q", m.chosen)
	}
}

func TestGrid(t *testing.T) {
	home(t, "ayu") // the first one
	m := newPicking(started(t))
	for _, size := range [][2]int{{108, 28}, {60, 15}, {22, 7}, {10, 3}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for range m.shown { // each in sight as it's picked, and where it's clicked
			g := m.grid
			x := g.left(m.sel/g.columns, len(m.shown)) + m.sel%g.columns*(cardWide+gap) + 1
			y := g.top + (m.sel/g.columns-g.from)*cardHigh + 1
			if k := g.at(x, y, len(m.shown)); k != m.sel {
				t.Fatalf("%v: %d under %d's cell", size, k, m.sel)
			}
			lines := strings.Split(m.View(), "\n")
			if size[1] > 6 && !strings.Contains(lines[y], m.at) {
				t.Errorf("%v: %s not in sight: %q", size, m.at, lines[y])
			}
			if len(lines) > size[1] {
				t.Errorf("%v: %d lines", size, len(lines))
			}
			m.pick(m.sel + 1)
		}
		m.pick(0)
	}
	m.Update(tea.WindowSizeMsg{Width: 108 - 21, Height: 28}) // 4 a row: 30 leave 2 on the last
	m.pick(27)
	if m.pickRow(1); m.sel != 29 {
		t.Errorf("under the last but one: %d", m.sel)
	}
	if m.pickRow(1); m.sel != 29 {
		t.Errorf("under the last: %d", m.sel)
	}
}

// An image placed for each card in sight, where it's drawn, the one picked its
// own; taking no cell.
func TestShapes(t *testing.T) {
	home(t, "ayu")
	m := newPicking(started(t))
	m.shapes = shapes{10, 20}
	m.Update(tea.WindowSizeMsg{Width: 108, Height: 15}) // 3 rows of 5
	line := strings.Split(m.View(), "\n")[0]
	if n := strings.Count(line, "a=p"); n != 15 {
		t.Errorf("%d placed", n)
	}
	if first := fmt.Sprintf("\x1b[%d;%dH\x1b_Ga=p,i=%d,", m.grid.top+1, m.grid.left(0, len(m.shown))+1, 1+pickedID); !strings.Contains(line, first) {
		t.Errorf("the one picked: %q", line)
	}
	if w := ui.Width(line); w != 0 {
		t.Errorf("%d cells wide", w)
	}
	if sent := m.shapes.send(m.cards); strings.Count(sent, "a=t") != 2*len(m.cards) {
		t.Error("not all sent")
	}
}
