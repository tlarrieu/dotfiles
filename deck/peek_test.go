package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The links a peek opens: a pull request's, a Linear ticket's, a Sentry
// issue's; any other: none
func TestPeekOf(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/acme/api/pull/4127/files":                  "pr acme/api#4127",
		"https://linear.app/acme/issue/inv-31/credit-notes-below-zero": "ticket INV-31",
		"https://acme.sentry.io/issues/101/?project=2":                 "issue 101",
		"https://sentry.io/organizations/acme/issues/202/":             "issue 202",
		"https://github.com/acme/api/issues/12":                        "",
		"https://docs.example.com/guide":                               "",
	} {
		got := ""
		if p := peekOf(url); p != nil {
			got = p.kind + " " + p.id
		}
		if got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
}

// A pull request listed, peeked at: over deck, as its details full screen
// show it, deck dimmed around it, the row selected still selected; its
// keys its own (ctrl+tab: its next tab, not the row's), acting ones
// nothing; esc: back to deck as it was
func TestPeekListed(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pickKey(t, m, "linear:INV-31")
	sel, tab := m.selected().Key, m.shownTab()
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	v := ansi.Strip(m.View())
	lines := strings.Split(v, "\n")
	if !strings.Contains(v, "Round invoice totals half to even") || !strings.Contains(lines[2], "╭─") ||
		!strings.Contains(lines[len(lines)-1], "esc close") || strings.Contains(v, "❯") {
		t.Fatalf("not peeked at:\n%s", v)
	}
	if m.selected().Key != sel || m.shownTab() != tab {
		t.Errorf("selection moved: %s, tab %d", m.selected().Key, m.shownTab())
	}
	before := m.peekShown().tab
	n := len(s.ran)
	press(m, "ctrl+tab")
	press(m, "c", "s", "x", "f", "tab")
	if m.peekShown() == nil || m.peekShown().tab == before || len(s.ran) != n || m.ask != nil || m.picker != nil || m.detailFull {
		t.Errorf("keys: tab %d (was %d), ran %q, ask %v, picker %v, full %v", m.peekShown().tab, before, s.ran[n:], m.ask != nil, m.picker != nil, m.detailFull)
	}
	for key, want := range map[string]int{"3": tabDiff, "«": tabDiscussion, "1": tabMain} { // (its tabs by their keys, see tabKeys)
		press(m, key)
		if m.peekShown() == nil || m.peekShown().tab != want {
			t.Errorf("%s in the peek: tab %d, want %d", key, m.peekShown().tab, want)
		}
	}
	press(m, "esc")
	if m.peekShown() != nil || m.selected().Key != sel || m.shownTab() != tab {
		t.Errorf("esc: peek %v, on %s tab %d", m.peekShown() != nil, m.selected().Key, m.shownTab())
	}
}

