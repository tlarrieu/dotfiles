// Package notes: my own words on deck's rows, in markdown, a file each, kept
// until cleared. Mine alone, never sent; agents read and write them too (deck
// note), and merge-queue leaves there the feature flags to enable (flags.go).
package notes

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"deck/files"
	"deck/source"
)

func Dir() string { return filepath.Join(source.StateHome(), "deck", "notes") }

// File: the key escaped (pr:o/r#1 is pr:o%2Fr%231.md), read back as is.
func File(dir, key string) string { return filepath.Join(dir, url.PathEscape(key)+".md") }

// Load: by key
func Load(dir string) map[string]string {
	out := map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || e.IsDir() {
			continue
		}
		key, err := url.PathUnescape(name)
		data, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if text := strings.TrimSpace(string(data)); err == nil && rerr == nil && text != "" {
			out[key] = text
		}
	}
	return out
}

// Write: "" removes its file.
func Write(dir, key, text string) error {
	file := File(dir, key)
	if text = strings.TrimSpace(text); text == "" {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return files.Write(file, []byte(text+"\n"), 0o600)
}

// Update: a note as edit makes it of what it is on disk; unchanged: not
// written
func Update(dir, key string, edit func(string) string) error {
	data, err := os.ReadFile(File(dir, key))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	was := strings.TrimSpace(string(data))
	if text := edit(was); text != was {
		return Write(dir, key, text)
	}
	return nil
}
