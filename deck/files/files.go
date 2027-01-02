package files

import (
	"maps"
	"os"
	"path/filepath"
	"syscall"
)

// Write writes data aside, then renames it into place: path is never seen
// half written. The temporary is hidden (.tmp), so watchers and listings
// pass over it.
func Write(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), perm)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func DirExists(d string) bool { st, err := os.Stat(d); return err == nil && st.IsDir() }

// Locked runs f holding path's lock, waited for: its folder made if need be
func Locked(path string, f func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return f()
}

// Kept: a file of entries by key several deck write, each having all of them in
// memory: what it held, here and on disk, as last read or written
type Kept[V comparable] struct{ here, disk map[string]V }

func Keep[V comparable](read map[string]V) *Kept[V] {
	return &Kept[V]{maps.Clone(read), maps.Clone(read)}
}

// Merge: all, with what another changed on disk since; changed here too: mine
func (k *Kept[V]) Merge(all, disk map[string]V) {
	same := func(a, b map[string]V, key string) bool {
		x, in := a[key]
		y, too := b[key]
		return in == too && x == y
	}
	for key, v := range disk {
		if !same(disk, k.disk, key) && same(all, k.here, key) {
			all[key] = v
		}
	}
	for key := range k.disk {
		if _, ok := disk[key]; !ok && same(all, k.here, key) {
			delete(all, key)
		}
	}
}

// Wrote: all, read back from disk as disk
func (k *Kept[V]) Wrote(all, disk map[string]V) { k.here, k.disk = maps.Clone(all), disk }
