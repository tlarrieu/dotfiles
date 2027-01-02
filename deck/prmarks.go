package main

import (
	"path/filepath"
	"time"

	"deck/files"
	"deck/source"
)

// prMarks: pull requests marked, since when, each with a text (the file shown)
// or none (its noise hidden), by key. Kept across runs, as the seen marks are,
// written at once; file "": not kept, in tests.
type prMarks struct {
	file string
	at   map[string]seenMark
	kept *files.Kept[seenMark]
}

// noText: a mark's, one without
const noText = "-"

func prMarksFile(name string) string { return filepath.Join(source.StateHome(), "deck", name) }

func loadPRMarks(file string) prMarks {
	at := loadSeen(file)
	return prMarks{file, at, files.Keep(at)}
}

func (p prMarks) on(key string) bool {
	_, ok := p.at[key]
	return ok
}

func (p prMarks) get(key string) string { return p.at[key].sig }

// set: text "": unmarked
func (p *prMarks) set(key, text string, now time.Time) {
	if p.at == nil {
		p.at = map[string]seenMark{}
	}
	if text == "" {
		delete(p.at, key)
	} else {
		p.at[key] = seenMark{now, text}
	}
	if p.file != "" {
		saveMarks(p.file, &p.kept, p.at, now)
	}
}

func (p *prMarks) toggle(key string, now time.Time) {
	if p.on(key) {
		p.set(key, "", now)
	} else {
		p.set(key, noText, now)
	}
}
