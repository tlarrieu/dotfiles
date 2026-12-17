package agents

import (
	"bytes"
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
	// (written whole, then moved in: a notification never sees half of it)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
		return ""
	}
	return path
}
