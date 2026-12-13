package main

import (
	"cmp"
	"encoding/json"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// My review of a pull request, submitted from here (v), my pending review
// holding a draft at least (none: told, nothing done): its verdict picked (approve, request changes, comment:
// mine, comment alone, GitHub refusing the others), then its summary
// written, if any (see openText), its drafts going with it (see
// github_submit_review); or that pending review discarded, drafts and all,
// once confirmed (see github_discard_review). The review queue refreshed
// after, the row's details fetched again

// verdicts: what a review can say, GitHub's event for each, how it's told
// once submitted
var verdicts = []struct {
	label, event, done string
	glyph              string // in the picker, dimmed
}{
	{"Approve", "APPROVE", "approved", dim.Render(gApproved + " ")},
	{"Request changes", "REQUEST_CHANGES", "changes requested", dim.Render(gChanges + " ")},
	{"Comment", "COMMENT", "reviewed, commented", dim.Render(gComment + " ")},
}

// discard: the picker's item discarding my pending review
const discard = "discard"

// submitReview: v, my review of r's pull request, its verdict asked at
// once when its drafts show (on its row, in its details: see seenDrafts);
// none showing, my pending review read first (drafts written since, in
// nvim, say, the row not refreshed yet: see gotDrafts)
func (m *model) submitReview(r *board.Row) tea.Cmd {
	pr := detailRow(r)
	if pr == nil || !prRow(pr) {
		m.say("v submits my review of a pull request")
		return nil
	}
	if n := m.seenDrafts(pr); n > 0 {
		return m.openVerdict(r, pr, n)
	}
	key, repo, number := syncKey(r), pr.Repo, itoa(pr.Number)
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		out, err := m.sh("github_pending_review", repo, number)
		if err != nil {
			return draftsMsg{key: key, r: r, pr: pr, err: firstLine(cmp.Or(strings.TrimSpace(out), err.Error()))}
		}
		var state struct {
			Count int `json:"count"`
		}
		if err := json.Unmarshal([]byte(out), &state); err != nil {
			return draftsMsg{key: key, r: r, pr: pr, err: "not read: " + err.Error()}
		}
		return draftsMsg{key: key, r: r, pr: pr, n: state.Count}
	})
}

// seenDrafts: my drafts on pr as deck shows them: its row's count (see
// board.Row.Drafts), its details' (fetched since, maybe), the larger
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

// draftsMsg: my pending review on pr read, for v (n: the comments it
// holds; err: why it wasn't)
type draftsMsg struct {
	key   string
	r, pr *board.Row
	n     int
	err   string
}

// gotDrafts: my pending review read: its verdict asked, a draft in it at
// least (none: told, nothing done)
func (m *model) gotDrafts(msg draftsMsg) tea.Cmd {
	m.release(msg.key)
	number := "#" + itoa(msg.pr.Number)
	switch {
	case msg.err != "":
		m.warn("%s: my pending review not read: %s", number, msg.err)
		return nil
	case msg.n == 0:
		m.say("%s: no draft comment of mine, nothing to submit", number)
		return nil
	case m.dialogOpen(number + ": my review"):
		return nil
	}
	return m.openVerdict(msg.r, msg.pr, msg.n)
}

// openVerdict: the verdict picker, for my review of pr holding drafts
func (m *model) openVerdict(r, pr *board.Row, drafts int) tea.Cmd {
	number := "#" + itoa(pr.Number)
	mine := pr.Group == board.Iterate || pr.Group == board.Shipping
	var items []pickItem
	for _, v := range verdicts {
		if mine && v.event != "COMMENT" {
			continue // (my own: GitHub refuses them)
		}
		items = append(items, pickItem{label: v.label, value: v.event, glyph: v.glyph})
	}
	items = append(items, pickItem{label: "Discard", value: discard, glyph: dim.Render(gDiscard + " ")})
	count := dim.Render(" · " + plural(drafts, "draft"))
	m.picker = newPicker(r, bold.Render(number)+": verdict"+count, items, false, func(chosen []pickItem) tea.Cmd {
		it := chosen[0]
		if it.value == discard {
			return m.confirmDiscard(r, pr, drafts)
		}
		return m.writeSummary(r, pr, it, count)
	})
	return nil
}

// writeSummary: the review's summary asked (optional: Enter on nothing
// submits it), then the review submitted. count: its drafts', told after
// the verdict
func (m *model) writeSummary(r, pr *board.Row, verdict pickItem, count string) tea.Cmd {
	heading := bold.Render("#"+itoa(pr.Number)) + ": " + lower(verdict.label) + count
	cmd := m.openText(heading, "a summary, in markdown (optional)", func(text string) tea.Cmd {
		return m.postReview(r, pr, verdict.value, strings.TrimSpace(text))
	})
	m.ask.empty = true
	people, read := m.mentionsFor(pr)
	m.ask.people = people
	return tea.Batch(cmd, read)
}

// postReview: my review of pr submitted (event: its verdict), its row's
// tracker refreshed after (see doneMsg: its details fetched again)
func (m *model) postReview(r, pr *board.Row, event, text string) tea.Cmd {
	number, repo, done := itoa(pr.Number), pr.Repo, ""
	for _, v := range verdicts {
		if v.event == event {
			done = v.done
		}
	}
	tracker := reviewTracker(pr)
	return m.workOn(r, func() tea.Msg {
		out, err := m.sh("github_submit_review", repo, number, event, text)
		if err != nil {
			return doneMsg{note: "#" + number + ": not submitted: " + firstLine(cmp.Or(strings.TrimSpace(out), err.Error())), failed: true}
		}
		return doneMsg{note: "#" + number + ": " + done, rerun: []string{tracker}}
	})
}

// confirmDiscard: my pending review on pr discarded, once confirmed (y;
// n, esc: kept)
func (m *model) confirmDiscard(r, pr *board.Row, drafts int) tea.Cmd {
	number := "#" + itoa(pr.Number)
	gone := " go with it: only you saw them, nothing gets them back."
	if drafts == 1 {
		gone = " goes with it: only you saw it, nothing gets it back."
	}
	lines := []string{"Its " + plural(drafts, "draft") + gone}
	m.confirm = &confirm{about: syncKey(r), title: number + ": discard my pending review", lines: lines, yes: "Discard it",
		onYes: func() tea.Cmd {
			repo, n, tracker := pr.Repo, itoa(pr.Number), reviewTracker(pr)
			return m.workOn(r, func() tea.Msg {
				out, err := m.sh("github_discard_review", repo, n)
				if err != nil {
					return doneMsg{note: number + ": not discarded: " + firstLine(cmp.Or(strings.TrimSpace(out), err.Error())), failed: true}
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
