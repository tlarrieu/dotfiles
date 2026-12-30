package main

import (
	"cmp"
	"encoding/json"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
)

// Descriptions edited in neovim, on a file of their own: a pull request's
// (mine only: GitHub lets its author edit) or a ticket's. The title is the
// first line, then a blank line, then the description. :wq saves, shown at
// once. Failing, it's taken back, the text kept for the next c. :q does nothing.

type described struct {
	err          error
	key          string // its row's syncKey
	file, beside string
	save         func(title, body string) tea.Cmd
	was          string    // as fetched
	at           time.Time // the file's, as given; zero: its text is was
}

// undescribed: a text not saved, and what it was written over
type undescribed struct{ text, was string }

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
		if d == nil || !d.has() {
			m.say("%s: not fetched yet", r.Ticket.ID)
			return nil
		}
		id, title, body := r.Ticket.ID, cmp.Or(d.Issue.Title, r.Ticket.Title), d.Issue.Description
		return m.describe(syncKey(r), title, body, func(t, b string) tea.Cmd {
			fields := map[string]any{}
			if t != strings.TrimSpace(title) {
				fields["title"] = t
			}
			if b != strings.TrimSpace(body) {
				fields["description"] = b
			}
			helper, over := "linear_save", []string{}
			if _, ok := fields["description"]; ok {
				helper, over = "linear_describe", []string{body}
			}
			data, _ := json.Marshal(fields)
			apply := func(t, b string) func() {
				return func() { d.Issue.Title, d.Issue.Description = t, b }
			}
			return m.describeSave(r, id, t, apply(t, b), m.undescribe(r, title, body, t, b, apply(title, body)), helper, append([]string{id, string(data)}, over...)...)
		})
	case r.Head != nil:
		return m.describeProject(r)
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
		return m.describe(syncKey(r), title, body, func(t, b string) tea.Cmd {
			apply := func(t, b string) func() { return func() { d.Description = b } }
			named := t
			if t == strings.TrimSpace(title) {
				named = ""
			}
			return m.describeSave(pr, pr.Label(), t, apply(t, b), m.undescribe(r, title, body, t, b, apply(title, body)),
				"github_edit_pr", repo, number, named, b, body)
		})
	}
	return nil
}

// undescribe: undo, and the text kept for the next c
func (m *model) undescribe(r *board.Row, title, body, t, b string, undo func()) func() {
	key, u := syncKey(r), undescribed{describeText(t, b), describeText(title, body)}
	return func() {
		undo()
		m.keepUndescribed(key, u)
	}
}

func (m *model) keepUndescribed(key string, u undescribed) {
	if m.undescribed == nil {
		m.undescribed = map[string]undescribed{}
	}
	m.undescribed[key] = u
}

func describeFile(text string) (string, error) {
	f, err := os.CreateTemp("", "deck-description-*.md")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// describe: a text not saved before comes back; its description changed
// meanwhile: compared with it, to bring over what's worth it.
func (m *model) describe(key, title, body string, save func(title, body string) tea.Cmd) tea.Cmd {
	msg := described{key: key, save: save, was: describeText(title, body)}
	kept, ok := m.undescribed[key]
	text := msg.was
	if ok {
		text = kept.text
	}
	var err error
	if msg.file, err = describeFile(text); err == nil && ok && kept.was != msg.was {
		msg.beside, err = describeFile(msg.was)
	}
	if err != nil {
		os.Remove(msg.file)
		m.failed("No file to edit it in: %v", err)
		return nil
	}
	if ok { // :wq unchanged saves it, :q doesn't: told apart by its time alone
		msg.at = time.Unix(1, 0)
		_ = os.Chtimes(msg.file, msg.at, msg.at)
	}
	return m.editFile(msg.file, msg.beside, func(err error) tea.Msg {
		msg.err = err
		return msg
	})
}

func (m *model) gotDescribed(msg described) tea.Cmd {
	m.nvimUp = false
	data, err := os.ReadFile(msg.file)
	info, serr := os.Stat(msg.file)
	unwritten := !msg.at.IsZero() && serr == nil && info.ModTime().Equal(msg.at)
	os.Remove(msg.file)
	if msg.beside != "" {
		os.Remove(msg.beside)
	}
	switch {
	case msg.err != nil:
		m.failed("nvim: %v", msg.err)
		return tea.EnableMouseCellMotion
	case err != nil:
		m.failed("Not saved: %v", err)
		return tea.EnableMouseCellMotion
	case unwritten:
		m.say("Not saved: c again to go back to it")
		return tea.EnableMouseCellMotion
	}
	delete(m.undescribed, msg.key)
	if string(data) == msg.was {
		return tea.EnableMouseCellMotion
	}
	title, body := describedText(string(data))
	if title == "" {
		if body == "" {
			m.failed("No title: nothing saved")
			return tea.EnableMouseCellMotion
		}
		m.keepUndescribed(msg.key, undescribed{string(data), msg.was})
		m.failed("No title: nothing saved (c again: back to it)")
		return tea.EnableMouseCellMotion
	}
	if was, wasBody := describedText(msg.was); title == was && body == wasBody {
		return tea.EnableMouseCellMotion
	}
	return tea.Batch(tea.EnableMouseCellMotion, msg.save(title, body))
}

// describeSave: applies the written text at once, saves it through helper,
// and undoes it if that fails, telling why.
func (m *model) describeSave(r *board.Row, what, title string, apply, undo func(), helper string, args ...string) tea.Cmd {
	apply()
	unedit := m.editNow(syncKey(r), func(r *board.Row) {
		r.Title = title
		if r.Ticket != nil {
			r.Ticket.Title = title
		}
		if r.Head != nil {
			r.Head.Name = title
		}
	})
	sh := m.sh
	return m.post(r, func() (string, error) { return sh(helper, args...) }, what+": not saved (c again: back to it): ", func() { undo(); unedit() }, true)
}
