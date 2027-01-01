package main

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestEscStays(t *testing.T) {
	m, _ := demoModel(t)
	for i := 0; i < 3; i++ {
		if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Fatal("esc quit")
			}
		}
	}
}

// ctrl+tab, ctrl+shift+tab step the details' tabs; ctrl+n, ctrl+p the rows;
// pgdn, pgup scroll the details half their height.
func TestCtrlNavigation(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, splitMin-1, 30)
	tab := m.shownTab()
	press(m, "ctrl+tab", "ctrl+tab")
	if m.cursor != 0 || m.full() || m.shownTab() != tab {
		t.Fatalf("ctrl+tab, hidden: cursor %d, full %v, tab %d", m.cursor, m.full(), m.shownTab())
	}
	m.width = 0
	pickKey(t, m, "pr:acme/api#4127")
	tab = m.shownTab()
	press(m, "h", "l", "left", "right")
	if m.shownTab() != tab {
		t.Fatalf("h, l: tab %d, was %d", m.shownTab(), tab)
	}
	press(m, "ctrl+tab")
	if m.shownTab() == tab {
		t.Fatal("ctrl+tab: the same tab")
	}
	press(m, "ctrl+shift+tab")
	if m.shownTab() != tab {
		t.Fatalf("ctrl+shift+tab: tab %d, want %d", m.shownTab(), tab)
	}
	row := m.cursor
	press(m, "ctrl+n", "ctrl+n", "ctrl+p")
	if m.cursor != row+1 || m.scroll != 0 {
		t.Fatalf("ctrl+n, ctrl+p: row %d (was %d), scrolled %d", m.cursor, row, m.scroll)
	}
	m.cursor = row
	press(m, "tab")
	press(m, "ctrl+n", "ctrl+n", "ctrl+p")
	if m.cursor != row+1 || !m.full() {
		t.Fatalf("full screen, ctrl+n, ctrl+p: row %d (was %d), full %v", m.cursor, row, m.full())
	}
	press(m, "tab")
	press(m, "tab")
	at := pickKey(t, m, "pr:acme/api#4127")
	press(m, "tab")
	showTab(m, tabMain)
	half := m.listHeight() / 2
	press(m, "pgdown", "pgdown", "pgup")
	if m.scroll != half || m.cursor != at {
		t.Fatalf("pgdown, pgdown, pgup: scroll %d (want %d), cursor %d", m.scroll, half, m.cursor)
	}
	showTab(m, tabAgent)
	press(m, "pgup")
	if m.scroll != half {
		t.Fatalf("agent tab scroll %d", m.scroll)
	}
}

// g waits for its second key: gg goes to the first row, another key does
// nothing.
func TestGChords(t *testing.T) {
	m, _ := demoModel(t)
	press(m, "G", "g")
	if m.cursor == 0 {
		t.Fatal("g alone moved")
	}
	press(m, "g")
	if m.cursor != 0 || m.chord != "" {
		t.Errorf("gg: on %d", m.cursor)
	}
	press(m, "G", "p")
	if m.mode != stagesMode || m.chord != "" {
		t.Errorf("gp ran p")
	}
}

// zz centres the cursor's row as far as the list's ends allow; a header a
// line or two down snaps up to it.
func TestCenterRow(t *testing.T) {
	m, _ := demoModel(t)
	m.width, m.height = 120, 12
	m.View()
	press(m, "G")
	m.View()
	bottom := m.offset
	press(m, "g", "g")
	m.View()
	mid := len(m.visible) / 2
	m.move(mid)
	m.View()
	before := m.offset
	press(m, "z", "z")
	m.View()
	want := max(min(m.rowLines[mid]-m.listHeight()/2, bottom), 0)
	top := strings.Split(ansi.Strip(m.viewList(120)), "\n")[0]
	snapped := m.offset > want && m.offset <= want+2 && slices.ContainsFunc(m.sections(), func(s section) bool { return strings.Contains(top, s.name) })
	if m.offset != want && !snapped {
		t.Errorf("zz: offset %d, want %d (row on line %d)", m.offset, want, m.rowLines[mid])
	}
	if m.offset == before {
		t.Errorf("zz: not scrolled (offset %d)", m.offset)
	}
	press(m, "G", "z", "z")
	m.View()
	if m.offset != bottom {
		t.Errorf("zz at the bottom: offset %d, want %d", m.offset, bottom)
	}
	press(m, "z", "G")
	if m.chord != "" || m.cursor != len(m.visible)-1 {
		t.Errorf("z then G: chord %q, cursor %d", m.chord, m.cursor)
	}
}

