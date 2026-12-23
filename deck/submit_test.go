package main

import (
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

// withDrafts: n drafts of mine showing on key's row (its icon, see
// seenDrafts)
func withDrafts(t *testing.T, m *model, key string, n int) {
	t.Helper()
	pickKey(t, m, key)
	m.selected().Drafts = n
}

// v, at once (GitHub not asked): my verdict picked (my drafts counted in
// the title, Discard offered with them), its summary written, submitted,
// the review queue refreshed. Mine: commenting alone, a draft needed
func TestSubmitReview(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4127", 0) // (mine)
	press(m, "v")
	if m.picker != nil || m.note != "#4127 is mine: no review to submit (c comments on it)" {
		t.Fatalf("mine, no draft: picker %v, said %q", m.picker != nil, m.note)
	}
	withDrafts(t, m, "pr:acme/api#4127", 1)
	press(m, "v")
	if got := strings.Join(pickerLabels(m), ", "); got != "Comment, Discard" {
		t.Fatalf("mine: %q", got)
	}
	press(m, "esc")
	withDrafts(t, m, "pr:acme/api#4120", 2)
	calls := len(s.called)
	press(m, "v")
	if got := strings.Join(pickerLabels(m), ", "); got != "Approve, Request changes, Comment, Discard" || len(s.called) != calls {
		t.Fatalf("asked to review: %q, called %q", got, s.called[calls:])
	}
	if frame := ansi.Strip(m.View()); !strings.Contains(frame, "verdict on acme/api#4120 · 2 drafts") {
		t.Errorf("drafts not told in the title:\n%s", frame)
	}
	press(m, "enter") // Approve
	if m.ask == nil || ansi.Strip(m.ask.lead+m.ask.heading) != "approve on acme/api#4120 · 2 drafts" {
		t.Fatalf("no summary asked: %+v", m.ask)
	}
	typed(m, "LGTM")
	if v := ansi.Strip(m.View()); !strings.Contains(v, gComment+"  LGTM") { // (as the Discussion tab's box)
		t.Errorf("not the comment glyph before it:\n%s", v)
	}
	press(m, "enter")
	if s.last(s.called) != "github_submit_review acme/api 4120 APPROVE LGTM" || s.last(s.reran) != "review-queue" ||
		s.last(s.told) != "#4120: approved" {
		t.Errorf("not submitted: %q %q %q", s.called, s.reran, s.last(s.told))
	}
}

// The details' drafts count too (fetched since the row was listed), the
// larger told
func TestSubmitReviewDetailsDrafts(t *testing.T) {
	m, _ := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 1)
	d := m.details["pr:acme/api#4120"]
	d.Threads = append(d.Threads, thread{ID: "t9", Path: "a.rb", Line: 3, Draft: true},
		thread{ID: "t8", Path: "b.rb", Line: 5, Comments: []comment{{Body: "Sure", Draft: true}}})
	press(m, "v")
	if m.picker == nil || !strings.Contains(ansi.Strip(m.picker.title), "2 drafts") {
		t.Errorf("details' drafts: %+v", m.picker)
	}
}

// No draft (someone else's): every verdict, no Discard, no count. Approving:
// the summary optional (Enter on nothing approves); requesting changes,
// commenting: needed (Enter does nothing without); GitHub refusing it: told
func TestSubmitReviewNoDrafts(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 0)
	delete(m.details, "pr:acme/api#4120") // (not fetched: no matter)
	press(m, "v")
	if got := strings.Join(pickerLabels(m), ", "); got != "Approve, Request changes, Comment" || ansi.Strip(m.picker.title) != "verdict on acme/api#4120" {
		t.Fatalf("no draft: %q, %q", got, ansi.Strip(m.picker.title))
	}
	press(m, "enter", "enter") // Approve, no summary
	if s.lastOf("github_submit_review") != "github_submit_review acme/api 4120 APPROVE " || s.last(s.told) != "#4120: approved" {
		t.Fatalf("approving, no summary: %q, said %q", s.last(s.called), s.last(s.told))
	}
	press(m, "v")
	press(m, "j", "j", "enter") // (Comment; no filter, see fixedChoices)
	if m.ask == nil || !strings.Contains(m.ask.input.Placeholder, "required") {
		t.Fatalf("commenting: no summary asked as needed: %+v", m.ask)
	}
	calls := len(s.called)
	press(m, "enter")
	if len(s.called) != calls || m.ask == nil {
		t.Fatalf("sent empty: %q, prompt %v", s.called[calls:], m.ask != nil)
	}
	press(m, "esc")
	s.replies["github_submit_review"] = "!Pushed to since"
	press(m, "v")
	press(m, "j", "enter") // (Request changes)
	typed(m, "Not yet")
	press(m, "enter")
	if s.last(s.called) != "github_submit_review acme/api 4120 REQUEST_CHANGES Not yet" || s.last(s.failed) != "#4120: review not submitted: Pushed to since" {
		t.Errorf("failure: %q, said %q", s.last(s.called), s.last(s.failed))
	}
	delete(s.replies, "github_submit_review")
	press(m, "v")
	press(m, "j", "enter")
	if m.ask == nil || m.ask.input.Value() != "Not yet" {
		t.Fatalf("not taken: its summary lost: %+v", m.ask)
	}
	press(m, "enter")
	if len(m.unsentReviews) != 0 {
		t.Errorf("taken: its summary kept: %q", m.unsentReviews)
	}
}

// Discarding my pending review: confirmed first (n: kept), y: discarded
func TestDiscardReview(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 1)
	press(m, "v")
	press(m, "j", "j", "j", "enter") // (Approve, Request changes, Comment, Discard)
	if m.confirm == nil || !strings.Contains(ansi.Strip(m.View()), "Its 1 draft comment is deleted for good. Only you could see it.") {
		t.Fatalf("not confirmed first: %+v", m.confirm)
	}
	calls := len(s.called)
	press(m, "n")
	if m.confirm != nil || len(s.called) != calls {
		t.Fatalf("n: %q", s.called[calls:])
	}
	press(m, "v")
	press(m, "j", "j", "j", "enter", "y")
	if s.last(s.called) != "github_discard_review acme/api 4120" || s.last(s.reran) != "review-queue" ||
		s.last(s.told) != "#4120: my pending review discarded" {
		t.Errorf("not discarded: %q %q %q", s.called, s.reran, s.last(s.told))
	}
}
