package main

import (
	"deck/board"
	"deck/diff"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"deck/work"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// freshDiff: of linesDiff's code, its last line alone
const freshDiff = "diff --git a/a.rb b/a.rb\n--- a/a.rb\n+++ b/a.rb\n@@ -10,2 +10,3 @@\n ten\n+onze\n twelve\n"

func unseenCode(c *work.Code) { c.Seen = "" }

// localLines: of linesDiff's code, its second hunk not pushed
func localLines(c *work.Code) {
	c.Local = map[string]work.FileHunks{"a.rb": {From: "a.rb", Hunks: []work.Hunk{{Old: 10, OldN: 0, New: 11, NewN: 1}}}}
	c.Pushed = map[string]work.FileHunks{"a.rb": {From: "a.rb", Hunks: []work.Hunk{{Old: 2, OldN: 1, New: 2, NewN: 1}}}}
}

func at(old, oldN, new, newN int) work.Hunk {
	return work.Hunk{Old: old, OldN: oldN, New: new, NewN: newN}
}

func recode(m *model, s *stubs, out string) {
	s.replies["work_code"] = out
	m.diffs[workKey(m.codeDir(m.selected()))].stale()
	drain(m, m.fetchDetails())
}

// Unseen in the Code tab's place, under its name while there's any; 3 to the other and back;
// space on either: all of it seen
func TestCodeFlips(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, linesDiff, freshDiff)
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabNew}) {
		t.Fatalf("tabs %v", got)
	}
	press(m, "3")
	if v := screen(m); m.shownTab() != tabNew || !strings.Contains(v, " Code │") || !strings.Contains(v, "onze") || strings.Contains(v, "deux") {
		t.Fatalf("on %d:\n%s", m.shownTab(), v)
	}
	press(m, "3")
	if v := screen(m); m.shownTab() != tabDiff || strings.Contains(v, gUnseen+" Code") || !strings.Contains(v, " Code │"+m.codeCount(r, tabDiff)) || !strings.Contains(v, glyphs.CapRight+ui.PillCount(1)+glyphs.CapRight) || !strings.Contains(v, "deux") {
		t.Fatalf("3 again, on %d:\n%s", m.shownTab(), v)
	}
	recode(m, s, codeReply(linesDiff, freshDiff))
	if m.shownTab() != tabDiff {
		t.Error("fetched again: Unseen put under me")
	}
	press(m, "3")
	m.Update(pressed(" "))
	if m.shownTab() != tabDiff || m.codeUnseen(r) || strings.Contains(screen(m), gUnseen+" Code") || strings.Contains(screen(m), glyphs.CapRight+ui.PillCount(1)+glyphs.CapRight) {
		t.Errorf("space: not seen at once, on %d", m.shownTab())
	}
}

func pressed(k string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)} }

func TestCodeMarked(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, linesDiff, freshDiff)
	showTab(m, tabNew)
	s.replies["work_mark"] = "s2\n"
	press(m, " ")
	if got := s.lastOf("work_mark"); got != "work_mark /w branch:b t1 b1" {
		t.Errorf("marked %q", got)
	}
	if d := m.wholeOf(r); d.code.Seen != "s2" || d.fresh != nil {
		t.Errorf("%+v", d.code)
	}
	n := len(s.calls("work_mark"))
	press(m, " ")
	if len(s.calls("work_mark")) != n || !strings.Contains(m.note, "Nothing new") {
		t.Errorf("again: told %q", m.note)
	}
	recode(m, s, codeReply(linesDiff, freshDiff))
	s.replies["work_mark"] = "!disk full"
	press(m, " ")
	if m.newOf(r) == nil || !m.codeUnseen(r) || !strings.Contains(s.last(s.failed), "disk full") {
		t.Errorf("not marked: still told seen, %q", s.last(s.failed))
	}
}