// Not listed: its own row, headed by a fetch of its own (a pull request's
// title, its author), its details fetched as a row's; a ticket's, by its
// details; a Sentry issue's; peeks stacked, esc going back one at a time
func TestPeekOwn(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	s.replies["github_pr_head"] = `{"title":"Teach the parser fractions","author":{"login":"dana"},"additions":3,"deletions":1,"state":"OPEN"}`
	s.replies["sentry_issue"] = `{"id":"909","shortId":"API-9Z","level":"error","type":"ZeroDivisionError","value":"divided by 0","count":4,"userCount":2}`
	s.replies["linear_issue"] = `{"issue":{"title":"Round the VAT per line","status":"Todo","statusType":"unstarted","priority":{"value":2},"team":"Invoicing","assignee":"Erin"},"comments":[]}`
	drain(m, m.openPeek("https://github.com/acme/web/pull/77"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Teach the parser fractions") || !strings.Contains(v, "dana") {
		t.Fatalf("own pull request:\n%s", v)
	}
	if !strings.Contains(strings.Join(s.called, "|"), "github_pr_details acme/web 77") {
		t.Errorf("its details not fetched: %q", s.called)
	}
	drain(m, m.openPeek("https://linear.app/acme/issue/INV-90/round-vat"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Round the VAT per line") || !strings.Contains(v, "2 peeks deep") {
		t.Fatalf("own ticket, over it:\n%s", v)
	}
	drain(m, m.openPeek("https://acme.sentry.io/issues/909/"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "API-9Z") || !strings.Contains(v, "ZeroDivisionError") {
		t.Fatalf("own issue:\n%s", v)
	}
	press(m, "esc")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Round the VAT per line") {
		t.Errorf("esc: not back to the ticket:\n%s", v)
	}
	press(m, "esc", "esc")
	if m.peekShown() != nil {
		t.Error("still peeking")
	}
}

// A click on a link deck shows: peeked at; another: its page opened
func TestPeekClick(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m.picSpots = []picSpot{{3, 10, 20, "https://github.com/acme/api/pull/4133"}, {4, 10, 20, "https://docs.example.com/x"}}
	m.Update(tea.MouseMsg{X: 12, Y: 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if p := m.peekShown(); p == nil || p.id != "acme/api#4133" {
		t.Fatalf("not peeked at: %+v", p)
	}
	m.peeks = nil
	m.View()
	m.picSpots = []picSpot{{4, 10, 20, "https://docs.example.com/x"}}
	_, cmd := m.Update(tea.MouseMsg{X: 12, Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	drain(m, cmd)
	if m.peekShown() != nil || len(s.focused) == 0 || s.focused[len(s.focused)-1] != "https://docs.example.com/x" {
		t.Errorf("another link: peek %v, focused %q", m.peekShown() != nil, s.focused)
	}
}

// Around a peek, on its frame: a click, the wheel, nothing (the list under
// it kept, no crash off the screen's top); on its tabs' line: that tab
func TestPeekMouseAround(t *testing.T) {
	m, _ := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	pickKey(t, m, "pr:acme/api#4127")
	drain(m, m.openPeek("https://github.com/acme/api/pull/4120"))
	m.View()
	x, y, width, height := m.peekBox()
	at, tab := m.cursor, m.peekShown().tab
	mouse := func(x, y int, b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: x, Y: y, Button: b, Action: tea.MouseActionPress})
	}
	for _, p := range [][2]int{{0, 0}, {0, 10}, {x, 10}, {x + width - 1, 10}, {x + width, 10}, {80, y}, {80, y + height - 1}, {159, 39}} {
		for _, b := range []tea.MouseButton{tea.MouseButtonLeft, tea.MouseButtonWheelDown} {
			mouse(p[0], p[1], b)
			if m.cursor != at || m.peekShown() == nil || m.peekShown().tab != tab || m.peekShown().scroll != 0 {
				t.Fatalf("%v, button %d: row %d (was %d), peek %+v", p, b, m.cursor, at, m.peekShown())
			}
		}
	}
	line := ansi.Strip(strings.Split(m.View(), "\n")[y+1])
	mouse(w(line[:strings.Index(line, "Discussion")]), y+1, tea.MouseButtonLeft)
	if m.peekShown().tab != tabDiscussion || m.cursor != at {
		t.Errorf("its Discussion tab clicked: tab %d", m.peekShown().tab)
	}
}

// Under a peek: deck's colors all faded alike into the theme's
// background (its true colors, the terminal's as the theme has them, the
// foreground's for text with none, again after a reset), faint text
// faint still; no theme: its colors dropped, dimmed. Its links and images
// gone, nothing to click
func TestPeekFade(t *testing.T) {
	bg, tones := fadeBg, fadeTones
	defer func() { fadeBg, fadeTones = bg, tones }()
	fadeBg, fadeTones = "#000000", map[int]string{-1: "#ffffff", 1: "#ff0000", 9: "#ff0000"}
	got := fade("plain \x1b[38;2;100;200;50;48;2;200;100;0mband\x1b[0m \x1b[31;2mred\x1b[m")
	for _, want := range []string{"\x1b[38;2;102;102;102mplain", "38;2;40;80;20;48;2;80;40;0mband", "\x1b[0;38;2;102;102;102m",
		"\x1b[38;2;102;0;0;2mred"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if ansi.Strip(got) != "plain band red" {
		t.Errorf("text: %q", ansi.Strip(got))
	}
	fadeBg = ""
	if got := fade("\x1b[48;2;200;100;0mInbox\x1b[0m"); strings.Contains(got, "48;2") || ansi.Strip(got) != "Inbox" {
		t.Errorf("no theme: %q", got)
	}
	if got := unlinked(hyperlink("PR", "https://github.com/acme/api/pull/1") + " x"); got != "PR x" {
		t.Errorf("link kept: %q", got)
	}
	if got := unlinked("a\U0010EEEE\u0305\u030d b"); ansi.Strip(got) != "a  b" {
		t.Errorf("image kept: %q", got)
	}
}
