package main

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// prStatus: s on a pull request of mine: a picker of its lifecycle, in
// order, the current state marked now: a draft, ready for review, the
// merge step as the queue allows it (r.Merge: out, to join it, its
// concerns checked first; in, to leave it; page, not ready for it: its
// page's merge box), then closed (asked first); a closed one, opened
// again. The cursor on the next sensible step (see below). What can't be done now, dimmed, its note why. Someone else's, a
// merged one: why not, no picker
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
	pr := fmt.Sprintf("%s#%d", r.Repo, r.Number)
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
			return nil // (as it is)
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
	// The cursor on the next sensible step: the first item past the current
	// state's to pick now, Close never (none: on the current state)
	for i := at + 1; i < len(items); i++ {
		if !items[i].off && items[i].value != "close" {
			at = i
			break
		}
	}
	m.picker.sel = at
	return nil
}

// change: helper run on r's behalf, done told once it is, else failed with
// why; then its trackers rerun, edit on its row until they list it again
func (m *model) change(r *board.Row, what, done, failed string, rerun []string, edit func(*board.Row), helper string, args ...string) tea.Cmd {
	return m.workOn(r, func() tea.Msg {
		if _, err := m.sh(helper, args...); err != nil {
			return doneMsg{note: what + ": " + failed + ": " + err.Error(), failed: true}
		}
		return doneMsg{note: what + ": " + done, rerun: rerun, edit: edit}
	})
}

// setDraft: r turned into a draft, else marked ready for review (see
// github_ready); its row refreshed (it alone, as toggleQueue's)
func (m *model) setDraft(r *board.Row, pr string, draft bool) tea.Cmd {
	args, done := []string{r.Repo, itoa(r.Number)}, "ready for review"
	if draft {
		args, done = append(args, "undo"), "a draft again"
	}
	return m.change(r, pr, done, "not "+done, []string{"merge-queue --pr " + pr},
		func(r *board.Row) { r.Draft = draft }, "github_ready", args...)
}

// closePR: r closed, once confirmed, else opened again (see
// github_close); its row refreshed, closed meanwhile (s: Reopen)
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
