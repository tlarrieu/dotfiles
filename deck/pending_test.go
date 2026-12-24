package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Local work, some of it pushed: its Pending tab right after its Agent
// tab, its files counted, shown as the Code tab's; its Code tab still
// (all its work). Never pushed: its Pending tab alone (its Code tab the
// same: none), nor on the default branch. Nothing pending: none
func TestPendingTab(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	s.replies["work_diff"] = sampleDiff
	s.replies["work_pending"] = "# base pushed\n" + sampleDiff
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	drain(m, m.fetchDetails())
	if s.lastOf("work_pending") != "work_pending "+r.Dir {
		t.Fatalf("called %q", s.called)
	}
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabDiff, tabPending}) {
		t.Fatalf("tabs %v", got)
	}
	showTab(m, tabPending)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Pending │ "+pickDigits[3].glyph) || !strings.Contains(v, "app/models/invoice.rb") {
		t.Fatalf("its Pending tab:\n%s", v)
	}
	s.replies["work_pending"] = "# base unpushed\n" + sampleDiff
	m.diffs[pendingKey(r.Dir)].stale()
	drain(m, m.fetchDetails())
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabPending}) {
		t.Errorf("never pushed: tabs %v", got)
	}
	s.replies["work_pending"] = "# base whole\n" + sampleDiff
	m.diffs[pendingKey(r.Dir)].stale()
	drain(m, m.fetchDetails())
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabPending}) || !m.notesHere(r, tabPending) {
		t.Errorf("the default branch: tabs %v, notes there: %v", got, m.notesHere(r, tabPending))
	}
	s.replies["work_pending"] = "# base whole" // (its diff not fetched again yet)
	m.diffs[pendingKey(r.Dir)].stale()
	drain(m, m.fetchDetails())
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent}) {
		t.Errorf("the default branch, nothing left: tabs %v", got)
	}
	s.replies["work_pending"] = "# base pushed"
	m.diffs[pendingKey(r.Dir)].stale()
	drain(m, m.fetchDetails())
	if got := m.tabOrder(r); slices.Contains(got, tabPending) || m.shownTab() == tabPending {
		t.Errorf("nothing pending: tabs %v, on %d", got, m.shownTab())
	}
}

// A pull request's row, its agent in a checkout under it: that one's
// pending work, on the pull request's row
func TestPendingOfPR(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	s.replies["work_pending"] = "# base pushed\n" + sampleDiff
	pick(t, m, "#4127")
	pr := m.selected()
	pr.Session = "7"
	dir := t.TempDir()
	m.rows = append(m.rows, &board.Row{Key: "work:" + dir, Child: true, Parent: pr, Dir: dir, Session: "7"},
		&board.Row{Key: "work:other", Child: true, Parent: pr, Dir: t.TempDir()})
	if m.pendingDir(pr) != dir {
		t.Fatalf("its checkout: %q", m.pendingDir(pr))
	}
	drain(m, m.fetchDetails())
	if got := m.tabOrder(pr); len(got) < 2 || got[0] != tabAgent || got[len(got)-1] != tabPending {
		t.Errorf("tabs %v", got)
	}
}

// The Pending tab shown: its checkout watched, its root and its files'
// directories; a file written there, its pending work fetched again at
// once (not past diffFresh), the tab showing it. Another row: watched no
// more
func TestPendingWatched(t *testing.T) {
	m, s := demoModel(t)
	sent := make(chan tea.Msg, 10)
	pendingWatch.send = func(msg tea.Msg) { sent <- msg }
	t.Cleanup(func() {
		pendingWatch.Lock()
		if pendingWatch.stop != nil {
			pendingWatch.stop()
		}
		pendingWatch.key, pendingWatch.dirs, pendingWatch.stop, pendingWatch.send = "", nil, nil, nil
		pendingWatch.Unlock()
	})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	s.replies["work_pending"] = "# base pushed\n" + sampleDiff
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	models := filepath.Join(r.Dir, "app", "models")
	if err := os.MkdirAll(models, 0o755); err != nil {
		t.Fatal(err)
	}
	drain(m, m.fetchDetails())
	showTab(m, tabPending)
	if _, dirs := m.pendingDirs(); !slices.Equal(dirs, []string{r.Dir, models, filepath.Join(r.Dir, "spec")}) || !slices.Equal(pendingWatch.dirs, dirs) {
		t.Fatalf("watched %q, want its root, app/models, spec", pendingWatch.dirs)
	}
	time.Sleep(50 * time.Millisecond) // (its watcher up)
	if err := os.WriteFile(filepath.Join(models, "invoice.rb"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var msg tea.Msg
	select {
	case msg = <-sent:
	case <-time.After(2 * time.Second):
		t.Fatal("a file written, nothing told")
	}
	s.replies["work_pending"] = "# base pushed\n" + strings.ReplaceAll(sampleDiff, "invoice.rb", "receipt.rb")
	before := len(s.called)
	_, cmd := m.Update(msg)
	drain(m, cmd)
	if s.lastOf("work_pending") == "" || len(s.called) == before {
		t.Fatalf("not fetched again: %q", s.called[before:])
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "receipt.rb") {
		t.Errorf("not its change:\n%s", v)
	}
	pick(t, m, "#4127")
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50}) // (a message: watched as shown, see Update)
	if pendingWatch.key == pendingKey(r.Dir) {
		t.Errorf("another row, its checkout still watched: %q", pendingWatch.dirs)
	}
}

// Local work never pushed, its diff in before its pending work: no Code
// tab meanwhile, standing in for its Pending one; Code chosen then (its
// key pressed early): its Pending tab once in, not wherever it lands
func TestPendingNoCodeMeanwhile(t *testing.T) {
	m, s := demoModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	pick(t, m, "web")
	r := m.selected()
	r.Session, r.Dir = "1", t.TempDir()
	if m.diffs == nil {
		m.diffs = map[string]*rowDiff{}
	}
	m.diffs[diffKey(r)] = &rowDiff{files: []diffFile{{path: "a.rb"}}}
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabPending}) {
		t.Fatalf("its pending work to come: tabs %v", got)
	}
	m.setTab(tabPending) // (its work not fetched: see showTab)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "reading "+filepath.Base(r.Dir)) {
		t.Fatalf("its Pending tab, its work to come:\n%s", v)
	}
	m.tab, m.tabRow = tabDiff, r.Key
	if got := m.shownTab(); got != tabAgent || m.tab != tabDiff {
		t.Fatalf("Code chosen early: on %d, chosen %d", got, m.tab)
	}
	s.replies["work_pending"] = "# base unpushed\n" + sampleDiff
	drain(m, m.fetchDetails())
	if got := m.shownTab(); got != tabPending {
		t.Errorf("its pending work in: on %d, tabs %v", got, m.tabOrder(r))
	}
}