// Asked before space, landing after: told from the older mark, so not new
// again. Written to meanwhile: asked again
func TestCodeMarkedMeanwhile(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, linesDiff, freshDiff)
	showTab(m, tabNew)
	key := workKey(r.Dir)
	marking := m.seeCode(r)
	late, _ := parsedCode(codeReply(linesDiff, freshDiff, func(c *work.Code) { c.Tree = "t2" }))
	m.fetching[key] = true
	m.gotDiff(diffMsg{key: key, d: late})
	if m.newOf(r) != nil {
		t.Error("new again")
	}
	if m.fetchWork() != nil {
		t.Error("asked again before it's marked")
	}
	s.replies["work_code"] = codeReply(linesDiff, freshDiff, func(c *work.Code) { c.Tree = "t2" })
	drain(m, marking)
	if m.newOf(r) == nil {
		t.Error("what was written since: not asked again")
	}
}

// Never seen: seen once its tab shows it, not before; failing, not tried again
func TestCodeNeverSeen(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, linesDiff, "")
	recode(m, s, codeReply(linesDiff, "", unseenCode))
	drain(m, m.fetchDetails())
	if m.shownTab() == tabDiff || len(s.calls("work_mark")) != 0 {
		t.Fatalf("on %d: marked before it's shown", m.shownTab())
	}
	s.replies["work_mark"] = "!disk full"
	showTab(m, tabDiff)
	drain(m, m.fetchDetails())
	drain(m, m.fetchDetails())
	if n := len(s.calls("work_mark")); n != 1 || !m.codeUnseen(r) {
		t.Errorf("failing: tried %d times", n)
	}
	s.replies["work_mark"] = "s1"
	recode(m, s, codeReply(linesDiff, "", unseenCode, func(c *work.Code) { c.Tree = "t2" }))
	drain(m, m.fetchDetails())
	if got := s.lastOf("work_mark"); m.codeUnseen(r) || got != "work_mark /w branch:b t2 b1" {
		t.Errorf("shown: not seen, %q", got)
	}
	if v := screen(m); strings.Contains(v, gUnseen+" Code") {
		t.Errorf("told new:\n%s", v)
	}
	recode(m, s, codeReply("", "", unseenCode))
	if m.codeUnseen(r) || m.codeShown(r) {
		t.Error("no code: told new")
	}
}

// space acts on the tab shown alone
func TestCodeSeenAlone(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	r.Dir = t.TempDir()
	s.replies["work_code"] = codeReply(linesDiff, freshDiff)
	drain(m, m.fetchDetails())
	seen := m.seen[r.Key]
	m.seen[r.Key] = seenMark{time.Unix(1, 0), "1"}
	was := m.seen[r.Key]
	showTab(m, tabNew)
	press(m, " ")
	if m.newOf(r) != nil || m.seen[r.Key] != was {
		t.Errorf("on New: its code %v, its news %v (was %v, first %v)", m.newOf(r) != nil, m.seen[r.Key], was, seen)
	}
	recode(m, s, codeReply(linesDiff, freshDiff))
	showTab(m, tabActivity)
	press(m, " ")
	if m.newOf(r) == nil || m.seen[r.Key] == was {
		t.Errorf("on Activity: its code %v, its news %v", m.newOf(r) != nil, m.seen[r.Key])
	}
}

func TestLocalLines(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	for _, width := range []int{150, 260} {
		m, s := demoModel(t)
		resize(m, width, 50)
		r := localWork(t, m, s, linesDiff, "")
		recode(m, s, codeReply(linesDiff, "", localLines))
		showTab(m, tabDiff)
		if width > 200 {
			press(m, "tab")
		}
		v := m.View()
		for _, l := range strings.Split(v, "\n") {
			if thick := strings.Contains(l, theme.Yellow.Render("┃")); thick != strings.Contains(ansi.Strip(l), "onze") {
				t.Errorf("%d wide, marked local %v: %q", width, thick, ansi.Strip(l))
			}
		}
		if !strings.Contains(ansi.Strip(v), "1 local · +2 −1") {
			t.Errorf("not counted:\n%s", ansi.Strip(v))
		}
		if f := m.wholeOf(r).Files[0]; f.Local != 1 {
			t.Errorf("%+v", f)
		}
	}
	d, _ := parsedCode(codeReply(linesDiff, "", func(c *work.Code) { // never pushed: a removed line too
		c.Local = map[string]work.FileHunks{"a.rb": {From: "a.rb", Hunks: []work.Hunk{at(2, 1, 2, 1), at(10, 0, 11, 1)}}}
	}))
	if d.Files[0].Local != 3 {
		t.Errorf("all local: %d", d.Files[0].Local)
	}
}

