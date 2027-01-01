package main

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/fsnotify/fsnotify"
)

// Live Code tab: fsnotify watches no tree whole, so the root and the
// directories of its changed files. A change refetches once settled, never
// past diffFresh; a file new elsewhere waits for the clock.

// codeWatch: send nil: none watched, as in tests.
var codeWatch struct {
	sync.Mutex
	key  string
	dirs []string
	stop func()
	send func(tea.Msg)
}

// codeWatchMost: directories watched at most, the first sorted ones: a
// checkout's work can touch many more.
const codeWatchMost = 200

// codeShare: a checkout's code is read again after at least that many times as
// long as it took: near a second of several cores in a large repository, and
// an agent at work writes all the while
const codeShare = 10

// late: put off till now
type codeChangedMsg struct {
	key  string
	late bool
}

// watchedDirs: key "" when there is nothing to watch.
func (m *model) watchedDirs() (string, []string) {
	r := m.selected()
	dir := m.codeDir(r)
	key := workKey(dir)
	d := m.diffs[key]
	if key == "" || !m.detailShown() || d == nil {
		return "", nil
	}
	dirs := []string{dir}
	for _, f := range d.Files {
		dirs = append(dirs, filepath.Dir(filepath.Join(dir, f.Path)))
	}
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)
	if len(dirs) > codeWatchMost {
		dirs = dirs[:codeWatchMost]
	}
	return key, dirs
}

func (m *model) watchCode() {
	codeWatch.Lock()
	defer codeWatch.Unlock()
	if codeWatch.send == nil {
		return
	}
	key, dirs := m.watchedDirs()
	if key == codeWatch.key && slices.Equal(dirs, codeWatch.dirs) {
		return
	}
	if codeWatch.stop != nil {
		codeWatch.stop()
	}
	codeWatch.key, codeWatch.dirs, codeWatch.stop = key, dirs, nil
	if key != "" {
		send := codeWatch.send
		codeWatch.stop = watchDirs(dirs, func() { send(codeChangedMsg{key: key}) })
	}
}

// codeSettle: a burst of writes settles this long before its refetch: an
// editor's save is a temporary and a rename.
const codeSettle = 150 * time.Millisecond

// watchDirs: changed called once a change in dirs settles, until stop. Dirs
// not there are skipped.
func watchDirs(dirs []string, changed func()) (stop func()) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return func() {}
	}
	for _, d := range dirs {
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			_ = w.Add(d)
		}
	}
	done := make(chan struct{})
	go func() {
		settle := time.NewTimer(time.Hour)
		settle.Stop()
		for {
			select {
			case <-done:
				settle.Stop()
				return
			case _, ok := <-w.Events:
				if !ok {
					return
				}
				settle.Reset(codeSettle)
			case <-w.Errors: // overflow: fetched again all the same
				settle.Reset(codeSettle)
			case <-settle.C:
				changed()
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done); _ = w.Close() }) }
}

// gotCodeChanged: a fetch under way may predate the change, so this one
// waits for it; those put off meanwhile are one.
func (m *model) gotCodeChanged(msg codeChangedMsg) tea.Cmd {
	if msg.late {
		delete(m.codeLate, msg.key)
	} else if m.codeLate[msg.key] {
		return nil
	}
	wait := time.Until(m.codeNext[msg.key])
	if m.fetching[msg.key] {
		wait = max(wait, codeSettle)
	}
	if wait > 0 {
		if m.codeLate == nil {
			m.codeLate = map[string]bool{}
		}
		m.codeLate[msg.key] = true
		return tea.Tick(wait, func(time.Time) tea.Msg { return codeChangedMsg{key: msg.key, late: true} })
	}
	if d := m.diffs[msg.key]; d != nil {
		d.stale()
	}
	if workKey(m.codeDir(m.selected())) == msg.key { // its files counted anew too
		m.dirty.wake()
	}
	return m.fetchWork()
}
