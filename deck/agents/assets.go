package agents

import (
	"bytes"
	"deck/files"
	"embed"
	"os"
	"path/filepath"
)

// The harnesses' branding (see brand): built into deck, written out for
// notify-send and paplay, which want files
//
//go:embed assets
var assets embed.FS

// asset: the path of assets/name, written out to $XDG_CACHE_HOME/deck
// when missing there or different; "" when it can't be
func asset(name string) string {
	b, err := assets.ReadFile("assets/" + name)
	if err != nil {
		return ""
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	path := filepath.Join(dir, "deck", name)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		return path
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return ""
	}
	if files.Write(path, b, 0o644) != nil {
		return ""
	}
	return path
}