func TestMovedLine(t *testing.T) {
	hunks := []work.Hunk{at(2, 0, 3, 2), at(5, 2, 8, 1), at(9, 1, 10, 0)} // two added after 2, 5-6 now one, 9 gone
	for from, to := range map[int]int{1: 1, 2: 2, 3: 5, 4: 6, 5: 0, 6: 0, 7: 8 + 0, 8: 9, 9: 0, 10: 10} {
		got, ok := movedLine(hunks, from, false)
		if from == 7 || from == 8 { // two added, one gone
			to = from + 1
		}
		if ok != (to > 0) || ok && got != to {
			t.Errorf("%d: %d %v, want %d", from, got, ok, to)
			continue
		}
		if back, ok2 := movedLine(hunks, got, true); ok && (from < 7 && (!ok2 || back != from)) {
			t.Errorf("%d there and back: %d %v", from, back, ok2)
		}
	}
	for _, n := range []int{3, 4, 8} {
		if got, ok := movedLine(hunks, n, true); ok && n != 8 {
			t.Errorf("%d, added here: %d", n, got)
		}
	}
}

// GitHub's threads follow the lines they're on through what's changed here;
// theirs changed: outdated
func TestPlacedThreads(t *testing.T) {
	d := &rowDiff{code: work.Code{SameBase: true, Local: map[string]work.FileHunks{
		"new.rb": {From: "old.rb", Hunks: []work.Hunk{at(1, 0, 2, 3), at(8, 1, 11, 1)}}}}}
	in := []pullrequest.Thread{
		{ID: "moved", Path: "old.rb", Line: 5, Start: 4, Side: "RIGHT"},
		{ID: "changed", Path: "old.rb", Line: 8, Side: "RIGHT"},
		{ID: "old code", Path: "old.rb", Line: 8, Side: "LEFT"},
		{ID: "file", Path: "old.rb"},
		{ID: "elsewhere", Path: "x.rb", Line: 8, Side: "RIGHT"},
	}
	told := func(ts []thread) string {
		var out []string
		for _, t := range ts {
			s := t.ID + " " + t.Path + ":" + itoa(t.Start) + "-" + itoa(t.Line)
			if t.Outdated {
				s = t.ID + " outdated"
			}
			out = append(out, s)
		}
		return strings.Join(out, ", ")
	}
	if got, want := told(placed(unfolded(in, ""), d, true, false)), "moved new.rb:7-8, changed outdated, old code new.rb:0-8, file new.rb:0-0, elsewhere x.rb:0-8"; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if got := placed(unfolded(in, ""), d, true, true); !got[2].Outdated {
		t.Error("on what's new: the pull request's old code there")
	}
	d.code.SameBase = false
	if got := placed(unfolded(in, ""), d, true, false); !got[2].Outdated || in[0].Line != 5 {
		t.Error("another base: its old lines kept, or GitHub's own changed")
	}
}

// prCheckout: my pull request, checked out here, full screen on its Code tab
func prCheckout(t *testing.T, with ...func(*work.Code)) (*model, *stubs, *board.Row) {
	t.Helper()
	m, s := demoModel(t)
	resize(m, 150, 40)
	s.replies["github_pr_head_oid"] = "abc123"
	s.replies["github_pr_diff"] = strings.Replace(linesDiff, "@@ -10,2 +10,3 @@\n ten\n+onze\n twelve\n", "", 1)
	s.replies["work_code"] = codeReply(linesDiff, "", with...)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	r.Dir, r.Branch = t.TempDir(), "me/x"
	m.details[detailKey(r)] = &detail{fetched: fetched{static: true}, Details: pullrequest.Details{Threads: []pullrequest.Thread{
		{ID: "t1", Path: "a.rb", Line: 3, Side: "RIGHT", Author: "bob", Body: "Why three?", Comment: "c1", At: m.now}}}}
	drain(m, m.fetchDetails())
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	return m, s, r
}

