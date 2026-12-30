package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// bépo's ", «, », ( too. The chosen tab holds when its row loses another
func TestTabKeys(t *testing.T) {
	m, _ := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	r.Session, r.Agent = "1", "done"
	for _, c := range []struct {
		key string
		tab int
	}{{"1", tabMain}, {"2", tabActivity}, {"3", tabDiff}, {"$", tabAgent},
		{`"`, tabMain}, {"«", tabActivity}, {"»", tabDiff}} {
		press(m, c.key)
		if m.shownTab() != c.tab {
			t.Fatalf("%s: tab %d, want %d", c.key, m.shownTab(), c.tab)
		}
	}
	press(m, "3")
	if m.shownTab() != tabDiff || m.full() {
		t.Fatalf("3 on Code: tab %d, full %v", m.shownTab(), m.full())
	}
	press(m, "2")
	r.Session, r.Agent = "", ""
	if m.shownTab() != tabActivity {
		t.Fatalf("its Agent tab gone: tab %d", m.shownTab())
	}
}

// Asked for a tab the row lacks: nothing moves, and why is said.
func TestTabKeyMissing(t *testing.T) {
	m, _ := demoModel(t)
	pickKey(t, m, "local:1")
	tab := m.shownTab()
	for key, want := range map[string]string{"2": "No Activity tab on local work", "1": "No Overview tab on local work", "$": "No Agent tab"} {
		m.note = ""
		press(m, key)
		if m.shownTab() != tab || !strings.Contains(m.note, want) {
			t.Errorf("%s: tab %d (was %d), told %q, want %q", key, m.shownTab(), tab, m.note, want)
		}
	}
}

// In a narrow window, showing the list alone, the key opens the details full
// screen on its tab.
func TestTabKeyNarrow(t *testing.T) {
	m, _ := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	m.width, m.height = splitMin-1, 30
	pickKey(t, m, "pr:acme/api#4127")
	press(m, "2")
	if !m.full() || m.shownTab() != tabActivity {
		t.Fatalf("full %v, tab %d", m.full(), m.shownTab())
	}
	m.detailFull = false
	pickKey(t, m, "local:1")
	press(m, "2")
	if m.full() {
		t.Fatal("opened full screen on a tab it hasn't")
	}
}

func TestTabKeyLeavesModes(t *testing.T) {
	m, _ := linesModel(t, 150)
	drawn(m, "c")
	if !m.lineOn() {
		t.Fatal("not in line mode")
	}
	press(m, "3")
	if !m.lineOn() {
		t.Fatal("3 on Code left line mode")
	}
	press(m, "1")
	if m.lineOn() || m.shownTab() != tabMain {
		t.Fatalf("1 in line mode: on %v, tab %d", m.lineOn(), m.shownTab())
	}

	showTab(m, tabActivity)
	_ = m.View()
	drawn(m, "c")
	if !m.talkOn() {
		t.Fatal("not in comment mode")
	}
	press(m, "»")
	if m.talkOn() || m.shownTab() != tabDiff {
		t.Fatalf("» in comment mode: on %v, tab %d", m.talkOn(), m.shownTab())
	}
}

// The pills show their keys, unless too narrow for them.
func TestTabPillKeys(t *testing.T) {
	m, _ := demoModel(t)
	ids := []int{tabMain, tabActivity, tabDiff}
	build := func(keys bool) []string {
		var out []string
		for _, i := range ids {
			out = append(out, tabPill(i, tabNames[i], i == tabMain, keys))
		}
		return out
	}
	wide := ansi.Strip(strings.Join(m.tabBar(build, ids, tabMain, 200), "  "))
	if !strings.Contains(wide, tabKeys[tabMain].glyph+" Overview") || !strings.Contains(wide, tabKeys[tabDiff].glyph+" Code") {
		t.Fatalf("no keys: %q", wide)
	}
	narrow := ansi.Strip(strings.Join(m.tabBar(build, ids, tabMain, w(wide)-1), "  "))
	if strings.Contains(narrow, tabKeys[tabMain].glyph) || !strings.Contains(narrow, "Code") {
		t.Fatalf("too wide: keys kept, or a pill dropped: %q", narrow)
	}
}

// A pill's count: a numeric glyph up to 9 (0 too), 9+ past it
func TestPillCount(t *testing.T) {
	for n, want := range map[int]string{0: " " + gZero + " ", 1: " " + pickDigits[0].glyph + " ", 9: " " + pickDigits[8].glyph + " ", 10: " " + gNinePlus + " ", 142: " " + gNinePlus + " "} {
		if got := pillCount(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
