package main

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// gs on a pull request of mine, open: a draft marked ready for review, else
// turned back into a draft, once confirmed (see github_ready); its row
// refreshed (it alone, as toggleQueue's)
func (m *model) toggleDraft(r *board.Row) tea.Cmd {
	switch {
	case r.Group == board.Review:
		m.say("#%d: someone else's, its draft theirs to tell", r.Number)
		return nil
	case r.Stage != board.StOpen && r.Stage != board.StAuto:
		m.say("#%d: not open (queued, merged): no draft to make", r.Number)
		return nil
	}
	pr := fmt.Sprintf("%s#%d", r.Repo, r.Number)
	c := &confirm{title: pr, yes: "Mark it ready for review", lines: []string{"A draft now: its reviewers get asked."}}
	args, done := []string{r.Repo, itoa(r.Number)}, "ready for review"
	if !r.Draft {
		c.yes, c.lines, done = "Turn it back into a draft", []string{"Open for review now: it can't be merged as a draft."}, "a draft again"
		args = append(args, "undo")
	}
	c.onYes = func() tea.Cmd {
		return m.workOn(r, func() tea.Msg {
			if _, err := m.sh("github_ready", args...); err != nil {
				return doneMsg{note: pr + ": not " + done + ": " + err.Error(), failed: true}
			}
			return doneMsg{note: pr + ": " + done, rerun: []string{"merge-queue --pr " + pr}}
		})
	}
	m.confirm = c
	return nil
}
