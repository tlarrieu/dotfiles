package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// pickerLabels: the picker's items, in order
func pickerLabels(m *model) []string {
	var labels []string
	if m.picker != nil {
		for _, it := range m.picker.items {
			labels = append(labels, it.label)
		}
	}
	return labels
}

// stubDrafts: my pending review read as holding n comments (see gotDrafts)
func stubDrafts(s *stubs, n int) {
	s.replies["github_pending_review"] = fmt.Sprintf(`{"pr":"PR_1","review":"PRR_1","count":%d,"drafts":[]}`, n)
}

// v: my drafts showing (on the row, in its details): the verdict asked at
// once, no call made; none showing, my pending review read first (none:
// nothing done but told, its failure too); then its verdict picked (its drafts counted in the title),
// its summary written, submitted, the review queue refreshed. Mine:
// commenting alone
func TestSubmitReview(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4127") // (mine)
	stubDrafts(s, 0)
	press(m, "v")
	if m.picker != nil || s.last(s.called) != "github_pending_review acme/api 4127" ||
		m.note != "#4127: no draft comment of mine, nothing to submit" {
		t.Fatalf("no draft: picker %v, called %q, said %q", m.picker != nil, s.last(s.called), m.note)
	}
	stubDrafts(s, 1)
	press(m, "v")
	if got := strings.Join(pickerLabels(m), ", "); got != "Comment, Discard" {
		t.Fatalf("mine: %q", got)
	}
	press(m, "esc")
	pickKey(t, m, "pr:acme/api#4120")
	delete(m.details, "pr:acme/api#4120") // (not fetched: no matter)
	stubDrafts(s, 2)
	press(m, "v")
	if got := strings.Join(pickerLabels(m), ", "); got != "Approve, Request changes, Comment, Discard" {
		t.Fatalf("asked to review: %q (said %q)", got, m.note)
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, "#4120: verdict · 2 drafts") {
		t.Errorf("drafts not told in the title:\n%s", frame)
	}
	press(m, "enter") // Approve
	if m.ask == nil || ansi.Strip(m.ask.heading) != "#4120: approve · 2 drafts" {
		t.Fatalf("no summary asked: %+v", m.ask)
	}
	typed(m, "LGTM")
	press(m, "enter")
	if s.last(s.called) != "github_submit_review acme/api 4120 APPROVE LGTM" || s.last(s.reran) != "review-queue" ||
		m.note != "#4120: approved" {
		t.Errorf("not submitted: %q %q %q", s.called, s.reran, m.note)
	}
	s.replies["github_pending_review"] = "!timed out"
	press(m, "v")
	if m.picker != nil || m.note != "#4120: my pending review not read: timed out" {
		t.Errorf("failing: picker %v, said %q", m.picker != nil, m.note)
	}
}

// The summary optional (Enter on nothing submits); GitHub refusing the
// review: told
func TestSubmitReviewSummary(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4120")
	stubDrafts(s, 1)
	press(m, "v", "enter", "enter") // Approve, no summary
	if s.last(s.called) != "github_submit_review acme/api 4120 APPROVE " || m.note != "#4120: approved" {
		t.Fatalf("approving, no summary: %q, said %q", s.last(s.called), m.note)
	}
	s.replies["github_submit_review"] = "!Pushed to since"
	press(m, "v")
	typed(m, "request")
	press(m, "enter")
	typed(m, "Not yet")
	press(m, "enter")
	if s.last(s.called) != "github_submit_review acme/api 4120 REQUEST_CHANGES Not yet" || m.note != "#4120: not submitted: Pushed to since" {
		t.Errorf("failure: %q, said %q", s.last(s.called), m.note)
	}
}

// Discarding my pending review: confirmed first (n: kept), y: discarded
func TestDiscardReview(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4120")
	stubDrafts(s, 1)
	press(m, "v")
	typed(m, "discard")
	press(m, "enter")
	if m.confirm == nil || !strings.Contains(ansi.Strip(m.View()), "Its 1 draft goes with it") {
		t.Fatalf("not confirmed first: %+v", m.confirm)
	}
	calls := len(s.called)
	press(m, "n")
	if m.confirm != nil || len(s.called) != calls {
		t.Fatalf("n: %q", s.called[calls:])
	}
	press(m, "v")
	typed(m, "discard")
	press(m, "enter", "y")
	if s.last(s.called) != "github_discard_review acme/api 4120" || s.last(s.reran) != "review-queue" ||
		m.note != "#4120: my pending review discarded" {
		t.Errorf("not discarded: %q %q %q", s.called, s.reran, m.note)
	}
}

// The row's drafts (its icon), its details' (fetched since): the verdict
// asked at once, the larger count told, GitHub not asked
func TestSubmitReviewDraftsShown(t *testing.T) {
	m, s := demoModel(t)
	pickKey(t, m, "pr:acme/api#4120")
	m.selected().Drafts = 3
	calls := len(s.called)
	press(m, "v")
	if m.picker == nil || len(s.called) != calls || !strings.Contains(ansi.Strip(m.picker.title), "3 drafts") {
		t.Fatalf("not at once: picker %v, called %q", m.picker != nil, s.called[calls:])
	}
	press(m, "esc")
	m.selected().Drafts = 0
	d := m.details["pr:acme/api#4120"]
	d.Threads = append(d.Threads, thread{ID: "t9", Path: "a.rb", Line: 3, Draft: true},
		thread{ID: "t8", Path: "b.rb", Line: 5, Comments: []comment{{Body: "Sure", Draft: true}}})
	press(m, "v")
	if m.picker == nil || len(s.called) != calls || !strings.Contains(ansi.Strip(m.picker.title), "2 drafts") {
		t.Errorf("details' drafts: picker %v, called %q", m.picker != nil, s.called[calls:])
	}
}
