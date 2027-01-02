package main

import (
	"maps"

	"deck/archive"
	"deck/board"
	"deck/files"
	"deck/settings"
	"deck/source"

	tea "github.com/charmbracelet/bubbletea"
)

// loaded: my board, and what deck kept from its last runs
func loaded(loader *board.Loader, filter string) *model {
	rows, st := loader.Load()
	m := newModel(rows, st, filter)
	m.unspawned = m.readUnspawned()
	m.follow(loader)
	m.listsDir = listsDir()
	m.draftsDir = draftsDir()
	m.drafts = loadDrafts(m.draftsDir)
	m.loadUnsent(unsentDir())
	m.clearedFile = clearedFile()
	verifyLog = verifyLogFile()
	m.jobsCleared = loadCleared(m.clearedFile)
	m.keptDir = keptDir()
	m.loadKept(m.keptDir, keptKeys(m))
	m.seenFile = seenFile()
	marks := loadSeen(m.seenFile)
	m.seenKept = files.Keep(marks)
	maps.Copy(m.seen, marks)
	m.seedSeen()
	s := settings.Load()
	m.noise, m.specs, m.shortNames = s.GitHub.Noise, s.SpecPatterns(), s.ShortNames()
	m.noiseHidden = loadPRMarks(prMarksFile("noise-hidden"))
	m.focusFiles = loadPRMarks(prMarksFile("code-focus"))
	m.notesDir = notesDir()
	m.notes = loadNotes(m.notesDir)
	verifyDir = verifyKeptDir()
	m.loadVerifies() // before the levels: held, a row's is by it
	m.levelsFile = levelsFile()
	m.levelMarks = loadLevels(m.levelsFile) // over the board's first guesses
	m.levelsKept = files.Keep(m.levelMarks)
	m.trackLevels()
	m.archived, m.saveArchive = archive.Open()
	m.snoozeFile = prMarksFile("snooze")
	m.comeBack()
	m.refilter()
	return m
}

// follow: the board read again, and told what its caches don't yet
func (m *model) follow(loader *board.Loader) {
	m.reload = func() tea.Msg {
		rows, st := loader.Load("main") // the least it reads: the rest as last read
		return boardMsg{rows, st}
	}
	m.claim = func(rec source.Record, on bool) {
		if on {
			loader.Claim(rec)
		} else {
			loader.Unclaim(rec.Get("id"))
		}
	}
	m.letGoOf = func(id string, on bool) {
		if on {
			loader.Release(id)
		} else {
			loader.Unrelease(id)
		}
	}
	m.rebuild = func() tea.Msg {
		rows, st := loader.Rebuild()
		return boardMsg{rows, st}
	}
	m.keep = func(pr string, on, bench bool) {
		if on {
			loader.Keep(pr, bench)
		} else {
			loader.LetGo(pr)
		}
	}
}
