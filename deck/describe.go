package main

import (
	"cmp"
	"encoding/json"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Descriptions edited in neovim, on a file of their own: a pull request's
// (mine only: GitHub lets its author edit) or a ticket's. The title is the
// first line, then a blank line, then the description. :wq saves, shown at
// once, taken back if it fails. :q does nothing.

type described struct {
	err  error
	file string
	save func(title, body string) tea.Cmd
	was  string
}

func describeText(title, body string) string {
	return strings.TrimSpace(title) + "\n\n" + strings.TrimSpace(body) + "\n"
}

// describedText: the title on the first line, the description after it, its
// blank lines trimmed.
func describedText(text string) (title, body string) {
	title, body, _ = strings.Cut(strings.TrimLeft(text, "\n"), "\n")
	return strings.TrimSpace(title), strings.TrimSpace(body)
}

// editDescription: what c does on a pull request's Overview tab, or a
// ticket's Ticket tab.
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

func (m *model) describe(title, body string, save func(title, body string) tea.Cmd) tea.Cmd {
	f, err := os.CreateTemp("", "deck-description-*.md")
	if err != nil {
		m.failed("No file to edit it in: %v", err)
		return nil
	}
	text := describeText(title, body)
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		m.failed("No file to edit it in: %v", err)
		return nil
	}
	file := f.Name()
	return m.editFile(file, func(err error) tea.Msg {
		return described{err: err, file: file, save: save, was: text}
	})
}

func (m *model) gotDescribed(msg described) tea.Cmd {
	m.nvimUp = false
	data, err := os.ReadFile(msg.file)
	os.Remove(msg.file)
	switch {
	case msg.err != nil:
		m.failed("nvim: %v", msg.err)
		return tea.EnableMouseCellMotion
	case err != nil:
		m.failed("Not saved: %v", err)
		return tea.EnableMouseCellMotion
	case string(data) == msg.was:
		return tea.EnableMouseCellMotion
	}
	title, body := describedText(string(data))
	if title == "" {
		m.failed("No title: nothing saved")
		return tea.EnableMouseCellMotion
	}
	if was, wasBody := describedText(msg.was); title == was && body == wasBody {
		return tea.EnableMouseCellMotion
	}
	return tea.Batch(tea.EnableMouseCellMotion, msg.save(title, body))
}

// describeSave: applies the written text at once, saves it through helper,
// and undoes it if that fails, telling why.
func (m *model) describeSave(r *board.Row, what string, apply, undo func(), helper string, args ...string) tea.Cmd {
	apply()
	sh := m.sh
	return m.post(r, func() (string, error) { return sh(helper, args...) }, what+": not saved: ", undo)
}
