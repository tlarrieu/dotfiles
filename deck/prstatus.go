package main

import (
	"deck/board"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"

	tea "github.com/charmbracelet/bubbletea"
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
	var items []ui.PickItem
	add := func(value, label, glyph string, now bool, off string) {
		it := ui.PickItem{Label: label, Value: value, Glyph: glyph}
		switch {
		case off != "":
			it.Off, it.Note = true, off
		case now:
			it.Note = "now"
		}
		items = append(items, it)
	}
	sel := func() int { return max(len(items)-1, 0) }
	at := 0
	if r.Closed {
		add("closed", "Closed", theme.Red.Render(glyphs.PullClosed+" "), true, "")
		add("reopen", "Reopen", theme.Green.Render(glyphs.PullRequest+" "), false, "")
	} else {
		inQueue := ""
		if queued {
			inQueue = "in the merge queue: leave it first"
		}
		add("draft", "Draft", faceGlyph("DRAFT"), r.Draft, inQueue)
		if r.Draft {
			at = sel()
		}
		add("ready", "Ready for review", theme.Green.Render(glyphs.PullRequest+" "), !r.Draft && !queued, inQueue)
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
		add("close", "Close", theme.Red.Render(glyphs.PullClosed+" "), false, "")
	}
	title := headed("status on ", rowRef(r))
	if queued {
		title += theme.Dim.Render(" · in the merge queue")
	}
	m.picker = newPicker(r, title, items, false, func(chosen []ui.PickItem) tea.Cmd {
		to := chosen[0]
		if to.Note == "now" {
			return nil
		}
		switch to.Value {
		case "draft", "ready":
			return m.setDraft(r, pr, to.Value == "draft")
		case "queue", "dequeue", "page":
			return m.merge(r)
		case "close", "reopen":
			return m.closePR(r, pr, to.Value == "reopen")
		}
		return nil
	}).FixedChoices()
	for i := at + 1; i < len(items); i++ {
		if !items[i].Off && items[i].Value != "close" {
			at = i
			break
		}
	}
	m.picker.Sel = at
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
