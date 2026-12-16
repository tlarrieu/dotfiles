package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"deck/board"
	"deck/clean"
	"deck/source"
)

// The details fetched, kept on the disk (GitHub's answer for a pull
// request, Linear's for a ticket, as is: a file each), read back as deck
// starts: shown at once, as fetched when written, then fetched again as
// they'd be (see stale) instead of an empty pane until then. A day old:
// forgotten

// keptFor: how long kept details are read back
const keptFor = 24 * time.Hour

// keptDir: where the details are kept: deck's state, details/
func keptDir() string { return filepath.Join(source.StateHome(), "deck", "details") }

// keptName: key's file name (pr:owner/repo#1: pr_owner_repo_1.json)
func keptName(key string) string {
	return strings.NewReplacer(":", "_", "/", "_", "#", "_").Replace(key) + ".json"
}

// keep: out, key's answer, kept in dir ("": not kept), written aside then
// renamed into place
func keep(dir, key, out string) {
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	file := filepath.Join(dir, keptName(key))
	tmp := file + ".tmp"
	if os.WriteFile(tmp, []byte(out), 0o600) == nil {
		_ = os.Rename(tmp, file)
	}
}

// loadKept: the details kept in dir (those keptFor old and more: deleted),
// pull requests' and tickets', as fetched when written; for rows of keys
// alone (others: left, till a day old)
func (m *model) loadKept(dir string, keys map[string]bool) {
	entries, _ := os.ReadDir(dir)
	byName := map[string]string{}
	for k := range keys {
		byName[keptName(k)] = k
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		file := filepath.Join(dir, e.Name())
		at := info.ModTime()
		if m.now.Sub(at) >= keptFor {
			_ = os.Remove(file)
			continue
		}
		key, ok := byName[e.Name()]
		if !ok {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if id, ok := strings.CutPrefix(key, board.TicketKey("")); ok {
			var d ticketDetail
			if clean.Unmarshal(data, &d) == nil {
				d.at = at
				m.tickets[id] = &d
			}
			continue
		}
		if d, err := parseDetails(data, at); err == nil {
			d.at = at
			m.details[key] = d
		}
	}
}

// keptKeys: the keys of rows' details (pull requests', tickets'), as kept
func keptKeys(m *model) map[string]bool {
	out := map[string]bool{}
	for _, r := range m.rows {
		switch {
		case r.Ticket != nil:
			out[board.TicketKey(r.Ticket.ID)] = true
		case detailKey(r) != "":
			out[detailKey(r)] = true
		}
	}
	return out
}
