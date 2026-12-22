package main

import (
	"cmp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// My review of a pull request, submitted from here (v), at once, my drafts
// counted as deck shows them (see seenDrafts): its verdict picked (approve,
// request changes, comment; mine: comment alone, GitHub refusing the
// others, a draft in it needed: none, told, nothing done), then its summary
// written (see openText), its drafts going with it (see
// github_submit_review); or, drafts showing, that pending review discarded,
// drafts and all, once confirmed (see github_discard_review). The review
// queue refreshed after, the row's details fetched again

// verdicts: what a review can say, GitHub's event for each, how it's told
// once submitted
var verdicts = []struct {
	label, event, done string
	glyph              string // in the picker, dimmed
}{
	{"Approve", "APPROVE", "approved", dim.Render(gApproved + " ")},
	{"Request changes", "REQUEST_CHANGES", "changes requested", dim.Render(gChanges + " ")},
	{"Comment", "COMMENT", "commented", dim.Render(gComment + " ")},
}

// discard: the picker's item discarding my pending review
const discard = "discard"

// submitReview: v, my review of r's pull request, its verdict asked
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
	var items []pickItem
	for _, v := range verdicts {
		if mine && v.event != "COMMENT" {
			continue // (my own: GitHub refuses them)
		}
		items = append(items, pickItem{label: v.label, value: v.event, glyph: v.glyph})
	}
	count := ""
	if drafts > 0 {
		items = append(items, pickItem{label: "Discard", value: discard, glyph: dim.Render(gDiscard + " ")})
		count = dim.Render(" · " + plural(drafts, "draft"))
	}
	m.picker = newPicker(r, headed("verdict on ", rowRef(r), count), items, false, func(chosen []pickItem) tea.Cmd {
		it := chosen[0]
		if it.value == discard {
			return m.confirmDiscard(r, pr, drafts)
		}
		return m.writeSummary(r, pr, it, drafts, count)
	}).fixedChoices()
	return nil
}

// seenDrafts: my drafts on pr as deck shows them: its row's count (see
// board.Row.Drafts), its details' (fetched since, maybe), the larger. Some
// written moments ago (in nvim) may not show yet: they go with the review
// all the same (see github_submit_review)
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

// writeSummary: the review's summary asked, then the review submitted.
// Approving, or my drafts in it: optional (Enter on nothing submits it);
// else needed, GitHub refusing a review with nothing in it (Enter does
// nothing without). count: its drafts', told after the verdict
func (m *model) writeSummary(r, pr *board.Row, verdict pickItem, drafts int, count string) tea.Cmd {
	needed := verdict.value != "APPROVE" && drafts == 0
	placeholder := "a summary, in markdown (optional)"
	if needed {
		placeholder = "a summary, in markdown (required: no comments in this review)"
	}
	cmd := m.openText(rowRef(r)+count, placeholder, func(text string) tea.Cmd {
		return m.postReview(r, pr, verdict.value, strings.TrimSpace(text))
	})
	m.ask.lead = dim.Render(lower(verdict.label) + " on ") // (as an agent's prompt's: comment on #4120)
	m.ask.empty = !needed
	m.ask.input.SetValue(m.unsentReviews[pr.Key]) // (one not taken: see postReview)
	m.ask.glyphPrompt(gComment)                   // (as the Discussion tab's own box, see boxIn)
	people, read := m.mentionsFor(pr)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// postReview: my review of pr submitted (event: its verdict), its row's
// tracker refreshed after (see doneMsg: its details fetched again); not
// taken: its summary kept, back in the next one's box
func (m *model) postReview(r, pr *board.Row, event, text string) tea.Cmd {
	number, repo, done := itoa(pr.Number), pr.Repo, ""
	for _, v := range verdicts {
		if v.event == event {
			done = v.done
		}
	}
	tracker := reviewTracker(pr)
	delete(m.unsentReviews, pr.Key)
	unsent := func() {
		if m.unsentReviews == nil {
			m.unsentReviews = map[string]string{}
		}
		m.unsentReviews[pr.Key] = text
	}
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("github_submit_review", repo, number, event, text)
		if err != nil {
			return doneMsg{note: "#" + number + ": review not submitted: " + firstLine(cmp.Or(strings.TrimSpace(out), err.Error())), failed: true, undo: unsent}
		}
		return doneMsg{note: "#" + number + ": " + done, rerun: []string{tracker}}
	})
}

// confirmDiscard: my pending review on pr discarded, once confirmed (y;
// n, esc: kept)
func (m *model) confirmDiscard(r, pr *board.Row, drafts int) tea.Cmd {
	number := "#" + itoa(pr.Number)
	gone := " are deleted for good. Only you could see them."
	if drafts == 1 {
		gone = " is deleted for good. Only you could see it."
	}
	lines := []string{"Its " + plural(drafts, "draft comment") + gone}
	m.confirm = &confirm{about: syncKey(r), title: headed("discard review on ", rowRef(r)), lines: lines, yes: "Discard it",
		onYes: func() tea.Cmd {
			repo, n, tracker := pr.Repo, itoa(pr.Number), reviewTracker(pr)
			return m.workOn(r, func() tea.Msg {
				out, err := m.sh("github_discard_review", repo, n)
				if err != nil {
					return doneMsg{note: number + ": review not discarded: " + firstLine(cmp.Or(strings.TrimSpace(out), err.Error())), failed: true}
				}
				return doneMsg{note: number + ": my pending review discarded", rerun: []string{tracker}}
			})
		}}
	return nil
}

// reviewTracker: the tracker listing pr's row (mine: see board.Inputs.Mine)
func reviewTracker(pr *board.Row) string {
	if pr.Group == board.Review {
		return "review-queue"
	}
	return "merge-queue"
}
