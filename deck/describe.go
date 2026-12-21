package main

import (
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// c on a pull request's Overview tab (mine: GitHub lets its
// author), on a ticket's Ticket tab (anyone's): its title and description
// in neovim, on a file of their own: the title its first line, a blank
// line, the description. Written and quit (:wq): what changed saved
// (GitHub: github_edit_pr; Linear: linear_save), shown at once, taken back
// if it fails; quit unwritten (:q), nothing changed: nothing done

// described: neovim over, on the file what's written in
type described struct {
	err  error
	file string
	save func(title, body string) tea.Cmd // what's written, saved
	was  string                           // the file as written for it
}

// describeText: the file neovim edits, a title and a description
func describeText(title, body string) string {
	return strings.TrimSpace(title) + "\n\n" + strings.TrimSpace(body) + "\n"
}

// describedText: what's written in describeText's file: its first line the
// title, the rest (its blank lines around trimmed) the description
func describedText(text string) (title, body string) {
	title, body, _ = strings.Cut(strings.TrimLeft(text, "\n"), "\n")
	return strings.TrimSpace(title), strings.TrimSpace(body)
}

// editDescription: c on a pull request's Overview tab, the Ticket tab
func (m *model) editDescription(r *board.Row) tea.Cmd {
	switch {
	case r.Ticket != nil:
		d := m.tickets[r.Ticket.ID]
		if d == nil || d.at.IsZero() && !d.static || d.err != "" {
			m.say("%s: not fetched yet", r.Ticket.ID)
			return nil
		}
		id, title, body := r.Ticket.ID, cmp.Or(d.Issue.Title, r.Ticket.Title), d.Issue.Description
		return m.describe(title, body, func(t, b string) tea.Cmd {
			fields := map[string]any{}
			if t != strings.TrimSpace(title) {
				fields["title"] = t
			}
			if b != strings.TrimSpace(body) {
				fields["description"] = b
			}
			data, _ := json.Marshal(fields)
			apply := func(t, b string) func() {
				return func() { d.Issue.Title, d.Issue.Description, r.Ticket.Title = t, b, t }
			}
			return m.describeSave(r, id, apply(t, b), apply(title, body), "linear_save", id, string(data))
		})
	case prRow(r):
		pr := detailRow(r)
		d := m.details[detailKey(r)]
		if pr.Group != board.Iterate && pr.Group != board.Shipping {
			m.say("Not mine: its author edits its description")
			return nil
		}
		if d == nil || d.at.IsZero() && !d.static {
			m.say("%s: not fetched yet", pr.Label())
			return nil
		}
		title, body := pr.Title, d.Description
		repo, number := pr.Repo, itoa(pr.Number)
		return m.describe(title, body, func(t, b string) tea.Cmd {
			apply := func(t, b string) func() { return func() { pr.Title, d.Description = t, b } }
			return m.describeSave(r, pr.Label(), apply(t, b), apply(title, body), "github_edit_pr", repo, number, t, b)
		})
	}
	return nil
}

// describe: title and body in neovim, on a file of their own; save, what's
// written once changed
func (m *model) describe(title, body string, save func(title, body string) tea.Cmd) tea.Cmd {
	f, err := os.CreateTemp("", "deck-description-*.md")
	if err != nil {
		m.warn("No file to edit it in: %v", err)
		return nil
	}
	text := describeText(title, body)
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		m.warn("No file to edit it in: %v", err)
		return nil
	}
	c := exec.Command("nvim", f.Name())
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr // (the terminal itself, not Bubble Tea's piped output: neovim would draw at 80x24)
	m.nvimUp, m.title = true, nvimTitle
	file := f.Name()
	return tea.Sequence(tea.SetWindowTitle(nvimTitle), m.exec(c, func(err error) tea.Msg {
		return described{err: err, file: file, save: save, was: text}
	}))
}

// gotDescribed: neovim over: what's written saved, once changed
func (m *model) gotDescribed(msg described) tea.Cmd {
	m.nvimUp = false
	data, err := os.ReadFile(msg.file)
	os.Remove(msg.file)
	switch {
	case msg.err != nil:
		m.warn("nvim: %v", msg.err)
		return tea.EnableMouseCellMotion
	case err != nil:
		m.warn("Not saved: %v", err)
		return tea.EnableMouseCellMotion
	case string(data) == msg.was:
		m.say("Unchanged: nothing saved")
		return tea.EnableMouseCellMotion
	}
	title, body := describedText(string(data))
	if title == "" {
		m.warn("No title: nothing saved")
		return tea.EnableMouseCellMotion
	}
	if was, wasBody := describedText(msg.was); title == was && body == wasBody {
		m.say("Unchanged: nothing saved")
		return tea.EnableMouseCellMotion
	}
	return tea.Batch(tea.EnableMouseCellMotion, msg.save(title, body))
}

// describeSave: the title and description written, shown at once
// (apply), saved through helper; failing, taken back (undo), why told
func (m *model) describeSave(r *board.Row, what string, apply, undo func(), helper string, args ...string) tea.Cmd {
	apply()
	sh, key, row := m.sh, syncKey(r), r.Key
	m.hold(key)
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		out, err := sh(helper, args...)
		if err != nil {
			why := firstLine(cmp.Or(strings.TrimSpace(out), err.Error()))
			return commentedMsg{key: key, row: row, note: what + ": not saved: " + why, failed: true, undo: undo}
		}
		return commentedMsg{key: key, row: row, note: what + ": description saved", rerun: commentTrackers(r)}
	})
}
