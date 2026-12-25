package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/files"
	"deck/source"
)

// Notes: my own words on a row, in markdown, kept on disk until cleared.
// Mine alone, never sent; agents read and write them too, with deck note.

// notesDir: a file each, named by noteKey.
func notesDir() string { return filepath.Join(source.StateHome(), "deck", "notes") }

// noteFile: the key escaped (pr:o/r#1 is pr:o%2Fr%231.md), read back as is.
func noteFile(dir, key string) string { return filepath.Join(dir, url.PathEscape(key)+".md") }

// noteKey: a ticket's, on either of its rows; a pull request's, on its
// checkouts' rows too; else the row's own.
func noteKey(r *board.Row) string {
	switch {
	case r.Ticket != nil:
		return board.TicketKey(r.Ticket.ID)
	case r.Issue != nil:
		return r.Key
	}
	r = detailRow(r)
	switch {
	case r.Number != 0 && r.Repo != "":
		return "pr:" + r.Repo + "#" + itoa(r.Number)
	}
	return r.Key
}

// rowRef: what a dialog or an agent's prompt names r by: its ticket, its
// Sentry issue, its pull request, its checkout, else its title.
func rowRef(r *board.Row) string {
	switch {
	case r.Ticket != nil:
		return r.Ticket.ID
	case r.Issue != nil:
		return r.Issue.Short
	}
	switch p := detailRow(r); {
	case p.Number != 0 && p.Repo != "":
		return p.Repo + "#" + itoa(p.Number)
	case r.Dir != "":
		return filepath.Base(r.Dir)
	}
	return cut(r.Title, 60)
}

// loadNotes: by key; notes.json beside dir, the old format, is migrated in.
func loadNotes(dir string) map[string]string {
	migrateNotes(dir)
	out := map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || e.IsDir() {
			continue
		}
		key, err := url.PathUnescape(name)
		data, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if text := strings.TrimSpace(string(data)); err == nil && rerr == nil && text != "" {
			out[key] = text
		}
	}
	return out
}

func migrateNotes(dir string) {
	old := filepath.Join(filepath.Dir(dir), "notes.json")
	data, err := os.ReadFile(old)
	if err != nil {
		return
	}
	var notes map[string]string
	if json.Unmarshal(data, &notes) != nil {
		return
	}
	for key, text := range notes {
		if _, err := os.Stat(noteFile(dir, key)); errors.Is(err, fs.ErrNotExist) {
			if writeNote(dir, key, text) != nil {
				return // kept: tried again next time
			}
		}
	}
	_ = os.Remove(old)
}

// writeNote: "" removes its file.
func writeNote(dir, key, text string) error {
	file := noteFile(dir, key)
	if text = strings.TrimSpace(text); text == "" {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return files.Write(file, []byte(text+"\n"), 0o600)
}

// notesMsg: the notes, read again after an agent wrote one.
type notesMsg map[string]string

// watchNotes sends p the notes again as their files change, an agent's deck
// note too.
func watchNotes(p *tea.Program, dir string) {
	watch(map[string]string{dir: "notes"}, time.Hour, nil, func([]string) { p.Send(notesMsg(loadNotes(dir))) })
}

// noteOf: "" for none.
func (m *model) noteOf(r *board.Row) string {
	if r == nil {
		return ""
	}
	return m.notes[noteKey(r)]
}

// annotate: A: the note edited in the prompt; saved empty: cleared.
func (m *model) annotate(r *board.Row) tea.Cmd {
	if r == nil {
		return nil
	}
	key, old := noteKey(r), m.noteOf(r)
	cmd := m.openText(rowRef(r), "a note, in markdown (empty: cleared)", func(text string) tea.Cmd {
		if text == strings.TrimSpace(old) {
			return nil
		}
		return m.setNote(key, text)
	})
	m.ask.lead = dim.Render("note on ")
	m.ask.glyphPrompt(gAnnotation)
	m.ask.empty = true
	m.ask.dropped = func() (string, func()) { // ctrl+c clears the note; ctrl+z gives it back.
		if old == "" {
			return "Note discarded", nil
		}
		m.setNote(key, "")
		return "Note cleared", func() { m.setNote(key, old) }
	}
	m.ask.input.SetValue(old)
	return cmd
}

// setNote: kept at once; notesDir "" (tests): not kept.
func (m *model) setNote(key, text string) tea.Cmd {
	if m.notes == nil {
		m.notes = map[string]string{}
	}
	if text == "" {
		delete(m.notes, key)
	} else {
		m.notes[key] = text
	}
	if m.notesDir == "" {
		return nil
	}
	if err := writeNote(m.notesDir, key, text); err != nil {
		m.failed("Note: not saved: %s", err.Error())
	}
	return nil
}

var (
	prURL      = regexp.MustCompile(`^https?://github\.com/([\w.-]+/[\w.-]+)/pull/(\d+)`)
	ticketURL  = regexp.MustCompile(`^https?://linear\.app/[\w.-]+/issue/([A-Za-z][A-Za-z0-9]*-\d+)`)
	prRef      = regexp.MustCompile(`^([\w.-]+/[\w.-]+)#(\d+)$`)
	ticketID   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-\d+$`)
	sentryRef  = regexp.MustCompile(`^sentry:\S+$`)
	errNoRow   = errors.New("which row? none given (--on), and not an agent deck started on one")
	errBadRow  = errors.New("not a row deck knows: a ticket (INV-31, its Linear link), a pull request (owner/repo#123, its GitHub link), a Sentry issue (sentry:<id>)")
	errBadNote = errors.New("nothing to write: the note's text as arguments, or on stdin")
)

// noteTarget: a row as named (ticket id or link, owner/repo#number or link,
// a key as deck has it), to its note key.
func noteTarget(row string) (string, error) {
	row = strings.TrimSpace(row)
	if row == "" {
		return "", errNoRow
	}
	if rest, ok := strings.CutPrefix(row, "pr:"); ok {
		row = rest
	}
	if rest, ok := strings.CutPrefix(row, "linear:"); ok {
		row = rest
	}
	switch m := prURL.FindStringSubmatch(row); {
	case m != nil:
		return "pr:" + m[1] + "#" + m[2], nil
	case ticketURL.MatchString(row):
		return board.TicketKey(strings.ToUpper(ticketURL.FindStringSubmatch(row)[1])), nil
	case prRef.MatchString(row):
		return "pr:" + row, nil
	case ticketID.MatchString(row):
		return board.TicketKey(strings.ToUpper(row)), nil
	case sentryRef.MatchString(row):
		return row, nil
	}
	return "", errBadRow
}
