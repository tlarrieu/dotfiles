package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"deck/board"
	"deck/source"
)

// Notes: my own words on a row (A), a few lines, kept on the disk until
// I clear them (saved empty), whatever comes of the row (merged, done:
// back with it, if it ever is). Shown atop its pane, a part of the head
// of its own under its title, as markdown (see paneHead), its glyph
// (dimmed) before its title in the list (see row). Mine alone: never sent
// anywhere

// notesFile: where they're kept: deck's state, notes.json, a row's note
// by its noteKey
func notesFile() string { return filepath.Join(source.StateHome(), "deck", "notes.json") }

// noteKey: what a note is on: a ticket (on either of its rows: the
// stages', the projects'), a pull request (its checkouts' rows too), else
// the row itself. (A ticket, an issue under another row: its own, as its
// pane, see rowHead)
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

// loadNotes: the notes kept in file (none, unreadable: none)
func loadNotes(file string) map[string]string {
	out := map[string]string{}
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	return out
}

// noteOf: r's note ("": none)
func (m *model) noteOf(r *board.Row) string {
	if r == nil {
		return ""
	}
	return m.notes[noteKey(r)]
}

// annotate: A: r's note, written (its own, to edit, in the prompt; saved
// empty: cleared)
func (m *model) annotate(r *board.Row) tea.Cmd {
	if r == nil {
		return nil
	}
	key, old := noteKey(r), m.noteOf(r)
	cmd := m.openText(bold.Render(cut(r.Title, 60))+": my note", "a note, for me alone (empty: cleared)", func(text string) tea.Cmd {
		if text == strings.TrimSpace(old) {
			return nil
		}
		return m.setNote(key, text)
	})
	m.ask.empty = true
	m.ask.input.SetValue(old)
	return cmd
}

// setNote: key's note text ("": cleared), kept at once (m.notesFile: ""
// in tests, not kept)
func (m *model) setNote(key, text string) tea.Cmd {
	if m.notes == nil {
		m.notes = map[string]string{}
	}
	if text == "" {
		delete(m.notes, key)
		m.say("Note cleared")
	} else {
		m.notes[key] = text
		m.say("Note saved")
	}
	if m.notesFile == "" {
		return nil
	}
	data, _ := json.MarshalIndent(m.notes, "", "  ")
	if err := writeFile(m.notesFile, data); err != nil {
		m.say("Note: not saved: %s", err.Error())
	}
	return nil
}

// writeFile: data in file, written aside then renamed into place
func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
