package main

import (
	"deck/glyphs"
	"deck/pullrequest"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// withDrafts: n drafts of mine on key's row, shown by its icon.
func withDrafts(t *testing.T, m *model, key string, n int) {
	t.Helper()
	pickKey(t, m, key)
	m.selected().Drafts = n
}

// On my own pull request: Comment and Discard alone, once there's a draft
func TestSubmitReview(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4127", 0)
	press(m, "v")
	if m.picker != nil || m.note != "#4127 is mine: no review to submit (c comments on it)" {
		t.Fatalf("mine, no draft: picker %v, said %q", m.picker != nil, m.note)
	}
	withDrafts(t, m, "pr:acme/api#4127", 1)
	press(m, "v")
	if got := strings.Join(pickable(m), ", "); got != "Comment, Discard" {
		t.Fatalf("mine: %q", got)
	}
	press(m, "esc")
	withDrafts(t, m, "pr:acme/api#4120", 2)
	calls := len(s.called)
	press(m, "v")
	if got := strings.Join(pickable(m), ", "); got != "Approve, Request changes, Comment, Discard" || len(s.called) != calls {
		t.Fatalf("asked to review: %q, called %q", got, s.called[calls:])
	}
	if frame := screen(m); !strings.Contains(frame, "verdict on acme/api#4120 · 2 drafts") {
		t.Errorf("drafts not told in the title:\n%s", frame)
	}
	press(m, "enter")
	if m.ask == nil || ansi.Strip(m.ask.lead+m.ask.heading) != "approve on acme/api#4120 · 2 drafts" {
		t.Fatalf("no summary asked: %+v", m.ask)
	}
	typed(m, "LGTM")
	if v := screen(m); !strings.Contains(v, glyphs.Comment+"  LGTM") {
		t.Errorf("not the comment glyph before it:\n%s", v)
	}
	press(m, "enter")
	if s.last(s.called) != "github_submit_review acme/api 4120 APPROVE LGTM " || s.last(s.reran) != "review-queue" ||
		s.last(s.told) != "#4120: approved" {
		t.Errorf("not submitted: %q %q %q", s.called, s.reran, s.last(s.told))
	}
}

// The details' drafts count too, fetched since the row was listed; the
// larger count is told.
func TestSubmitReviewDetailsDrafts(t *testing.T) {
	m, _ := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 1)
	d := m.details["pr:acme/api#4120"]
	d.Threads = append(d.Threads, pullrequest.Thread{ID: "t9", Path: "a.rb", Line: 3, Draft: true},
		pullrequest.Thread{ID: "t8", Path: "b.rb", Line: 5, Comments: []pullrequest.Comment{{Body: "Sure", Draft: true}}})
	press(m, "v")
	if m.picker == nil || !strings.Contains(ansi.Strip(m.picker.Title), "2 drafts") {
		t.Errorf("details' drafts: %+v", m.picker)
	}
}

// Approving needs no summary; requesting changes and commenting do
func TestSubmitReviewNoDrafts(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 0)
	delete(m.details, "pr:acme/api#4120") // not fetched: no matter
	press(m, "v")
	if got := strings.Join(pickable(m), ", "); got != "Approve, Request changes, Comment" || ansi.Strip(m.picker.Title) != "verdict on acme/api#4120" {
		t.Fatalf("no draft: %q, %q", got, ansi.Strip(m.picker.Title))
	}
	press(m, "enter", "enter")
	if s.lastOf("github_submit_review") != "github_submit_review acme/api 4120 APPROVE  " || s.last(s.told) != "#4120: approved" {
		t.Fatalf("approving, no summary: %q, said %q", s.last(s.called), s.last(s.told))
	}
	press(m, "v")
	press(m, "j", "j", "enter")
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
	press(m, "j", "enter")
	typed(m, "Not yet")
	press(m, "enter")
	if s.last(s.called) != "github_submit_review acme/api 4120 REQUEST_CHANGES Not yet " || s.last(s.failed) != "#4120: review not submitted: Pushed to since" {
		t.Errorf("failure: %q, said %q", s.last(s.called), s.last(s.failed))
	}
	delete(s.replies, "github_submit_review")
	press(m, "v")
	press(m, "j", "enter")
	if m.ask == nil || m.ask.input.Value() != "Not yet" {
		t.Fatalf("not taken: its summary lost: %+v", m.ask)
	}
	press(m, "enter")
	if len(m.leftTexts) != 0 {
		t.Errorf("taken: its summary kept: %+v", m.leftTexts)
	}
}

// Discarding my pending review: confirmed first (n: kept), y: discarded
func TestDiscardReview(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 1)
	press(m, "v")
	press(m, "j", "j", "j", "enter")
	if m.confirm == nil || !shown(m, "Its 1 draft comment is deleted for good. Only you could see it.") {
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

// The commit read is the one as v is pressed, whatever is fetched meanwhile
func TestSubmitReviewHead(t *testing.T) {
	m, s := demoModel(t)
	withDrafts(t, m, "pr:acme/api#4120", 0)
	key := diffKey(m.selected())
	read := func(head string) { m.gotDiff(diffMsg{key: key, d: &rowDiff{head: head}}) }
	read("aaa")
	press(m, "v")
	read("bbb")
	press(m, "enter", "enter")
	if got := s.lastOf("github_submit_review"); got != "github_submit_review acme/api 4120 APPROVE  aaa" {
		t.Errorf("%q", got)
	}
}
