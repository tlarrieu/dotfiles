package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"deck/board"
)

// Since when each row needing me has its level, kept across runs as the seen
// marks. A row first seen at a level dates from its own activity or agent
// turn, when that is before now.

type levelMark struct {
	level board.Level
	at    time.Time
}

// firstLevelAt: when a row first seen at its level took it, at best
func firstLevelAt(r *board.Row, now time.Time) time.Time {
	if !r.Since.IsZero() && r.Since.Before(now) {
		return r.Since
	}
	return now
}

func (m *model) levelAt(r *board.Row) time.Time {
	if e, ok := m.levelMarks[r.Key]; ok && e.level == r.Level {
		return e.at
	}
	return firstLevelAt(r, m.now)
}

func (m *model) trackLevels() {
	if m.levelMarks == nil {
		m.levelMarks = map[string]levelMark{}
	}
	listed := map[string]bool{}
	for _, r := range m.rows {
		if !r.NeedsMe || r.Group == board.Projects {
			continue
		}
		listed[r.Key] = true
		e, ok := m.levelMarks[r.Key]
		switch {
		case !ok:
			m.levelMarks[r.Key] = levelMark{r.Level, firstLevelAt(r, m.now)}
		case e.level != r.Level:
			m.levelMarks[r.Key] = levelMark{r.Level, m.now}
		default:
			continue
		}
		m.levelsDirty = true
	}
	for k := range m.levelMarks {
		if !listed[k] {
			delete(m.levelMarks, k)
			m.levelsDirty = true
		}
	}
}

// levelsFile: a line each: row key, level, since when (epoch), tab apart.
func levelsFile() string { return filepath.Join(filepath.Dir(seenFile()), "levels") }

// loadLevels: a level unknown: skipped.
func loadLevels(file string) map[string]levelMark {
	out := map[string]levelMark{}
	readMarks(file, func(key, a, b string) {
		l, err1 := strconv.Atoi(a)
		at, err2 := strconv.ParseInt(b, 10, 64)
		if err1 == nil && err2 == nil && board.Level(l).Lit() && l <= int(board.Quiet) {
			out[key] = levelMark{board.Level(l), time.Unix(at, 0)}
		}
	})
	return out
}

// flushLevels: levelsFile "" in tests: nothing written.
func (m *model) flushLevels() {
	if !m.levelsDirty || m.levelsFile == "" {
		return
	}
	m.levelsDirty = false
	keepMarks(m.levelsFile, &m.levelsKept, m.levelMarks, loadLevels, func(k string, e levelMark) string {
		return fmt.Sprintf("%s\t%d\t%d", k, int(e.level), e.at.Unix())
	})
}

func (m *model) ranked(rows []*board.Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Level != b.Level {
			return a.Level.Over(b.Level)
		}
		return m.levelAt(a).After(m.levelAt(b))
	})
}

func (m *model) ranking() []*board.Row {
	var out []*board.Row
	for _, r := range m.rows {
		if r.NeedsMe && r.Group != board.Projects && !m.isAway(r) {
			out = append(out, r)
		}
	}
	m.ranked(out)
	return out
}
