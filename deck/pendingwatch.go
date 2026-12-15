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

// The Pending tab, kept live: the checkout of the row shown watched (its
// root, the directories of its pending files: fsnotify watches no tree
// whole), a change there fetching its pending work again at once, as it
// settles, not past diffFresh. A file new elsewhere: on the clock still

// pendingWatch: what's watched (key: the pending work's, see pendingKey;
// dirs, sorted), its watcher's stop; send, how its changes reach the
// program (nil: none watched, as in tests)
var pendingWatch struct {
	sync.Mutex
	key  string
	dirs []string
	stop func()
	send func(tea.Msg)
}

// pendingWatchMost: the directories watched at most (a checkout's work
// touching many more: its root, and the first ones)
const pendingWatchMost = 200

// pendingChangedMsg: a change in the checkout whose pending work is key
type pendingChangedMsg struct{ key string }

// pendingDirs: what to watch for the pending work shown (key, see
// pendingKey; "": nothing), its directories, sorted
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

// watchPending: the pending work shown watched, as it is now (unchanged:
// as watched already; none: no watcher)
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

// pendingSettle: how long a burst of writes settles before its pending
// work is fetched again (an editor's save: a temporary, a rename)
const pendingSettle = 150 * time.Millisecond

// watchDirs: changed called once a change in one of dirs settled (see
// pendingSettle), until stop. Not watchable: never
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
			case <-w.Errors: // (overflow: fetched again all the same)
				settle.Reset(pendingSettle)
			case <-settle.C:
				changed()
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done); _ = w.Close() }) }
}

// gotPendingChanged: the pending work changed on disk, fetched again (a
// fetch under way, from before the change maybe: once it's done)
func (m *model) gotPendingChanged(msg pendingChangedMsg) tea.Cmd {
	if m.fetching[msg.key] {
		return tea.Tick(pendingSettle, func(time.Time) tea.Msg { return msg })
	}
	if d := m.diffs[msg.key]; d != nil {
		d.stale()
	}
	return m.fetchPending()
}
