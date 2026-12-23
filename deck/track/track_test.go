package track

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTracker(t *testing.T, dir string) *T {
	t.Helper()
	tr := &T{Name: "x", Out: io.Discard, Errs: io.Discard, ctx: context.Background()}
	tr.Setup(dir, filepath.Join(dir, "cache"))
	return tr
}

// The same found again: its cache left as it is, awesome not told; but no
// longer stale, or configured since: told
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