func TestCodeOfMyPR(t *testing.T) {
	m, s, r := prCheckout(t, localLines)
	if got := s.lastOf("work_code"); got != "work_code "+r.Dir+" branch:me/x "+r.Base+" abc123" {
		t.Errorf("asked %q", got)
	}
	if v := screen(m); !strings.Contains(v, "onze") || !strings.Contains(v, "1 local") || !strings.Contains(v, "Why three?") {
		t.Fatalf("not its checkout's:\n%s", v)
	}
	// Behind it: GitHub's, and said
	recode(m, s, codeReply("", "", func(c *work.Code) { c.Behind = true }))
	v := screen(m)
	if !strings.Contains(v, "deux") || strings.Contains(v, "onze") || !strings.Contains(v, "its checkout here is behind") {
		t.Errorf("behind:\n%s", v)
	}
	drawn(m, "c")
	if m.lineOn() || !strings.Contains(m.note, "behind") {
		t.Errorf("a note on code not there: %q", m.note)
	}
	// Someone else's: GitHub's, till I change something there
	r.Group = board.Review
	recode(m, s, codeReply(linesDiff, ""))
	if m.checkedOut(r) != nil {
		t.Error("someone else's, nothing of mine there: its checkout's")
	}
	recode(m, s, codeReply(linesDiff, "", localLines))
	if m.checkedOut(r) == nil {
		t.Error("someone else's, changed here: not shown")
	}
}

// git failing: GitHub's diff, not asked again at once
func TestCodeOfMyPRFails(t *testing.T) {
	m, s, _ := prCheckout(t)
	n := len(s.calls("work_code"))
	recode(m, s, "!not a git repository")
	if got := len(s.calls("work_code")) - n; got != 1 {
		t.Errorf("asked %d times", got)
	}
	m.diffs = map[string]*rowDiff{}
	drain(m, m.fetchDetails())
	if v := screen(m); !strings.Contains(v, "deux") || len(s.calls("work_code"))-n > 3 {
		t.Errorf("asked %d times:\n%s", len(s.calls("work_code"))-n, v)
	}
}

// c, its agent; C, GitHub: each its glyph and bar, both on one diff. Not
// pushed: GitHub can't have it
func TestLinesTo(t *testing.T) {
	m, s, r := prCheckout(t, localLines)
	bottom := func() string { l := strings.Split(screen(m), "\n"); return l[len(l)-1] }
	drawn(m, "c")
	if !m.lineOn() || !m.lines.agent || !strings.Contains(bottom(), glyphs.ModeLines+" "+gAgents) {
		t.Fatalf("c: %+v, %q", m.lines, bottom())
	}
	noteOn(t, m, 2, "Say two")
	if len(m.workNotes[m.notesKey(r)]) != 1 || s.lastOf("github_draft_comment") != "" {
		t.Fatal("c: not a note")
	}
	drawn(m, "esc", "C")
	if !m.lineOn() || m.lines.agent || !strings.Contains(bottom(), glyphs.ModeLines+" "+glyphs.GitHub) {
		t.Fatalf("C: %+v, %q", m.lines, bottom())
	}
	for m.paneCodes[m.lines.at].Right.Num != 11 || m.lines.stop != "" {
		drawn(m, "j")
	}
	drawn(m, "c")
	if m.ask != nil || !strings.Contains(m.note, "Not pushed yet") {
		t.Errorf("a local line: %v, %q", m.ask != nil, m.note)
	}
	for m.paneCodes[m.lines.at].Right.Num != 2 || m.lines.stop != "" {
		drawn(m, "k")
	}
	drawn(m, "c")
	if v := screen(m); m.ask == nil || !strings.Contains(v, "┆ "+glyphs.GitHub+"  a comment, in markdown") {
		t.Fatalf("no box:\n%s", v)
	}
	typed(m, "For them")
	drawn(m, "enter")
	if got := s.lastOf("github_draft_comment"); got != "github_draft_comment acme/api 4127 abc123 a.rb RIGHT  2 For them" {
		t.Errorf("posted %q", got)
	}
	wantIn(t, screen(m), gAgents+" not sent", "Say two", "For them", glyphs.GitHub+" open · bob")
}

