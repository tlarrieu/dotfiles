package track

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func newTracker(t *testing.T, dir string) *T {
	t.Helper()
	tr := &T{Name: "x", Out: io.Discard, Errs: io.Discard, ctx: context.Background()}
	tr.Setup(dir, filepath.Join(dir, "cache"))
	return tr
}

// Found again, the same: its cache is left as it is and awesome not told,
// unless it's gone stale or been configured since.
func TestSameAgain(t *testing.T) {
	dir := t.TempDir()
	run := func(lines ...string) (told bool, at time.Time) {
		tr := newTracker(t, dir)
		tr.Configured()
		if err := tr.WriteCache(lines); err != nil {
			t.Fatal(err)
		}
		tr.Emit(func(string) { told = true }, "x::changed")
		info, _ := os.Stat(tr.Cache)
		return told, info.ModTime()
	}
	if told, _ := run("a", "b"); !told {
		t.Error("new: not told")
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(filepath.Join(dir, "cache"), old, old)
	if told, at := run("a", "b"); told || time.Since(at) < time.Minute {
		t.Errorf("the same: told %v, written at %v", told, at)
	}
	for _, f := range []string{".stale", ".misconfigured"} {
		_ = os.WriteFile(filepath.Join(dir, f), []byte("why\n"), 0o600)
		if told, _ := run("a", "b"); !told {
			t.Errorf("%s before: not told", f)
		}
		_ = os.Remove(filepath.Join(dir, f))
	}
	if told, _ := run("a"); !told {
		t.Error("one gone: not told")
	}
}

// With one running and one queued, a third asked for is done by the queued
// one.
func TestAskedWhileQueued(t *testing.T) {
	dir := t.TempDir()
	first, queued, third := newTracker(t, dir), newTracker(t, dir), newTracker(t, dir)
	if _, ok := first.Lock(); !ok {
		t.Fatal("not locked")
	}
	queued.Ask([]string{"a/b#1"})
	asked := make(chan []string)
	go func() {
		_, _ = queued.Lock()
		asked <- queued.Asked()
		queued.Unlock()
	}()
	for { // queued: its lock taken
		f, got := flock(filepath.Join(dir, ".next"), 0)
		if !got {
			break
		}
		f.Close()
		time.Sleep(5 * time.Millisecond)
	}
	third.Ask([]string{"a/b#2", "a/b#1"})
	ran := make(chan bool)
	go func() { _, ok := third.Lock(); ran <- ok }()
	time.Sleep(100 * time.Millisecond)
	first.Unlock()
	if got := <-asked; !reflect.DeepEqual(got, []string{"a/b#1", "a/b#2"}) {
		t.Errorf("the queued one does %q", got)
	}
	if <-ran {
		t.Error("the third ran too")
	}
	if left := first.Asked(); left != nil {
		t.Errorf("asked for still: %q", left)
	}
}
