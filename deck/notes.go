package main

import (
	"deck/board"
	"deck/notes"
	"deck/theme"
	"deck/ui"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func notesDir() string { return notes.Dir() }

func noteFile(dir, key string) string { return notes.File(dir, key) }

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
		return "pr:" + prName(r)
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
		return prName(p)
	case r.Dir != "":
		return filepath.Base(r.Dir)
	}
	return ui.Cut(r.Title, 60)
}

// loadNotes: by key; notes.json beside dir, the old format, is migrated in.
func loadNotes(dir string) map[string]string {
	migrateNotes(dir)
	return notes.Load(dir)
}

func migrateNotes(dir string) {
	file := filepath.Join(filepath.Dir(dir), "notes.json")
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var old map[string]string
	if json.Unmarshal(data, &old) != nil {
		return
	}
	for key, text := range old {
		if _, err := os.Stat(noteFile(dir, key)); errors.Is(err, fs.ErrNotExist) {
			if writeNote(dir, key, text) != nil {
				return // kept: tried again next time
			}
		}
	}
	_ = os.Remove(file)
}

func writeNote(dir, key, text string) error { return notes.Write(dir, key, text) }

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
		return m.setNote(key, old, text)
	})
	m.ask.lead = theme.Dim.Render("note on ")
	m.ask.glyphPrompt(gAnnotation)
	m.ask.empty = true
	m.ask.dropped = func() (string, func()) { // ctrl+c clears the note; ctrl+z gives it back.
		if old == "" {
			return "Note discarded", nil
		}
		m.setNote(key, old, "")
		return "Note cleared", func() { m.setNote(key, "", old) }
	}
	m.ask.input.SetValue(old)
	m.backTo("note\x00" + key)
	return cmd
}

// setNote: text, written from was: what came in the note meanwhile stays.
func (m *model) setNote(key, was, text string) tea.Cmd {
	return m.editNote(key, func(now string) string { return notes.Merge(was, text, now) })
}

// editNote: kept at once, from what it is on disk; notesDir "" (tests): not
// kept.
func (m *model) editNote(key string, edit func(string) string) tea.Cmd {
	if m.notes == nil {
		m.notes = map[string]string{}
	}
	text := edit(m.notes[key])
	if m.notesDir != "" {
		if err := notes.Update(m.notesDir, key, func(now string) string {
			text = edit(now)
			return text
		}); err != nil {
			m.failed("Note: not saved: %s", err.Error())
		}
	}
	if text == "" {
		delete(m.notes, key)
	} else {
		m.notes[key] = text
	}
	return nil
}

var (
	prURL      = regexp.MustCompile(`^https?://github\.com/([\w.-]+/[\w.-]+)/pull/(\d+)`)
	ticketURL  = regexp.MustCompile(`^https?://linear\.app/[\w.-]+/issue/([A-Za-z][A-Za-z0-9]*-\d+)`)
	prRef      = regexp.MustCompile(`^([\w.-]+/[\w.-]+)#(\d+)$`)
	ticketID   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-\d+$`)
	ownKey     = regexp.MustCompile(`^(sentry|project):\S+$`)
	errNoRow   = errors.New("which row? none given (--on), and not an agent deck started on one")
	errBadRow  = errors.New("not a row deck knows: a ticket (INV-31, its Linear link), a pull request (owner/repo#123, its GitHub link), a Sentry issue (sentry:<id>), a Linear project (project:<id>)")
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
	case ownKey.MatchString(row):
		return row, nil
	}
	return "", errBadRow
}