// GitHub's numbers, not the checkout's; and what isn't in its diff refused
func TestOnGitHub(t *testing.T) {
	m, _, r := prCheckout(t, func(c *work.Code) {
		c.Local = map[string]work.FileHunks{"a.rb": {From: "a.rb", Hunks: []work.Hunk{{Old: 0, OldN: 0, New: 1, NewN: 1}}}}
		c.Pushed = map[string]work.FileHunks{"a.rb": {From: "a.rb", Hunks: []work.Hunk{{Old: 2, OldN: 1, New: 2, NewN: 1}}}}
	})
	on := func(tab int, l diff.Ref) string {
		_, _, l, why := m.onGitHub(r, tab, "a.rb", l, l)
		if why != "" {
			return why
		}
		return l.Side + itoa(l.Num)
	}
	for _, c := range []struct {
		tab  int
		l    diff.Ref
		want string
	}{{tabDiff, diff.Ref{Side: "RIGHT", Num: 3}, "RIGHT2"}, {tabDiff, diff.Ref{Side: "RIGHT", Num: 1}, "Not pushed"}, {tabDiff, diff.Ref{Side: "LEFT", Num: 2}, "LEFT2"},
		{tabDiff, diff.Ref{Side: "LEFT", Num: 3}, "Not pushed"}, {tabDiff, diff.Ref{Side: "RIGHT", Num: 12}, "Not in the pull request's diff"},
		{tabNew, diff.Ref{Side: "LEFT", Num: 2}, "Code as I last saw it"}, {tabDiff, diff.Ref{}, "0"}} {
		if got := on(c.tab, c.l); !strings.HasPrefix(got, c.want) {
			t.Errorf("%+v: %q, want %q", c, got, c.want)
		}
	}
	if _, _, _, why := m.onGitHub(r, tabDiff, "other.rb", diff.Ref{}, diff.Ref{}); !strings.HasPrefix(why, "Not pushed") {
		t.Errorf("a file not there: %q", why)
	}
}

func TestLinesToWhom(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 150, 40)
	s.replies["github_pr_diff"] = linesDiff
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	drawn(m, "c")
	if m.lineOn() || !strings.Contains(m.note, "Checked out nowhere") {
		t.Errorf("mine, checked out nowhere: %q", m.note)
	}
	drawn(m, "C")
	if !m.lineOn() || m.lines.agent {
		t.Error("mine: C, not GitHub")
	}
	drawn(m, "esc")
	r.Group = board.Review
	for _, k := range []string{"c", "C"} {
		drawn(m, k)
		if !m.lineOn() || m.lines.agent {
			t.Errorf("someone else's: %s, not GitHub", k)
		}
		drawn(m, "esc")
	}
	m, _ = notesModel(t, "1")
	drawn(m, "C")
	if m.lineOn() || !strings.Contains(m.note, "No pull request") {
		t.Errorf("local work: C: %q", m.note)
	}
}

