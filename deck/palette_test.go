package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// deckConfig: deck's configuration, empty, in a directory of its own
func deckConfig(t *testing.T) string {
	t.Helper()
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	dir := filepath.Join(config, "deck")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// deck's theme is the one coloriage links in its configuration
func TestThemeRead(t *testing.T) {
	putFile(t, filepath.Join(deckConfig(t), "theme.json"), `{"accent": "#28579e", "band": "#b4bdc5", "bg": "#f1e9d6"}`)
	if got := loadPalette().Band.GetBackground(); got != lipgloss.Color("#b4bdc5") {
		t.Errorf("band %v", got)
	}
}
