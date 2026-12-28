package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Its Code tab still shows all its work. Never pushed: its Pending tab alone
func TestPendingTab(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
	r := localWork(t, m, s, sampleDiff, "pushed")
	if s.lastOf("work_pending") != "work_pending "+r.Dir {
		t.Fatalf("called %q", s.called)
	}
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabDiff, tabPending}) {
		t.Fatalf("tabs %v", got)
	}
	showTab(m, tabPending)
	if v := screen(m); !strings.Contains(v, "Pending │ "+pickDigits[3].glyph) || !strings.Contains(v, "app/models/invoice.rb") {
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
	s.replies["work_pending"] = "# base whole" // its diff not fetched again yet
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

// A pull request's row, its agent in a checkout under it: that one's pending
// work, on the pull request's row
func TestPendingOfPR(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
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

// A file written there: fetched again at once, not past diffFresh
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
	resize(m, 160, 50)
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
	time.Sleep(50 * time.Millisecond) // its watcher up
	putFile(t, filepath.Join(models, "invoice.rb"), "x")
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
	if v := screen(m); !strings.Contains(v, "receipt.rb") {
		t.Errorf("not its change:\n%s", v)
	}
	pick(t, m, "#4127")
	resize(m, 160, 50) // a message: watched as shown
	if pendingWatch.key == pendingKey(r.Dir) {
		t.Errorf("another row, its checkout still watched: %q", pendingWatch.dirs)
	}
}

// Never pushed, its diff in before its pending work. Code chosen then lands
// on the Pending tab once in
func TestPendingNoCodeMeanwhile(t *testing.T) {
	m, s := demoModel(t)
	resize(m, 160, 50)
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
	m.setTab(tabPending) // its work not fetched
	if v := screen(m); !strings.Contains(v, "reading "+filepath.Base(r.Dir)) {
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

// A ticket's agent's checkout, all of it on a pull request: no Code tab
// repeating that one's; pushed on none: there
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
	s.replies["work_diff"] = sampleDiff
	s.replies["work_pending"] = "# base unpushed"
	drain(m, m.fetchDetails())
	if m.selected() != r || !m.codeShown(r) {
		t.Fatalf("on none: tabs %v, called %q", m.tabOrder(r), s.called)
	}
	if got := s.lastOf("work_pending"); got != "work_pending "+dir+" me/x-1" {
		t.Errorf("asked %q", got)
	}
	s.replies["work_pending"] = "# base whole"
	m.diffs[pendingKey(dir)].stale()
	drain(m, m.fetchDetails())
	if m.codeShown(r) || !strings.Contains(m.noTab(r, tabDiff), "on its pull requests") {
		t.Errorf("on its pull request: tabs %v, %q", m.tabOrder(r), m.noTab(r, tabDiff))
	}
	if !slices.Contains(m.tabOrder(pr), tabDiff) {
		t.Errorf("the pull request's: tabs %v", m.tabOrder(pr))
	}
}