// The bar alone in its color: magenta, the agent; cyan, GitHub
func TestThreadBars(t *testing.T) {
	for name, c := range map[string]struct {
		t    thread
		want lipgloss.Style
	}{"a note": {thread{note: 1}, theme.Magenta}, "sent": {thread{note: 1, noteSent: true}, theme.Dim}, "its box": {thread{markOnly: true, toAgent: true}, theme.Magenta},
		"a thread": {thread{}, theme.Cyan}, "a draft": {thread{Thread: pullrequest.Thread{Draft: true}}, theme.Cyan}, "resolved": {thread{Thread: pullrequest.Thread{Resolved: true}}, theme.Dim}} {
		if got := threadBar(c.t); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A note on what's new is on all its code too; once that's seen, there alone.
// Sent: what I read is seen
func TestNotesOnNew(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 150, 40)
	s.replies["agent_free"] = ""
	r := localWork(t, m, s, linesDiff, freshDiff)
	showTab(m, tabNew)
	press(m, "tab")
	_ = m.View()
	noteOn(t, m, 1, "Why onze?")
	for _, tab := range []int{tabNew, tabDiff} {
		if n := m.noteThreads(r, tab); len(n) != 1 || n[0].Line != 11 {
			t.Errorf("tab %d: %+v", tab, n)
		}
	}
	recode(m, s, codeReply(linesDiff, ""))
	if n := got(m); len(n) != 1 || n[0].fresh || n[0].outdated || n[0].last != (diff.Ref{Side: "RIGHT", Num: 11}) {
		t.Fatalf("seen since: %+v", n)
	}
	recode(m, s, codeReply(linesDiff, freshDiff))
	drain(m, m.sendNotes(r))
	press(m, "enter")
	if sent := s.lastOf("agent_prompt"); !strings.Contains(sent, "Why onze?") || s.lastOf("work_mark") != "work_mark /w branch:b t1 b1" || m.newOf(r) != nil {
		t.Errorf("sent %q, marked %q", sent, s.lastOf("work_mark"))
	}
}

func TestNotesNotSentUnseen(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 150, 40)
	r := localWork(t, m, s, linesDiff, freshDiff)
	s.replies["agent_free"] = "!asking"
	showTab(m, tabNew)
	press(m, "tab")
	_ = m.View()
	noteOn(t, m, 1, "Why onze?")
	drain(m, m.sendNotes(r))
	press(m, "enter")
	if s.lastOf("work_mark") != "" || m.newOf(r) == nil {
		t.Error("not sent: seen all the same")
	}
}

// Someone else's: what's new told from my clone, once per commit; a review
// submitted: seen
func TestNewOnReview(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	s.replies["github_pr_head_oid"], s.replies["github_pr_diff"] = "abc123", linesDiff
	s.replies["pr_code"] = codeReply("", freshDiff)
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	r.Group = board.Review
	drain(m, m.fetchDetails())
	showTab(m, tabDiff)
	if want := "pr_code acme/api 4127 pull:acme/api#4127 " + r.Base + " abc123"; !slices.Equal(s.codes, []string{want}) {
		t.Fatalf("asked %q, want %q once", s.codes, want)
	}
	m.now = m.now.Add(time.Hour)
	drain(m, m.fetchDetails())
	if len(s.codes) != 1 {
		t.Errorf("not pushed to: asked again %q", s.codes)
	}
	if v := screen(m); m.shownTab() != tabNew || !strings.Contains(v, "onze") || strings.Contains(v, "deux") {
		t.Errorf("on %d:\n%s", m.shownTab(), v)
	}
	drain(m, m.postReview(r, r, "APPROVE", "", "abc123"))
	if s.lastOf("work_mark") == "" || m.newOf(r) != nil {
		t.Errorf("reviewed: not seen: %q", s.called)
	}
	r.Stage = board.StQueued
	if m.codeUnseen(r) {
		t.Error("on its way out: still told new")
	}
}

func TestNoClone(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	s.replies["github_pr_head_oid"], s.replies["github_pr_diff"] = "abc123", linesDiff
	s.replies["pr_code"] = "!no clone of acme/api in ~/dev or ~/git"
	pickKey(t, m, "pr:acme/api#4127")
	r := m.selected()
	drain(m, m.fetchDetails())
	showTab(m, tabDiff)
	press(m, " ")
	if m.codeUnseen(r) || !strings.Contains(m.note, "no clone") || !strings.Contains(screen(m), "deux") {
		t.Errorf("told new %v, %q", m.codeUnseen(r), m.note)
	}
	n := len(s.codes)
	drain(m, m.fetchDetails())
	if len(s.codes) != n {
		t.Error("asked again at once")
	}
}

