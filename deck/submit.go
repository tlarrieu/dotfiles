package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Submitted at once (v), my drafts counted as deck shows them. On my own
// pull request only comment works: GitHub refuses the other verdicts. Drafts
// showing, the pending review is discarded instead, once confirmed.

// verdicts: GitHub's event for each.
var verdicts = []struct {
	label, event, done string
	glyph              string
}{
	{"Approve", "APPROVE", "approved", theme.Dim.Render(glyphs.Approved + " ")},
	{"Request changes", "REQUEST_CHANGES", "changes requested", theme.Dim.Render(glyphs.Changes + " ")},
	{"Comment", "COMMENT", "commented", theme.Dim.Render(glyphs.Comment + " ")},
}

const discard = "discard"

func (m *model) submitReview(r *board.Row) tea.Cmd {
	pr := detailRow(r)
	if pr == nil || !prRow(pr) {
		m.say("Not a pull request: nothing to review")
		return nil
	}
	number := "#" + itoa(pr.Number)
	drafts := m.seenDrafts(pr)
	mine := pr.Group == board.Iterate || pr.Group == board.Shipping
	if mine && drafts == 0 {
		m.say("%s is mine: no review to submit (c comments on it)", number)
		return nil
	}
	read := "" // as v is pressed: fetched again meanwhile, it isn't what I read
	if d := m.diffs[diffKey(pr)]; d != nil {
		read = d.head
	}
	var items []ui.PickItem
	for _, v := range verdicts {
		if mine && v.event != "COMMENT" {
			continue // my own: GitHub refuses them
		}
		items = append(items, ui.PickItem{Label: v.label, Value: v.event, Glyph: v.glyph})
	}
	count := ""
	if drafts > 0 {
		items = append(items, ui.PickItem{Label: "Discard", Value: discard, Glyph: theme.Dim.Render(glyphs.Discard + " ")})
		count = theme.Dim.Render(" · " + ui.Plural(drafts, "draft"))
	}
	m.picker = newPicker(r, headed("verdict on ", rowRef(r), count), items, false, func(chosen []ui.PickItem) tea.Cmd {
		it := chosen[0]
		if it.Value == discard {
			return m.confirmDiscard(r, pr, drafts)
		}
		return m.writeSummary(r, pr, it, drafts, count, read)
	}).FixedChoices()
	return nil
}

// seenDrafts: the larger of the row's count and its details' (fetched
// since). Drafts written moments ago (in nvim) may not show yet, but go with
// the review.
func (m *model) seenDrafts(pr *board.Row) int {
	n := 0
	if d := m.details[detailKey(pr)]; d != nil && (!d.at.IsZero() || d.static) {
		for _, t := range d.Threads {
			if t.Draft {
				n++
			}
			for _, c := range t.Comments {
				if c.Draft && !t.Draft {
					n++
				}
			}
		}
	}
	return max(n, pr.Drafts)
}

// writeSummary: optional for an approval or with drafts (Enter on nothing
// submits); needed otherwise, GitHub refusing an empty review. count: its
// drafts', told after the verdict; commit: the one I read.
func (m *model) writeSummary(r, pr *board.Row, verdict ui.PickItem, drafts int, count, commit string) tea.Cmd {
	needed := verdict.Value != "APPROVE" && drafts == 0
	placeholder := "a summary, in markdown (optional)"
	if needed {
		placeholder = "a summary, in markdown (required: no comments in this review)"
	}
	cmd := m.openText(rowRef(r)+count, placeholder, func(text string) tea.Cmd {
		return m.postReview(r, pr, verdict.Value, strings.TrimSpace(text), commit)
	})
	m.ask.lead = theme.Dim.Render(lower(verdict.Label) + " on ")
	m.ask.empty = !needed
	m.ask.glyphPrompt(glyphs.Comment)
	m.backTo(reviewKey(pr))
	people, read := m.mentionsFor(pr)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

func reviewKey(pr *board.Row) string { return "review\x00" + pr.Key }

// postReview: not taken: its summary kept, back in the next box.
func (m *model) postReview(r, pr *board.Row, event, text, read string) tea.Cmd {
	number, repo, done := itoa(pr.Number), pr.Repo, ""
	for _, v := range verdicts {
		if v.event == event {
			done = v.done
		}
	}
	tracker := reviewTracker(pr)
	unsent := func() {
		m.leave(reviewKey(pr), leftText{text: text})
		if d := m.diffs[diffKey(pr)]; d != nil { // pushed to since, maybe
			d.stale()
		}
	}
	touched, unshow := m.reviewNow(pr, event, text)
	var edit func(*board.Row)
	var unanswer func()
	if syncKey(pr) == syncKey(r) { // else not the row awaited
		if unanswer = m.answerNow(pr); unanswer != nil {
			edit = isAnswered
		}
	}
	undo := undoing(unsent, unshow, m.seeNow(pr), unanswer)
	var seen codeSeen
	if event != "" && !minePR(pr) {
		seen = m.codeNow(pr)
	}
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("github_submit_review", repo, number, event, text, read)
		if err != nil {
			return doneMsg{note: "#" + number + ": review not submitted: " + whyOf(out, err), failed: true, undo: undo, touched: touched}
		}
		return doneMsg{note: "#" + number + ": " + done, rerun: []string{tracker}, reviewed: pr.Key, seen: seen, edit: edit, shown: true, touched: touched}
	})
}

