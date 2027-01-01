package main

import (
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Peeks open pull requests, Linear tickets and Sentry issues; any other
// link, none.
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

// A listed pull request peeked at shows its details full screen over dimmed
// deck; its keys are its own (ctrl+tab steps its tabs), those of the list or
// of an agent's prompt do nothing. esc goes back.
func TestPeekListed(t *testing.T) {
	m, s := demoModel(t)
	quiet(m, "pr:acme/api#4127")
	resize(m, 160, 40)
	pickKey(t, m, "linear:INV-31")
	sel, tab := m.selected().Key, m.shownTab()
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	v := screen(m)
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
	press(m, "c", "i", "t", "r", "tab")
	if m.peekShown() == nil || m.peekShown().tab == before || len(s.ran) != n || m.ask != nil || m.picker != nil || m.detailFull {
		t.Errorf("keys: tab %d (was %d), ran %q, ask %v, picker %v, full %v", m.peekShown().tab, before, s.ran[n:], m.ask != nil, m.picker != nil, m.detailFull)
	}
	for key, want := range map[string]int{"3": tabDiff, "«": tabActivity, "1": tabMain} {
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

// A pull request not listed is fetched for its own header; peeks stack, esc
// going back one at a time.
func TestPeekOwn(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	s.replies["github_pr_head"] = `{"title":"Teach the parser fractions","author":{"login":"dana"},"additions":3,"deletions":1,"state":"OPEN"}`
	s.replies["sentry_issue"] = `{"id":"909","shortId":"API-9Z","level":"error","type":"ZeroDivisionError","value":"divided by 0","count":4,"userCount":2}`
	s.replies["linear_issue"] = `{"issue":{"title":"Round the VAT per line","status":"Todo","statusType":"unstarted","priority":{"value":2},"team":"Invoicing","assignee":"Erin"},"comments":[]}`
	drain(m, m.openPeek("https://github.com/acme/web/pull/77"))
	if v := screen(m); !strings.Contains(v, "Teach the parser fractions") || !strings.Contains(v, "dana") {
		t.Fatalf("own pull request:\n%s", v)
	}
	if s.times("github_pr_details acme/web 77") == 0 {
		t.Errorf("its details not fetched: %q", s.called)
	}
	drain(m, m.openPeek("https://linear.app/acme/issue/INV-90/round-vat"))
	if v := screen(m); !strings.Contains(v, "Round the VAT per line") || !strings.Contains(v, "2 peeks deep") {
		t.Fatalf("own ticket, over it:\n%s", v)
	}
	drain(m, m.openPeek("https://acme.sentry.io/issues/909/"))
	if v := screen(m); !strings.Contains(v, "API-9Z") || !strings.Contains(v, "ZeroDivisionError") {
		t.Fatalf("own issue:\n%s", v)
	}
	press(m, "esc")
	if v := screen(m); !strings.Contains(v, "Round the VAT per line") {
		t.Errorf("esc: not back to the ticket:\n%s", v)
	}
	press(m, "esc", "esc")
	if m.peekShown() != nil {
		t.Error("still peeking")
	}
}

// A click on a link deck shows peeks it; any other link opens its page.
func TestPeekClick(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 40)
	m.picSpots = []ui.PicSpot{{Y: 3, X: 10, End: 20, Url: "https://github.com/acme/api/pull/4133"}, {Y: 4, X: 10, End: 20, Url: "https://docs.example.com/x"}}
	m.Update(tea.MouseMsg{X: 12, Y: 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if p := m.peekShown(); p == nil || p.id != "acme/api#4133" {
		t.Fatalf("not peeked at: %+v", p)
	}
	m.peeks = nil
	m.View()
	m.picSpots = []ui.PicSpot{{Y: 4, X: 10, End: 20, Url: "https://docs.example.com/x"}}
	_, cmd := m.Update(tea.MouseMsg{X: 12, Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	drain(m, cmd)
	if m.peekShown() != nil || len(s.focused) == 0 || s.focused[len(s.focused)-1] != "https://docs.example.com/x" {
		t.Errorf("another link: peek %v, focused %q", m.peekShown() != nil, s.focused)
	}
}

// On its frame a click or the wheel does nothing (no crash off the screen's
// top); on its tabs' line it picks that tab.
func TestPeekMouseAround(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 40)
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
	mouse(ui.Width(line[:strings.Index(line, "Activity")]), y+1, tea.MouseButtonLeft)
	if m.peekShown().tab != tabActivity || m.cursor != at {
		t.Errorf("its Activity tab clicked: tab %d", m.peekShown().tab)
	}
}

// Under a peek, deck's colors fade into the theme's background; without a
// theme they're dimmed, and its links and images are gone.
func TestPeekFade(t *testing.T) {
	bg, tones := theme.FadeBg, theme.FadeTones
	defer func() { theme.FadeBg, theme.FadeTones = bg, tones }()
	theme.FadeBg, theme.FadeTones = "#000000", map[int]string{-1: "#ffffff", 1: "#ff0000", 9: "#ff0000"}
	got := theme.Fade("plain \x1b[38;2;100;200;50;48;2;200;100;0mband\x1b[0m \x1b[31;2mred\x1b[m")
	wantIn(t, got, "\x1b[38;2;102;102;102mplain", "38;2;40;80;20;48;2;80;40;0mband", "\x1b[0;38;2;102;102;102m",
		"\x1b[38;2;102;0;0;2mred")
	if ansi.Strip(got) != "plain band red" {
		t.Errorf("text: %q", ansi.Strip(got))
	}
	theme.FadeBg = ""
	if got := theme.Fade("\x1b[48;2;200;100;0mInbox\x1b[0m"); strings.Contains(got, "48;2") || ansi.Strip(got) != "Inbox" {
		t.Errorf("no theme: %q", got)
	}
	if got := ui.Unlinked(ui.Hyperlink("PR", "https://github.com/acme/api/pull/1") + " x"); got != "PR x" {
		t.Errorf("link kept: %q", got)
	}
	if got := ui.Unlinked("a\U0010EEEE\u0305\u030d b"); ansi.Strip(got) != "a  b" {
		t.Errorf("image kept: %q", got)
	}
	if got := ui.Unlinked("\x1b[2mAde\u0300le\x1b[0m \U0010EEEE\u0305\u030d\U0010EEEE|"); got != "\x1b[2mAde\u0300le\x1b[0m   |" {
		t.Errorf("styles, accents beside an image: %q", got)
	}

}

// A search in a peek is its own; esc clears it, then closes the peek; deck's
// search is kept under it.
func TestPeekSearch(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_diff"] = demoDiff
	resize(m, 160, 44)
	pickKey(t, m, "linear:INV-31")
	press(m, "é")
	typed(m, "clamp")
	press(m, "enter")
	m.View()
	at, n, scroll := m.search.At, len(m.search.Hits), m.scroll
	if at < 0 || n == 0 {
		t.Fatalf("nothing found under it: %d of %d", at, n)
	}
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	press(m, "3")
	m.View()
	p := m.peekShown()
	if len(p.search.Hits) != 0 || p.search.Query != "" {
		t.Errorf("deck's search in it: %q", p.search.Query)
	}
	press(m, "é")
	if m.View(); m.barModeOf() != theme.ModeInsert {
		t.Error("not told as typing")
	}
	typed(m, "qround") // q, a letter
	if m.peekShown() == nil {
		t.Fatal("closed by a letter")
	}
	press(m, "esc")
	if m.peekShown() == nil {
		t.Fatal("closed by esc, typing")
	}
	press(m, "é")
	typed(m, "round")
	v := screen(m)
	_, py, _, height := m.peekBox()
	if box := lineOf(strings.Split(v, "\n"), glyphs.Search+"  round"); box <= py || box >= py+height-1 {
		t.Errorf("its box not in its frame (%d):\n%s", box, v)
	}
	press(m, "enter")
	m.View()
	total := len(p.search.Hits)
	if total < 8 || p.search.At != 0 {
		t.Fatalf("on %d of %d", p.search.At, total)
	}
	files := map[string]bool{}
	for i := range total {
		v := m.View()
		if p.search.At != i || len(p.search.Hits) != total {
			t.Fatalf("n: %d of %d, not %d of %d", p.search.At, len(p.search.Hits), i, total)
		}
		if strings.Contains(v, ui.FoldMark) {
			t.Fatal("a mark shown")
		}
		files[p.search.Hits[i].File] = true
		if last := ansi.Strip(v[strings.LastIndex(v, "\n")+1:]); !strings.Contains(last, "round "+itoa(i+1)+"/"+itoa(total)) || ui.Width(last) > m.width {
			t.Errorf("not told: %q", last)
		}
		press(m, "n")
	}
	if len(files) < 4 {
		t.Errorf("files gone through: %v", files)
	}
	if m.search.Query != "clamp" || m.search.At != at || len(m.search.Hits) != n || m.scroll != scroll {
		t.Errorf("deck's changed under it: %q, %d of %d, at %d", m.search.Query, m.search.At, len(m.search.Hits), m.scroll)
	}
	press(m, "esc")
	if m.View(); m.peekShown() == nil || p.search.Query != "" {
		t.Fatal("esc: not its search alone cleared")
	}
	press(m, "esc")
	if m.View(); m.peekShown() != nil || m.search.Query != "clamp" {
		t.Errorf("esc: not back to deck, its search kept: %q", m.search.Query)
	}
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	press(m, "é", "enter")
	if m.View(); m.peekShown().search.Query != "clamp" {
		t.Errorf("the last one: %q", m.peekShown().search.Query)
	}
}

// Opened while deck's search is typed: that search kept, typed no more.
func TestPeekOverTyping(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 44)
	pickKey(t, m, "linear:INV-31")
	press(m, "é")
	typed(m, "clamp")
	drain(m, m.openPeek("https://github.com/acme/api/pull/4127"))
	m.View()
	if m.search.Typing || m.search.Query != "clamp" || ui.CursorAt.Load() != nil {
		t.Errorf("typed still under it: %v, %q", m.search.Typing, m.search.Query)
	}
}

// The peek's search reads its Agent tab all through, not deck's.
func TestPeekSearchAgent(t *testing.T) {
	m := searchModel(t, 5)
	key := m.selected().Key
	session := m.selected().Session
	m.detailFull = false
	resize(m, 160, 44)
	pickKey(t, m, "linear:INV-31")
	drain(m, m.openPeek("https://github.com/"+strings.Replace(strings.TrimPrefix(key, "pr:"), "#", "/pull/", 1)))
	p := m.peekShown()
	p.tab, p.tabRow = tabAgent, key
	if got := m.searchersOf(session); len(got) != 0 {
		t.Errorf("searched by %d, none typed", len(got))
	}
	press(m, "é")
	typed(m, "needle")
	press(m, "enter")
	m.View()
	if len(p.search.Hits) != 1 || p.search.At != 0 {
		t.Errorf("on %d of %d", p.search.At, len(p.search.Hits))
	}
	if got := m.searchersOf(session); len(got) != 1 || got[0] != &p.search {
		t.Errorf("searched by %v", got)
	}
}

func TestDemoSearch(t *testing.T) {
	m := newDemo("")
	resize(m, 160, 44)
	pickKey(t, m, "pr:acme/api#4127")
	drain(m, m.fetchDetails())
	showTab(m, tabDiff)
	drain(m, m.fetchDetails())
	m.View()
	press(m, "h")
	m.View()
	press(m, "é")
	typed(m, "round")
	press(m, "enter")
	if m.View(); len(m.search.Hits) < 8 || m.search.noisy != 1 {
		t.Errorf("%d found, %d in noise", len(m.search.Hits), m.search.noisy)
	}
	press(m, "é")
	typed(m, "2k rows")
	press(m, "enter")
	if m.View(); len(m.search.Hits) != 1 || m.search.open != "t2" {
		t.Errorf("its resolved thread: %d found, %q unfolded", len(m.search.Hits), m.search.open)
	}
}

func TestCommentAnchor(t *testing.T) {
	const pr = "https://github.com/acme/api/pull/7"
	for url, want := range map[string]string{
		pr + "#discussion_r12":      "discussion_r12",
		pr + "/files#r12":           "discussion_r12",
		pr + "#issuecomment-3":      "issuecomment-3",
		pr + "#pullrequestreview-4": "pullrequestreview-4",
		pr:                          "",
		pr + "/files#diff-0a1bR12":  "",
		pr + "#issue-comment-box":   "",
		"https://linear.app/acme/issue/INV-31/credit#comment-0a1b2c3d": "comment-0a1b2c3d",
	} {
		if got := commentAnchor(url); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
}

// A comment's link peeks at the Activity tab, scrolled to it, whatever
// its kind; a folded one unfolded. A key scrolls away from it.
func TestPeekComment(t *testing.T) {
	const pr = "https://github.com/acme/api/pull/4127"
	setup := func(t *testing.T) *model {
		m, _ := demoModel(t)
		resize(m, 160, 24)
		pickKey(t, m, "linear:INV-31")
		d := m.details["pr:acme/api#4127"]
		d.Threads[1].URL = pr + "#discussion_r3"
		d.Threads[1].Comments = []pullrequest.Comment{{ID: "k4", URL: pr + "#discussion_r4", Author: "bob", Body: "In batches of 500 now", At: m.now}}
		d.Hidden = []pullrequest.Review{{ID: "h1", URL: pr + "#issuecomment-9", Author: "dave", Body: "First line\n\nThe hidden rest", Hidden: "outdated", At: m.now.Add(-90 * time.Hour)}}
		for i := range 20 {
			d.Comments = append(d.Comments, pullrequest.Comment{ID: "z" + itoa(i), Author: "dave", Body: "Filler " + itoa(i), At: m.now.Add(-time.Minute)})
		}
		tk := m.tickets["INV-31"]
		tk.Comments = append(tk.Comments, ticketComment{ID: "0a1b2c3d-1111", Body: "Clamp it at zero", CreatedAt: m.now.Add(-time.Hour)})
		for i := range 20 {
			tk.Comments = append(tk.Comments, ticketComment{ID: "f" + itoa(i), Body: "Filler " + itoa(i), CreatedAt: m.now.Add(-time.Minute)})
		}
		return m
	}
	for url, want := range map[string]string{
		pr + "#discussion_r1":       "Shouldn't this live",
		pr + "/files#r2":            "Fair: moving it",
		pr + "#discussion_r4":       "In batches of 500 now",
		pr + "#issuecomment-1":      "Deploying this needs",
		pr + "#issuecomment-9":      "The hidden rest",
		pr + "#pullrequestreview-1": "Rounding belongs to the currency",
		"https://linear.app/acme/issue/INV-31/credit#comment-0a1b2c3d": "Clamp it at zero",
	} {
		t.Run(url, func(t *testing.T) {
			m := setup(t)
			drain(m, m.openPeek(url))
			if v := screen(m); m.peekShown().tab != tabActivity || !strings.Contains(v, want) {
				t.Fatalf("tab %d, not at %q:\n%s", m.peekShown().tab, want, v)
			}
			press(m, "G")
			if v := screen(m); strings.Contains(v, want) || !strings.Contains(v, "Filler 19") {
				t.Errorf("G: still held at it:\n%s", v)
			}
		})
	}
}

// Not in the details kept: fetched again, fresh as they are; still not
// there: told.
func TestPeekCommentFetched(t *testing.T) {
	const pr = "https://github.com/acme/web/pull/77"
	m, s := demoModel(t)
	resize(m, 160, 40)
	s.replies["github_pr_details"] = `{"conversation":[]}`
	drain(m, m.openPeek(pr))
	m.View()
	press(m, "esc")
	n := s.times("github_pr_details acme/web 77")
	s.replies["github_pr_details"] = `{"conversation":[{"id":"n1","author":"dana","body":"Just said","at":"2026-01-02T10:00:00Z","url":"` + pr + `#issuecomment-5"}]}`
	drain(m, m.openPeek(pr+"#issuecomment-5"))
	if v := screen(m); s.times("github_pr_details acme/web 77") != n+1 || !strings.Contains(v, "Just said") || strings.Contains(v, "isn't there") {
		t.Fatalf("fetched %d times (was %d):\n%s", s.times("github_pr_details acme/web 77"), n, v)
	}
	press(m, "esc")
	drain(m, m.openPeek(pr+"#issuecomment-6"))
	if v := screen(m); !strings.Contains(v, "The comment linked isn't there") {
		t.Errorf("not told:\n%s", v)
	}
}