// A ticket's agent's checkout, all of it on a pull request: no Code tab
// repeating that one's; some of it local: there
func TestTicketCode(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	dir := t.TempDir()
	pr := &board.Row{Key: "pr:1", Group: board.Mine, Repo: "acme/api", Number: 1, Title: "first", Branch: "me/x-1", Dir: dir, At: dir}
	r := &board.Row{Key: "linear:X-1", Group: board.Mine, Ticket: &board.Ticket{ID: "X-1"}, Title: "own", Project: "X-1",
		Agent: "idle", Session: "s9", Dir: dir, Child: true, Parent: pr}
	pr.Lead = r
	m.rows = []*board.Row{r, pr}
	m.refilter()
	m.cursor = slices.Index(m.visible, r)
	onPR := func(c *work.Code) { c.OnPR = true }
	s.replies["work_code"] = codeReply(linesDiff, "")
	drain(m, m.fetchDetails())
	if m.selected() != r || !m.codeShown(r) {
		t.Fatalf("on none: tabs %v, called %q", m.tabOrder(r), s.called)
	}
	if got := s.lastOf("work_code"); got != "work_code "+dir+" branch:me/x-1   me/x-1" {
		t.Errorf("asked %q", got)
	}
	recode(m, s, codeReply(linesDiff, "", onPR))
	if m.codeShown(r) || !slices.Contains(m.tabOrder(pr), tabDiff) {
		t.Errorf("on its pull request: tabs %v, the pull request's %v", m.tabOrder(r), m.tabOrder(pr))
	}
	recode(m, s, codeReply(linesDiff, "", onPR, localLines))
	if !m.codeShown(r) {
		t.Error("some not pushed: no Code tab")
	}
}

// A pull request's row, its agent in a checkout under it: that one's code
func TestCodeDir(t *testing.T) {
	m, _ := demoModel(t)
	pick(t, m, "#4127")
	pr := m.selected()
	pr.Session = "7"
	dir := t.TempDir()
	m.rows = append(m.rows, &board.Row{Key: "work:" + dir, Child: true, Parent: pr, Dir: dir, Session: "7"},
		&board.Row{Key: "work:other", Child: true, Parent: pr, Dir: t.TempDir()})
	if m.codeDir(pr) != dir || m.prIn(dir) != pr {
		t.Fatalf("its checkout: %q", m.codeDir(pr))
	}
	other := m.rows[len(m.rows)-1]
	m.refilter()
	if m.cursor = slices.Index(m.visible, other); m.cursor < 0 || m.prIn(other.Dir) != pr {
		t.Errorf("another checkout of it, on its row (%d): not of it", m.cursor)
	}
}

// A file written there: fetched again at once, not past diffFresh
func TestCodeWatched(t *testing.T) {
	m, s := demoModel(t)
	sent := make(chan tea.Msg, 10)
	codeWatch.send = func(msg tea.Msg) { sent <- msg }
	t.Cleanup(func() {
		codeWatch.Lock()
		if codeWatch.stop != nil {
			codeWatch.stop()
		}
		codeWatch.key, codeWatch.dirs, codeWatch.stop, codeWatch.send = "", nil, nil, nil
		codeWatch.Unlock()
	})
	resize(m, 160, 50)
	s.replies["work_code"] = codeReply(sampleDiff, "")
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	models := filepath.Join(r.Dir, "app", "models")
	if err := os.MkdirAll(models, 0o755); err != nil {
		t.Fatal(err)
	}
	drain(m, m.fetchDetails())
	showTab(m, tabDiff)
	if _, dirs := m.watchedDirs(); !slices.Equal(dirs, []string{r.Dir, models, filepath.Join(r.Dir, "spec")}) || !slices.Equal(codeWatch.dirs, dirs) {
		t.Fatalf("watched %q, want its root, app/models, spec", codeWatch.dirs)
	}
	time.Sleep(50 * time.Millisecond) // its watcher up
	putFile(t, filepath.Join(models, "invoice.rb"), "x")
	var msg tea.Msg
	select {
	case msg = <-sent:
	case <-time.After(2 * time.Second):
		t.Fatal("a file written, nothing told")
	}
	s.replies["work_code"] = codeReply(strings.ReplaceAll(sampleDiff, "invoice.rb", "receipt.rb"), "")
	_, cmd := m.Update(msg)
	drain(m, cmd)
	if v := screen(m); !strings.Contains(v, "receipt.rb") {
		t.Errorf("not its change:\n%s", v)
	}
	pick(t, m, "#4127")
	resize(m, 160, 50) // a message: watched as shown
	if codeWatch.key == workKey(r.Dir) {
		t.Errorf("another row, its checkout still watched: %q", codeWatch.dirs)
	}
}

