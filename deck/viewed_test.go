package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A pull request's files viewed on GitHub: a line each (gViewed); one changed
// since, in full, said so. w: the file atop viewed, at once, GitHub told;
// the window on to the next (the diff too short to scroll: w on that one
// next still); w on a viewed one: no more. GitHub failing: mine kept,
// told again once its files are fetched again
func TestViewed(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 60
	s.replies["github_pr_diff"] = sampleDiff
	s.replies["github_viewed"] = `{"id": "PR_9", "files": {"spec/invoice_spec.rb": "VIEWED", "logo.png": "DISMISSED"}}`
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	view := ansi.Strip(m.View())
	if !strings.Contains(view, gViewed+" │ spec/invoice_spec.rb") || strings.Contains(view, "describe Invoice") ||
		!strings.Contains(view, "changed since viewed · binary · +0 −0") {
		t.Errorf("not as GitHub has them:\n%s", view)
	}
	last := func() string { return s.viewed[len(s.viewed)-1] }
	press(m, "w")
	_ = m.View()
	if last() != "github_mark_viewed PR_9 app/models/invoice.rb on" {
		t.Errorf("GitHub not told: %q", s.viewed)
	}
	if view = ansi.Strip(m.View()); !strings.Contains(view, gViewed+" │ app/models/invoice.rb") || strings.Contains(view, "[amount, 0].max") ||
		!strings.Contains(view, "╭───┬") || !strings.Contains(view, "╰───┴") {
		t.Errorf("not a line, viewed, its glyph in a cell of its own:\n%s", view)
	}
	if v := m.viewed["pr:acme/api#4127"]; len(v.want) != 0 || v.github["app/models/invoice.rb"] != "VIEWED" {
		t.Errorf("not GitHub's, told: %+v", v)
	}
	press(m, "w") // (on to the next, though the window can't scroll)
	_ = m.View()
	if last() != "github_mark_viewed PR_9 new_name.rb on" {
		t.Errorf("not the next one: %q", s.viewed)
	}
	// gg (the window at its top): from there; on a viewed one, no more
	m.detailEdge(false)
	_ = m.View()
	press(m, "w")
	if last() != "github_mark_viewed PR_9 app/models/invoice.rb off" {
		t.Errorf("not unmarked: %q", s.viewed)
	}
	if view = ansi.Strip(m.View()); !strings.Contains(view, "[amount, 0].max") {
		t.Errorf("not in full again:\n%s", view)
	}
	// GitHub failing: mine kept, told again later
	s.replies["github_mark_viewed"] = "!HTTP 502"
	m.detailEdge(false)
	_ = m.View()
	press(m, "w")
	if view = ansi.Strip(m.View()); !strings.Contains(view, gViewed+" │ app/models/invoice.rb") {
		t.Errorf("not mine still, GitHub failing:\n%s", view)
	}
	n := len(s.viewed)
	delete(s.replies, "github_mark_viewed")
	m.diffs[diffKey(m.selected())].stale()
	drain(m, m.fetchDetails())
	if len(s.viewed) < n+2 || last() != "github_mark_viewed PR_9 app/models/invoice.rb on" {
		t.Errorf("not told again: %q", s.viewed[n:])
	}
	if v := m.viewed["pr:acme/api#4127"]; len(v.want) != 0 {
		t.Errorf("not GitHub's at last: %+v", v)
	}
	// Elsewhere: told
	showTab(m, tabDiscussion)
	press(m, "w")
	if !strings.Contains(ansi.Strip(m.View()), "w marks a pull request's file viewed") {
		t.Error("not told")
	}
}

// w on a long diff: the next file atop the window, its head its own
func TestViewedScrolls(t *testing.T) {
	m, s := demoModel(t)
	m.width, m.height = 150, 40
	s.replies["github_pr_diff"] = longDiff(4, 30)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	press(m, "tab")
	_ = m.View()
	press(m, "w")
	_ = m.View()
	if len(m.paneFiles) < 2 || m.scroll != m.paneFiles[1].top || m.paneFiles[0].bottom-m.paneFiles[0].top != 2 {
		t.Errorf("not on to f2 (%d), f1 not a line: %+v", m.scroll, m.paneFiles)
	}
	press(m, "j", "w") // (scrolled: atop, f2 still, its head pinned)
	if s.viewed[len(s.viewed)-1] != "github_mark_viewed PR_1 f2.rb on" {
		t.Errorf("not f2: %q", s.viewed)
	}
}
