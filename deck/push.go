package main

import (
	"encoding/json"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/clean"
	"deck/work"
)

// pushing: r's commits on their way: its edit stays past that, until listed
func (m *model) pushing(r *board.Row) bool { return r.Pushing > 0 && m.syncing[syncKey(r)] > 0 }

type toPushMsg struct {
	r   *board.Row
	dir string
	p   work.Push
}

// push: r's branch, mine, on no pull request's row: no agent, its commits
// shown first
func (m *model) push(r *board.Row) tea.Cmd {
	if r.Backup || m.busyOn(r) {
		return nil
	}
	if cmd, ok := m.pushAgain(r); ok {
		return cmd
	}
	args := []string{m.checkoutOf(r)}
	if args[0] == "" {
		if r.Branch == "" || r.Home == "" {
			m.say("%s: no branch to push", r.Label())
			return nil
		}
		args = []string{r.Home, r.Branch}
	}
	sh := m.sh
	return func() tea.Msg {
		msg := toPushMsg{r: r, dir: args[0]}
		out, err := sh("work_to_push", args...)
		if err == nil {
			err = clean.Unmarshal([]byte(out), &msg.p)
		}
		if err != nil {
			return noteMsg{"Not pushed: " + firstLine(err.Error()), true}
		}
		return msg
	}
}

// pushShown: how many commits are listed
const pushShown = 10

func commitLines(commits []work.Commit, most int) []string {
	var out []string
	for i, c := range commits {
		if i == most-1 && len(commits) > most {
			return append(out, dim.Render(fmt.Sprintf("and %d more", len(commits)-i)))
		}
		out = append(out, dim.Render(c.ID)+" "+c.Subject)
	}
	return out
}

func (m *model) gotToPush(msg toPushMsg) {
	r, p := msg.r, msg.p
	if len(p.Commits) == 0 {
		why := ""
		if p.Changed > 0 {
			why = " (" + plural(p.Changed, "file") + " not committed)"
		}
		m.say("%s: nothing to push%s", p.Branch, why)
		return
	}
	if m.dialogOpen("The push") {
		return
	}
	lines, yes := commitLines(p.Commits, pushShown), "Push"
	if p.At == "" {
		lines = append(lines, "", "A new branch on "+p.To[:len(p.To)-len(p.Branch)-1]+".")
	}
	if n := len(p.Replaced); n > 0 {
		yes = "Force push"
		lines = append(append(lines, "", yellow.Render("Replaced on "+p.To+": "+plural(n, "commit"))), commitLines(p.Replaced, pushShown/2)...)
	}
	if p.Changed > 0 {
		lines = append(lines, "", dim.Render(plural(p.Changed, "file")+" not committed: not pushed."))
	}
	m.confirm = &confirm{about: syncKey(r), title: headed("push "+plural(len(p.Commits), "commit")+" to ", p.To), lines: lines, most: 100, yes: yes,
		onYes: func() tea.Cmd { return m.verified(r, "", func() tea.Cmd { return m.pushNow(r, msg.dir, p) }) }}
}

func (m *model) pushNow(r *board.Row, dir string, p work.Push) tea.Cmd {
	data, _ := json.Marshal(p)
	edit := func(r *board.Row) {
		r.Ahead, r.Unpushed, r.Pushing = 0, false, len(p.Commits)
		if r.Session == "" && r.Changed == 0 {
			r.SetLevel(board.None)
		}
	}
	undo := m.editNow(syncKey(r), edit)
	counted := func(ahead int) { // an agent's row: its count goes over the tracker's
		if c, ok := m.counts[dir]; ok {
			c.changes.Ahead = ahead
			m.counts[dir] = c
			m.tellCounts()
		}
	}
	was := m.counts[dir].changes.Ahead
	counted(0)
	saved := func() {
		if m.pushedAt == nil {
			m.pushedAt = map[string]time.Time{}
		}
		m.pushedAt[dir] = time.Now()
		counted(0) // counted again meanwhile, maybe
	}
	sh := m.sh
	return m.workOn(r, func() tea.Msg {
		if _, err := sh("work_push", dir, string(data)); err != nil {
			return doneMsg{note: p.Branch + ": not pushed: " + err.Error(), failed: true, undo: func() { undo(); counted(was) }}
		}
		return doneMsg{note: plural(len(p.Commits), "commit") + " pushed to " + p.To, saved: saved, rerun: []string{"local-work"}, edit: edit, shown: true}
	})
}
