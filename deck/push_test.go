package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/work"
)

func commitsOf(n int, what string) (out []work.Commit) {
	for i := range n {
		out = append(out, work.Commit{ID: fmt.Sprintf("abc%d", i), Subject: fmt.Sprintf("%s %d", what, i)})
	}
	return out
}

func TestPushWork(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "local:1")
	r := m.selected()
	r.Branch, r.Changed = "dark-mode-toggle", 0
	r.SetLevel(1)
	reply := func(p work.Push) {
		out, _ := json.Marshal(p)
		s.replies["work_to_push"] = string(out)
	}
	p := work.Push{Branch: "dark-mode-toggle", To: "origin/dark-mode-toggle", Tip: "t1"}

	reply(p)
	if press(m, "p"); m.confirm != nil || !strings.Contains(m.note, "nothing to push") {
		t.Errorf("nothing: told %q", m.note)
	}
	if got := s.lastOf("work_to_push"); got != "work_to_push /c/web dark-mode-toggle" {
		t.Errorf("asked %q", got)
	}

	p.Commits, p.Changed = commitsOf(12, "Commit"), 2
	reply(p)
	press(m, "p")
	v := screen(m)
	wantIn(t, v, "push 12 commits to origin/dark-mode-toggle", "abc0 Commit 0", "and 3 more", "A new branch on origin", "2 files not committed", "Push?")
	if strings.Contains(v, "Commit 9") || s.times("work_push") != 0 {
		t.Errorf("listed whole, or pushed unasked:\n%s", v)
	}
	press(m, "n")
	if s.times("work_push") != 0 {
		t.Fatal("pushed all the same")
	}

	long := strings.Repeat("subject ", 8) + "72 long."
	p.Commits = []work.Commit{{ID: "f6318b44", Subject: long}, {ID: "f6318b45", Subject: long + " " + long + " end"}}
	reply(p)
	press(m, "p")
	if v := screen(m); !strings.Contains(v, "f6318b44 "+long+" ") || !strings.Contains(v, " end ") || strings.Contains(v, "subject…") {
		t.Errorf("subjects cut:\n%s", v)
	}
	press(m, "n")

	p.At, p.Commits, p.Replaced = "o1", commitsOf(1, "Commit"), commitsOf(2, "Old")
	reply(p)
	press(m, "p")
	wantIn(t, screen(m), "push 1 commit to", "Replaced on origin/dark-mode-toggle: 2 commits", "Old 1", "Force push?")

	s.replies["work_push"] = "!rejected (stale info)"
	press(m, "y")
	if r = m.selected(); r.Ahead != 3 || !r.Unpushed || !r.NeedsMe || len(s.failed) != 1 || !strings.Contains(s.failed[0], "stale info") {
		t.Errorf("failed: %+v, told %q", r, s.failed)
	}
	delete(s.replies, "work_push")
	press(m, "p")
	cmd := m.confirm.onYes()
	m.confirm = nil
	if r = m.selected(); r.Ahead != 0 || r.Unpushed || r.NeedsMe {
		t.Errorf("not at once: %+v", r)
	}
	loading := ansi.Strip(m.spin.View()) + "1 "
	if got := ansi.Strip(m.marks(r, false, plainly, 0)); !strings.Contains(got, loading) || strings.Contains(got, gUnpushed) || strings.Count(rowShown(m, r.Key), loading[:len(loading)-2]) != 1 {
		t.Errorf("under way: %q in %q", got, rowShown(m, r.Key))
	}
	for _, msg := range msgsOf(cmd) {
		m.Update(msg)
	}
	if got := ansi.Strip(m.marks(m.selected(), false, plainly, 0)); strings.Contains(got, loading) || strings.Contains(got, gUnpushed) {
		t.Errorf("pushed: %q", got)
	}
	sent, _ := json.Marshal(p)
	if s.lastOf("work_push") != "work_push /c/web "+string(sent) || s.last(s.reran) != "local-work" || !strings.Contains(s.last(s.told), "1 commit pushed to") {
		t.Errorf("ran %q, reran %q, told %q", s.lastOf("work_push"), s.reran, s.told)
	}
}

// yesVerified: the push's command, nothing there to check
func yesVerified(m *model) tea.Cmd {
	_, cmd := m.Update(m.confirm.onYes()())
	return cmd
}

// An agent's own row, its commits counted apart from the tracker's
func TestPushAgentRow(t *testing.T) {
	m, s := demoModel(t)
	dir := t.TempDir()
	pickKey(t, m, "agent:1")
	r := m.selected()
	r.Dir = dir
	m.keepCount(dirCount{dir: dir, changes: work.Changes{Ahead: 2}})
	out, _ := json.Marshal(work.Push{Branch: "main", To: "origin/main", Tip: "t", At: "o", Commits: commitsOf(2, "C")})
	s.replies["work_to_push"], s.replies["work_push"] = string(out), "!no network"
	press(m, "p")
	if m.confirm == nil || s.lastOf("work_to_push") != "work_to_push "+dir {
		t.Fatalf("asked %q", s.called)
	}
	cmd := yesVerified(m)
	m.confirm = nil
	if r = m.selected(); r.Ahead != 0 {
		t.Errorf("not at once: %d", r.Ahead)
	}
	for _, msg := range msgsOf(cmd) {
		m.Update(msg)
	}
	if r = m.selected(); r.Ahead != 2 {
		t.Errorf("failed: %d", r.Ahead)
	}
}

// Its checkout counted while it's pushed: those commits not told after
func TestPushCountedMeanwhile(t *testing.T) {
	m, s := demoModel(t)
	dir := t.TempDir()
	pickKey(t, m, "agent:1")
	m.selected().Dir = dir
	s.replies["work_uncommitted"] = `{"Ahead": 1}`
	m.keepCount(countIn(m.sh, dir))
	out, _ := json.Marshal(work.Push{Branch: "main", To: "origin/main", Tip: "t", At: "o", Commits: commitsOf(1, "C")})
	s.replies["work_to_push"] = string(out)
	press(m, "p")
	cmd := yesVerified(m)
	m.confirm = nil
	m.keepCount(countIn(m.sh, dir))
	late := countIn(m.sh, dir)
	for _, msg := range msgsOf(cmd) {
		m.Update(msg)
	}
	marks := func() string { return m.marks(m.selected(), false, plainly, 0) }
	if strings.Contains(marks(), gUnpushed) {
		t.Errorf("pushed: %q", ansi.Strip(marks()))
	}
	if m.keepCount(late); strings.Contains(marks(), gUnpushed) {
		t.Errorf("a count begun before, over after: %q", ansi.Strip(marks()))
	}
	if m.keepCount(countIn(m.sh, dir)); !strings.Contains(marks(), gUnpushed+" 1") {
		t.Errorf("committed since: %q", ansi.Strip(marks()))
	}
}
