package main

import (
	"slices"
	"strings"
	"testing"

	"deck/board"
)

// latestDiff: of linesDiff's work, its last line alone uncommitted
const latestDiff = "diff --git a/a.rb b/a.rb\n--- a/a.rb\n+++ b/a.rb\n@@ -1,3 +1,3 @@\n one\n deux\n-trois\n+three\n"

func pendingNow(m *model, s *stubs, r *board.Row, out string) {
	s.replies["work_pending"] = out
	m.diffs[pendingKey(m.pendingDir(r))].stale()
	drain(m, m.fetchDetails())
}

// Right after the Agent tab once a commit's pending, no key its own; without
// one, the Pending tab is the same. All committed since: there
func TestUncommittedTab(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, linesDiff, "whole")
	pendingNow(m, s, r, "# base whole\n"+linesDiff+"# all uncommitted\n")
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabPending}) {
		t.Fatalf("no commit: tabs %v", got)
	}
	if !m.notesHere(r, tabPending) {
		t.Fatal("no commit: no notes on its Pending tab")
	}
	pendingNow(m, s, r, "# base whole\n"+linesDiff+"# uncommitted\n"+latestDiff)
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabUncommitted, tabPending}) {
		t.Fatalf("commits: tabs %v", got)
	}
	m.setTab(tabAgent)
	m.stepTab(1)
	press(m, "5", ")")
	v := screen(m)
	if strings.Contains(v, string(rune(0xF0CA8))) {
		t.Error("a key on its pill")
	}
	if m.shownTab() != tabUncommitted || !strings.Contains(v, "Uncommitted │ "+pickDigits[0].glyph) || !strings.Contains(v, "three") || strings.Contains(v, "onze") {
		t.Errorf("its Uncommitted tab (on %d):\n%s", m.shownTab(), v)
	}
	pendingNow(m, s, r, "# base whole\n"+linesDiff)
	if m.shownTab() != tabPending {
		t.Errorf("committed: on %d", m.shownTab())
	}
}

// A note there is on that diff alone; sent to the agent with the others. Its
// file committed: on the Pending tab then
func TestUncommittedNotes(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 150, 40)
	s.replies["agent_free"] = ""
	r := localWork(t, m, s, linesDiff, "whole")
	latest := "# base whole\n" + linesDiff + "# uncommitted\n" + latestDiff
	pendingNow(m, s, r, latest)
	showTab(m, tabUncommitted)
	press(m, "tab")
	_ = m.View()
	noteOn(t, m, 1, "Why deux?")
	if v := screen(m); !strings.Contains(v, gAnnotation+"  Why deux?") || m.unsentNotes(r) != 1 {
		t.Fatalf("not drawn:\n%s", v)
	}
	if n := m.noteThreads(r, tabPending); len(n) != 0 {
		t.Errorf("on the Pending tab too: %+v", n)
	}
	pendingNow(m, s, r, latest)
	if n := got(m); len(n) != 1 || n[0].outdated || !n[0].uncommitted {
		t.Fatalf("fetched again: %+v", n)
	}
	pendingNow(m, s, r, "# base whole\n"+linesDiff)
	if n := m.noteThreads(r, tabPending); len(n) != 1 || m.unsentNotes(r) != 1 {
		t.Fatalf("committed: %+v", got(m))
	}
	cmd := m.sendNotes(r)
	drain(m, cmd)
	press(m, "enter")
	if sent := s.last(s.called); !strings.HasPrefix(sent, "agent_prompt 1 A note on your changes:\n\na.rb:2\n") || !strings.Contains(sent, "Why deux?") {
		t.Errorf("sent %q", sent)
	}
}

// On a pull request's row: its checkout's, i there sending them to its agent.
// Its Code tab's lines: GitHub's comments still
func TestUncommittedNotesOfPR(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 150, 40)
	s.replies["agent_free"] = ""
	s.replies["work_pending"] = "# base pushed\n" + linesDiff + "# uncommitted\n" + latestDiff
	pick(t, m, "#4127")
	pr := m.selected()
	pr.Session = "7"
	dir := t.TempDir()
	m.rows = append(m.rows, &board.Row{Key: "work:" + dir, Child: true, Parent: pr, Dir: dir, Session: "7"})
	drain(m, m.fetchDetails())
	if m.notesHere(pr, tabDiff) || m.notesHere(pr, tabPending) || !m.notesHere(pr, tabUncommitted) {
		t.Fatalf("notes on Code %v, Pending %v, Uncommitted %v", m.notesHere(pr, tabDiff), m.notesHere(pr, tabPending), m.notesHere(pr, tabUncommitted))
	}
	showTab(m, tabUncommitted)
	press(m, "tab")
	_ = m.View()
	noteOn(t, m, 1, "Why deux?")
	drawn(m, "i")
	drawn(m, "enter")
	if sent := s.lastOf("agent_prompt"); !strings.HasPrefix(sent, "agent_prompt 7 A note on your changes:") || m.unsentNotes(pr) != 0 {
		t.Errorf("sent %q", sent)
	}
}
