package files

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Marks: a file of entries by key, a line each: the key and two fields, tab
// apart, as an entry's read from and written to. Written by several deck:
// what another changed since is taken in, not written over

// ReadMarks: the lines that read: ok: false, skipped
func ReadMarks[V any](file string, read func(a, b string) (v V, ok bool)) map[string]V {
	out := map[string]V{}
	data, _ := os.ReadFile(file)
	for _, l := range strings.Split(string(data), "\n") {
		if f := strings.Split(l, "\t"); len(f) == 3 {
			if v, ok := read(f[1], f[2]); ok {
				out[f[0]] = v
			}
		}
	}
	return out
}

// SaveMarks: all, but those write leaves out (ok: false), or that don't fit a
// line. kept: as last read or saved; nil: never
func SaveMarks[V comparable](file string, kept **Kept[V], all map[string]V, read func(a, b string) (V, bool), write func(V) (a, b string, ok bool)) error {
	if *kept == nil {
		*kept = Keep(map[string]V{})
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return Locked(file+".lock", func() error {
		(*kept).Merge(all, ReadMarks(file, read))
		var lines []string
		for k, v := range all {
			a, b, ok := write(v)
			if ok && !strings.ContainsAny(k+a+b, "\t\n") {
				lines = append(lines, k+"\t"+a+"\t"+b)
			}
		}
		slices.Sort(lines)
		if err := Write(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			return err
		}
		(*kept).Wrote(all, ReadMarks(file, read))
		return nil
	})
}
