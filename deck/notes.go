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
	"deck/source"
)

// Notes: my own words on a row (A), in markdown, kept on the disk until
// I clear them (saved empty), whatever comes of the row (merged, done:
// back with it, if it ever is). Shown atop its pane, a part of the head
// of its own under its title, as markdown (see paneHead), its glyph
// (dimmed) before its title in the list (see row). Mine alone: never sent
// anywhere. Agents read and write them too (deck note, see noteMain),
// deck showing what they write at once (see watchNotes)

// notesDir: where they're kept: deck's state, notes/, a file each, its
// row's noteKey its name (see noteFile)
func notesDir() string { return filepath.Join(source.StateHome(), "deck", "notes") }

// noteFile: key's note's file in dir: its key, escaped (pr:o/r#1:
// pr:o%2Fr%231.md), read back as is (see loadNotes)
func noteFile(dir, key string) string { return filepath.Join(dir, url.PathEscape(key)+".md") }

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

// rowRef: r, as a dialog's title tells what it's on (note on …, reviewers
// on …: see headed), as an agent's prompt's (agent on …, see openAgentAsk): its ticket,
// its Sentry issue, its pull request; its checkout; else its title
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

// loadNotes: the notes kept in dir (none, unreadable: none), by key;
// those of notes.json beside it (where they were kept first) moved in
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

// migrateNotes: notes.json, beside dir, its notes a file each in dir
// (those there already: kept), then gone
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
				return // (kept: tried again next time)
			}
		}
	}
	_ = os.Remove(old)
}

// writeNote: key's note text in dir ("": its file gone), written aside
// then renamed into place (deck, agents: writing at once, none half read)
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
	tmp, err := os.CreateTemp(dir, ".note-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // (renamed: nothing left to remove)
	if _, err := tmp.WriteString(text + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// notesMsg: the notes, read again (an agent wrote one, see watchNotes)
type notesMsg map[string]string

// watchNotes sends p the notes again as their files change (deck note,
// an agent editing one)
func watchNotes(p *tea.Program, dir string) {
	watch(map[string]string{dir: "notes"}, time.Hour, nil, func([]string) { p.Send(notesMsg(loadNotes(dir))) })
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
	cmd := m.openText(rowRef(r), "a note, in markdown (empty: cleared)", func(text string) tea.Cmd {
		if text == strings.TrimSpace(old) {
			return nil
		}
		return m.setNote(key, text)
	})
	m.ask.lead = dim.Render("note on ") // (note on #4120, its glyph the row's note's: see gAnnotation)
	m.ask.glyphPrompt(gAnnotation)
	m.ask.empty = true
	m.ask.dropped = func() (string, func()) { // (ctrl+c: the note cleared, ctrl+z: back)
		if old == "" {
			return "Note discarded", nil
		}
		m.setNote(key, "")
		return "Note cleared", func() { m.setNote(key, old) }
	}
	m.ask.input.SetValue(old)
	return cmd
}

// setNote: key's note text ("": cleared), kept at once (m.notesDir: ""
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
	if m.notesDir == "" {
		return nil
	}
	if err := writeNote(m.notesDir, key, text); err != nil {
		m.say("Note: not saved: %s", err.Error())
	}
	return nil
}

// The rows deck note takes (--on), as an agent, a person, would name them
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

// noteTarget: the note key of row, as named (a ticket's id, a pull
// request's owner/repo#number, their links, a key as deck has it); ""
// named none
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