// On a real repository, git's own answers: new till seen, whether it's
// committed and pushed or not; local till pushed
func TestCodeForReal(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	h := t.TempDir()
	dir := filepath.Join(h, "w")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	_ = os.MkdirAll(dir, 0o755)
	git("init", "-q", "--bare", "-b", "main", filepath.Join(h, "origin.git"))
	git("init", "-q", "-b", "main")
	git("remote", "add", "origin", filepath.Join(h, "origin.git"))
	putFile(t, filepath.Join(dir, "a.rb"), "one\n")
	git("add", "-A")
	git("commit", "-qm", "base")
	git("push", "-q", "origin", "main")
	git("remote", "set-head", "origin", "main")
	git("checkout", "-qb", "feat")
	stub := m.sh
	m.sh = func(fn string, a ...string) (string, error) {
		if fn != "work_code" && fn != "work_mark" {
			return stub(fn, a...)
		}
		return native[fn](args{ctx: t.Context(), list: a})
	}
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", dir
	// drain gives up on what takes over 100ms: git, on a busy machine
	fetch := func() {
		t.Helper()
		if d := m.diffs[workKey(dir)]; d != nil {
			d.stale()
		}
		cmd := m.fetchWork()
		if cmd == nil {
			t.Fatal("not fetched")
		}
		m.Update(cmd())
	}
	see := func() {
		t.Helper()
		cmd := m.seeCode(r)
		if cmd == nil {
			t.Fatal("nothing to mark")
		}
		m.Update(cmd())
	}
	state := func(when, tabs string, local int) {
		t.Helper()
		fetch()
		var names []string
		for _, tab := range m.tabOrder(r) {
			side, _ := m.sideCount(r, tab)
			names = append(names, m.codeName(r)+side)
		}
		n := 0
		for _, f := range m.wholeOf(r).Files {
			n += f.Local
		}
		if got := strings.Join(names[1:], " "); got != tabs || n != local {
			t.Errorf("%s: tabs %q, %d local, want %q, %d", when, got, n, tabs, local)
		}
	}
	state("no change", "", 0)
	putFile(t, filepath.Join(dir, "new.rb"), "x\ny\n")
	state("a file untracked", "Code"+ui.PillCount(1), 2)
	see()
	state("seen", "Code"+ui.PillCount(1), 2)
	putFile(t, filepath.Join(dir, "a.rb"), "one\ntwo\n")
	state("changed since", "Code"+ui.PillCount(2)+ui.PillCount(1), 3)
	git("add", "-A")
	git("commit", "-qm", "all")
	state("committed", "Code"+ui.PillCount(2)+ui.PillCount(1), 3)
	git("push", "-q", "origin", "feat")
	state("pushed", "Code"+ui.PillCount(2)+ui.PillCount(1), 0)
	see()
	state("seen again", "Code"+ui.PillCount(2), 0)
	if len(s.failed) > 0 {
		t.Errorf("%q", s.failed)
	}
}

// Written to all the while: read again once a while, not back to back; the
// last change never missed
func TestCodeWatchedSpaced(t *testing.T) {
	m, s := demoModel(t)
	r := localWork(t, m, s, sampleDiff, "")
	key := workKey(r.Dir)
	change := codeChangedMsg{key: key}
	if s.lastOf("work_code") == "" {
		t.Fatal("not read at first")
	}
	m.codeNext = nil
	if m.gotCodeChanged(change) == nil || !m.fetching[key] {
		t.Fatal("a change: not read at once")
	}
	if m.gotCodeChanged(change) == nil || m.gotCodeChanged(change) != nil {
		t.Error("changes as it's read: not put off as one")
	}
	m.Update(diffMsg{key: key, d: parseDiff(sampleDiff), took: time.Minute})
	m.codeLate = nil
	if m.gotCodeChanged(change) == nil || m.fetching[key] {
		t.Error("read again at once, though long to read")
	}
	if m.gotCodeChanged(change) != nil {
		t.Error("put off twice")
	}
	m.codeNext[key] = time.Now()
	if m.gotCodeChanged(codeChangedMsg{key: key, late: true}) == nil || !m.fetching[key] || m.codeLate[key] {
		t.Error("its time come: not read")
	}
}
