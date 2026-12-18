package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"deck/source"
)

// prMarks: pull requests marked so (their noise hidden, their specs
// beside their code: see noise.go, specs.go), by key, since when; kept
// across runs in file ("": not kept, tests), a line each (its key, when,
// tab apart, see readMarks), those prMarkKeep old dropped
type prMarks struct {
	file string
	at   map[string]time.Time
}

// prMarkKeep: how long a pull request stays marked, unseen (merged,
// closed)
const prMarkKeep = 30 * 24 * time.Hour

// prMarksFile: where marks named so are kept, in deck's state
func prMarksFile(name string) string { return filepath.Join(source.StateHome(), "deck", name) }

// loadPRMarks: the marks kept in file (none: none)
func loadPRMarks(file string) prMarks {
	p := prMarks{file: file, at: map[string]time.Time{}}
	readMarks(file, func(key, a, _ string) {
		if at, err := strconv.ParseInt(a, 10, 64); err == nil {
			p.at[key] = time.Unix(at, 0)
		}
	})
	return p
}

func (p *prMarks) on(key string) bool {
	_, ok := p.at[key]
	return ok
}

// toggle: key marked, or no more, the file written over at once
func (p *prMarks) toggle(key string, now time.Time) {
	if p.at == nil {
		p.at = map[string]time.Time{}
	}
	if p.on(key) {
		delete(p.at, key)
	} else {
		p.at[key] = now
	}
	if p.file == "" {
		return
	}
	var lines []string
	for k, at := range p.at {
		if now.Sub(at) < prMarkKeep {
			lines = append(lines, fmt.Sprintf("%s\t%d\t-", k, at.Unix()))
		}
	}
	writeMarks(p.file, lines)
}