// reviewNow: my pending review shown submitted, or (event "") gone. touched:
// its details' key; "": not there
func (m *model) reviewNow(pr *board.Row, event, text string) (touched string, undo func()) {
	key := detailKey(pr)
	d := m.details[key]
	if d == nil || !d.has() {
		return "", nil
	}
	undo = d.keep()
	mine := pullrequest.Review{Author: m.myAuthor(pr), State: reviewStates[event], Body: text, At: m.now, Mine: true}
	d.Threads = slices.DeleteFunc(d.Threads, func(t pullrequest.Thread) bool { return t.Draft && event == "" })
	for i := range d.Threads {
		t := &d.Threads[i]
		if t.Draft { // the review it's in stays its own once submitted
			t.Draft, t.At, mine.ID = false, m.now, t.Review
		}
		if event == "" {
			n := len(t.Comments)
			t.Comments = slices.DeleteFunc(slices.Clone(t.Comments), func(c pullrequest.Comment) bool { return c.Draft })
			t.Replies = max(t.Replies-n+len(t.Comments), 0)
			continue
		}
		t.Comments = slices.Clone(t.Comments)
		for j := range t.Comments {
			t.Comments[j].Draft = false
		}
	}
	if event != "" {
		d.Reviews = append(d.Reviews, mine)
		for i := range d.Reviewers {
			if d.Reviewers[i].Name == mine.Author && !d.Reviewers[i].Team {
				d.Reviewers[i].State, d.Reviewers[i].Stale, d.Reviewers[i].Again = mine.State, false, false
			}
		}
	}
	return m.touch(key), undo
}

var reviewStates = map[string]string{"APPROVE": "APPROVED", "REQUEST_CHANGES": "CHANGES_REQUESTED", "COMMENT": "COMMENTED"}

// confirmDiscard: y discards; n and esc keep it.
func (m *model) confirmDiscard(r, pr *board.Row, drafts int) tea.Cmd {
	number := "#" + itoa(pr.Number)
	gone := " are deleted for good. Only you could see them."
	if drafts == 1 {
		gone = " is deleted for good. Only you could see it."
	}
	lines := []string{"Its " + ui.Plural(drafts, "draft comment") + gone}
	m.confirm = &confirm{about: syncKey(r), title: headed("discard review on ", rowRef(r)), lines: lines, yes: "Discard it",
		onYes: func() tea.Cmd {
			repo, n, tracker := pr.Repo, itoa(pr.Number), reviewTracker(pr)
			touched, undo := m.reviewNow(pr, "", "")
			return m.workOn(r, func() tea.Msg {
				out, err := m.sh("github_discard_review", repo, n)
				if err != nil {
					return doneMsg{note: number + ": review not discarded: " + whyOf(out, err), failed: true, undo: undo, touched: touched}
				}
				return doneMsg{note: number + ": my pending review discarded", rerun: []string{tracker}, touched: touched}
			})
		}}
	return nil
}

func reviewTracker(pr *board.Row) string {
	if pr.Group == board.Review {
		return "review-queue"
	}
	return "merge-queue"
}
