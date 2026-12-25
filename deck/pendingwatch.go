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

// Live Pending tab: fsnotify watches no tree whole, so the root and the
// directories of its pending files. A change refetches once settled, never
// past diffFresh; a file new elsewhere waits for the clock.

// pendingWatch: send nil: none watched, as in tests.
var pendingWatch struct {
	sync.Mutex
	key  string
	dirs []string
	stop func()
	send func(tea.Msg)
}

// pendingWatchMost: directories watched at most, the first sorted ones: a
// checkout's work can touch many more.
const pendingWatchMost = 200

type pendingChangedMsg struct{ key string }

// pendingDirs: key "" when there is nothing to watch.
func (m *model) pendingDirs() (string, []string) {
	r := m.selected()
	dir := m.pendingDir(r)
	key := pendingKey(dir)
	d := m.diffs[key]
	if key == "" || !m.detailShown() || d == nil {
		return "", nil
	}
	dirs := []string{dir}
	for _, f := range d.files {
		dirs = append(dirs, filepath.Dir(filepath.Join(dir, f.path)))
	}
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)
	if len(dirs) > pendingWatchMost {
		dirs = dirs[:pendingWatchMost]
	}
	return key, dirs
}

func (m *model) watchPending() {
	pendingWatch.Lock()
	defer pendingWatch.Unlock()
	if pendingWatch.send == nil {
		return
	}
	key, dirs := m.pendingDirs()
	if key == pendingWatch.key && slices.Equal(dirs, pendingWatch.dirs) {
		return
	}
	if pendingWatch.stop != nil {
		pendingWatch.stop()
	}
	pendingWatch.key, pendingWatch.dirs, pendingWatch.stop = key, dirs, nil
	if key != "" {
		send := pendingWatch.send
		pendingWatch.stop = watchDirs(dirs, func() { send(pendingChangedMsg{key}) })
	}
}

// pendingSettle: a burst of writes settles this long before its refetch: an
// editor's save is a temporary and a rename.
const pendingSettle = 150 * time.Millisecond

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
				settle.Reset(pendingSettle)
			case <-w.Errors: // overflow: fetched again all the same
				settle.Reset(pendingSettle)
			case <-settle.C:
				changed()
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done); _ = w.Close() }) }
}

// gotPendingChanged: a fetch under way may predate the change, so this one
// waits for it.
func (m *model) gotPendingChanged(msg pendingChangedMsg) tea.Cmd {
	if m.fetching[msg.key] {
		return tea.Tick(pendingSettle, func(time.Time) tea.Msg { return msg })
	}
	if d := m.diffs[msg.key]; d != nil {
		d.stale()
	}
	return m.fetchPending()
}