// yy copies the row's page, told; y then another key: nothing
func TestYank(t *testing.T) {
	m, s := demoModel(t)
	pick(t, m, "API-3D9")
	press(m, "y", "y")
	if s.last(s.copied) != "https://acme.sentry.io/issues/102/" || !strings.Contains(m.note, "Yanked https://acme.sentry.io/issues/102/") {
		t.Errorf("yy: copied %q, said %q", s.copied, m.note)
	}
	press(m, "y", "j")
	if len(s.copied) != 1 || m.chord != "" || len(s.focused) > 0 {
		t.Errorf("y j: copied %q, chord %q, focused %q", s.copied, m.chord, s.focused)
	}
}

// Þ, ẞ: the next section's first row, else the previous one's; at the ends,
// where it is.
func TestNextSection(t *testing.T) {
	m, _ := demoModel(t)
	sec := func(i int) string { return m.sectionKey(m.visible[i]) }
	var tops []int
	for i := range m.visible {
		if i == 0 || sec(i) != sec(i-1) {
			tops = append(tops, i)
		}
	}
	if len(tops) < 3 || tops[1]-tops[0] < 2 {
		t.Fatalf("the demo's sections: %v", tops)
	}
	press(m, "Þ")
	if m.cursor != tops[1] {
		t.Fatalf("Þ: cursor %d, want %d", m.cursor, tops[1])
	}
	press(m, "Þ")
	if m.cursor != tops[2] {
		t.Fatalf("Þ again: cursor %d, want %d", m.cursor, tops[2])
	}
	m.move(tops[2] + 1)
	if sec(m.cursor) == sec(tops[2]) {
		press(m, "ẞ")
		if m.cursor != tops[2] {
			t.Errorf("ẞ inside a section: cursor %d, want its top %d", m.cursor, tops[2])
		}
	}
	m.move(tops[2])
	press(m, "ẞ")
	if m.cursor != tops[1] {
		t.Errorf("ẞ at a section's top: cursor %d, want %d", m.cursor, tops[1])
	}
	press(m, "ẞ", "ẞ")
	if m.cursor != 0 {
		t.Errorf("ẞ at the top: cursor %d", m.cursor)
	}
	m.move(len(m.visible) - 1)
	press(m, "Þ")
	if m.cursor != len(m.visible)-1 {
		t.Errorf("Þ in the last section: cursor %d", m.cursor)
	}
}

// gb, gu switch views; space does nothing (the agents' view is gone).
func TestViewKeys(t *testing.T) {
	m, _ := demoModel(t)
	for _, c := range []struct {
		key  string
		want mode
	}{{"gu", nextMode}, {"gu", stagesMode}, {"gb", projectsMode}, {"gu", nextMode}, {"gb", projectsMode}, {"gb", stagesMode}, {" ", stagesMode}} {
		press(m, strings.Split(c.key, "")...)
		if m.mode != c.want {
			t.Errorf("%s: mode %v, want %v", c.key, m.mode, c.want)
		}
	}
}

// à quits.
func TestQuitKeys(t *testing.T) {
	m, _ := demoModel(t)
	cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("à")})
	if cmd == nil {
		t.Fatal("à: not quitting")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("à: not quitting")
	}
}

// þ, ß step to the next row needing me or with an idle agent, around; none:
// said so.
func TestNextWaiting(t *testing.T) {
	m, _ := demoModel(t)
	var want []string
	idle := 0
	for i, r := range m.visible {
		if r.NeedsMe || r.Agent == "idle" {
			want = append(want, r.Key)
		}
		if r.Agent == "idle" && !r.NeedsMe {
			idle++
		}
		if i == len(m.visible)-1 {
			m.move(i)
		}
	}
	if idle == 0 || len(want) == len(m.visible) {
		t.Fatalf("%d idle, %d of %d rows", idle, len(want), len(m.visible))
	}
	var got []string
	for range want {
		press(m, "þ")
		got = append(got, m.selected().Key)
	}
	if !slices.Equal(got, want) {
		t.Errorf("þ: %q, want %q", got, want)
	}
	press(m, "þ", "ß")
	if key := m.selected().Key; key != want[len(want)-1] {
		t.Errorf("around and back: on %s", key)
	}
	for _, r := range m.visible {
		r.NeedsMe, r.Agent = false, "running"
	}
	at := m.cursor
	if press(m, "þ"); m.cursor != at || !strings.Contains(m.note, "Nothing needs you here") {
		t.Errorf("none: on %d (was %d), told %q", m.cursor, at, m.note)
	}
}
