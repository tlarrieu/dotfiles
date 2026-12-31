package main

import (
	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// prStatus: the cursor starts on the next sensible step; Close is never it.
// Not-now items are dimmed, with why. Someone else's, or merged: no picker.
func (m *model) prStatus(r *board.Row) tea.Cmd {
	switch {
	case r.Group == board.Review:
		m.say("#%d: someone else's, its state theirs to tell", r.Number)
		return nil
	case r.Stage == board.StDeploying || r.Stage == board.StDeployed:
		m.say("#%d: merged, nothing to change", r.Number)
		return nil
	case m.busyOn(r):
		return nil
	}
	pr := prName(r)
	queued := r.Stage == board.StQueued
	var items []pickItem
	add := func(value, label, glyph string, now bool, off string) {
		it := pickItem{label: label, value: value, glyph: glyph}
		switch {
		case off != "":
			it.off, it.note = true, off
		case now:
			it.note = "now"
		}
		items = append(items, it)
	}
	sel := func() int { return max(len(items)-1, 0) }
	at := 0
	if r.Closed {
		add("closed", "Closed", red.Render(gPullClosed+" "), true, "")
		add("reopen", "Reopen", green.Render(gPullRequest+" "), false, "")
	} else {
		inQueue := ""
		if queued {
			inQueue = "in the merge queue: leave it first"
		}
		add("draft", "Draft", faceGlyph("DRAFT"), r.Draft, inQueue)
		if r.Draft {
			at = sel()
		}
		add("ready", "Ready for review", green.Render(gPullRequest+" "), !r.Draft && !queued, inQueue)
		if !r.Draft && !queued {
			at = sel()
		}
		q := ""
		if r.Merge != nil {
			q = r.Merge.Queue
		}
		switch {
		case r.Draft:
			add("queue", "Merge when ready", faceGlyph("QUEUED"), false, "a draft: ready for review first")
		case q == "in":
			add("dequeue", "Leave the merge queue", faceGlyph("QUEUED"), false, "")
			at = sel()
		case q == "out":
			add("queue", "Merge when ready", faceGlyph("QUEUED"), false, "")
		case q == "page":
			add("page", "Merge on GitHub", faceGlyph("MERGED"), false, "")
		}
		add("close", "Close", red.Render(gPullClosed+" "), false, "")
	}
	title := headed("status on ", rowRef(r))
	if queued {
		title += dim.Render(" · in the merge queue")
	}
	m.picker = newPicker(r, title, items, false, func(chosen []pickItem) tea.Cmd {
		to := chosen[0]
		if to.note == "now" {
			return nil
		}
		switch to.value {
		case "draft", "ready":
			return m.setDraft(r, pr, to.value == "draft")
		case "queue", "dequeue", "page":
			return m.merge(r)
		case "close", "reopen":
			return m.closePR(r, pr, to.value == "reopen")
		}
		return nil
	}).fixedChoices()
	for i := at + 1; i < len(items); i++ {
		if !items[i].off && items[i].value != "close" {
			at = i
			break
		}
	}
	m.picker.sel = at
	return nil
}

// change: its row edited at once, as it was should it fail, until the trackers
// list it again.
func (m *model) change(r *board.Row, what, done, failed string, rerun []string, edit func(*board.Row), helper string, args ...string) tea.Cmd {
	return m.changeOr(r, what, done, failed, rerun, edit, nil, helper, args...)
}

// changeOr: change, and back should it fail, its command run then (nil:
// nothing more)
func (m *model) changeOr(r *board.Row, what, done, failed string, rerun []string, edit func(*board.Row), back func() tea.Cmd, helper string, args ...string) tea.Cmd {
	undo := m.editNow(syncKey(r), edit)
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh(helper, args...); err != nil {
			return doneMsg{note: what + ": " + failed + ": " + err.Error(), failed: true, undo: undo, back: back}
		}
		return doneMsg{note: what + ": " + done, rerun: rerun, edit: edit, shown: true}
	})
}

// setDraft: r's row alone refreshed.
func (m *model) setDraft(r *board.Row, pr string, draft bool) tea.Cmd {
	args, done := []string{r.Repo, itoa(r.Number)}, "ready for review"
	if draft {
		args, done = append(args, "undo"), "a draft again"
	}
	return m.change(r, pr, done, "not "+done, []string{"merge-queue --pr " + pr},
		func(r *board.Row) {
			r.Draft = draft
			switch { // its face; a conflict matters more
			case draft && r.Review != "CONFLICT":
				r.Review = "DRAFT"
			case !draft && r.Review == "DRAFT":
				r.Review = "REVIEW_REQUIRED"
			}
		}, "github_ready", args...)
}

// closePR: its row refreshed; s reads Reopen while it's closed.
func (m *model) closePR(r *board.Row, pr string, reopen bool) tea.Cmd {
	run := func() tea.Cmd {
		args, done := []string{r.Repo, itoa(r.Number)}, "closed"
		if reopen {
			args, done = append(args, "reopen"), "opened again"
		}
		return m.change(r, pr, done, "not "+done, []string{"merge-queue --pr " + pr},
			func(r *board.Row) { r.Closed = !reopen }, "github_close", args...)
	}
	if reopen {
		return run()
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("close ", rowRef(r)), yes: "Close it", lines: []string{"Closed without merging: s on it opens it again."}, onYes: run}
	return nil
}
