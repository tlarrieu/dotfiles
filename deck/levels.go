package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"deck/board"
)

// When each row needing me took the level it has (see board.Level): the
// next view lists them by level, then the newest first, and tells how long
// they've waited. Taken as deck sees it change; a row first seen at a
// level, since its own time (its activity's, its agent's turn's) when it
// has one before now. Kept across runs (see levelsFile), as the seen marks

// levelMark: a row's level, and since when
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

// levelAt: since when r has its level
func (m *model) levelAt(r *board.Row) time.Time {
	if e, ok := m.levelMarks[r.Key]; ok && e.level == r.Level {
		return e.at
	}
	return firstLevelAt(r, m.now)
}

// trackLevels: the rows' marks, as their levels are now: a row's changed
// since now, a row's no longer needing me (or listed) dropped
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

// levelsFile: where the marks are kept, a line each: its row's key, its
// level, since when (epoch), tab apart
func levelsFile() string { return filepath.Join(filepath.Dir(seenFile()), "levels") }

// loadLevels: the marks kept (none: none yet; a level unknown: skipped)
func loadLevels(file string) map[string]levelMark {
	out := map[string]levelMark{}
	f, err := os.Open(file)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		if len(parts) != 3 {
			continue
		}
		l, err1 := strconv.Atoi(parts[1])
		at, err2 := strconv.ParseInt(parts[2], 10, 64)
		if err1 != nil || err2 != nil || !board.Level(l).Lit() || l > int(board.Quiet) {
			continue
		}
		out[parts[0]] = levelMark{board.Level(l), time.Unix(at, 0)}
	}
	return out
}

// flushLevels: the marks kept, when they're kept (m.levelsFile: "" in
// tests, a snapshot), changed since they last were
func (m *model) flushLevels() {
	if !m.levelsDirty || m.levelsFile == "" {
		return
	}
	m.levelsDirty = false
	var lines []string
	for k, e := range m.levelMarks {
		lines = append(lines, fmt.Sprintf("%s\t%d\t%d", k, int(e.level), e.at.Unix()))
	}
	sort.Strings(lines)
	if os.MkdirAll(filepath.Dir(m.levelsFile), 0o700) != nil {
		return
	}
	tmp := m.levelsFile + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600) == nil {
		_ = os.Rename(tmp, m.levelsFile)
	}
}

// ranked: rows, the most urgent level first, the newest first in each (see
// levelAt), in place
func (m *model) ranked(rows []*board.Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Level != b.Level {
			return a.Level.Over(b.Level)
		}
		return m.levelAt(a).After(m.levelAt(b))
	})
}

// ranking: the rows needing me (not the projects' view's), ranked
func (m *model) ranking() []*board.Row {
	var out []*board.Row
	for _, r := range m.rows {
		if r.NeedsMe && r.Group != board.Projects {
			out = append(out, r)
		}
	}
	m.ranked(out)
	return out
}
