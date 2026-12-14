package main

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"deck/board"
)

// Local work, some of it pushed: its Pending tab right after its Agent
// tab, its files counted, shown as the Code tab's; its Code tab still
// (all its work). Never pushed: its Pending tab alone (its Code tab the
// same: none). Nothing pending: none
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
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabPending, tabDiff}) {
		t.Fatalf("tabs %v", got)
	}
	showTab(m, tabPending)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Pending 4") || !strings.Contains(v, "app/models/invoice.rb") {
		t.Fatalf("its Pending tab:\n%s", v)
	}
	s.replies["work_pending"] = "# base unpushed\n" + sampleDiff
	m.diffs[pendingKey(r.Dir)].stale()
	drain(m, m.fetchDetails())
	if got := m.tabOrder(r); !slices.Equal(got, []int{tabAgent, tabPending}) {
		t.Errorf("never pushed: tabs %v", got)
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
	if got := m.tabOrder(pr); len(got) < 2 || got[0] != tabAgent || got[1] != tabPending {
		t.Errorf("tabs %v", got)
	}
}
