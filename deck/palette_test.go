package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// The palette follows the variant coloriage links theme.json to
func TestPaletteSwitch(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	dir := filepath.Join(config, "deck")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(variant string) {
		theme := filepath.Join(dir, "theme.json")
		_ = os.Remove(theme)
		if err := os.Symlink(filepath.Join(dir, variant+".json"), theme); err != nil {
			t.Fatal(err)
		}
	}
	write("light.json", `{"accent": "#28579e", "band": "#b4bdc5", "bg": "#f1e9d6", "prompt": "#e5ddc9"}`)
	write("dark.json", `{"accent": "#6ba6f0", "band": "#303f52", "bg": "#17140f", "fg": "#d0cbc2"}`)

	link("light")
	light := loadPalette()
	link("dark")
	dark := loadPalette()

	if got := light.band.GetBackground(); got != lipgloss.Color("#b4bdc5") {
		t.Errorf("light band %v", got)
	}
	if got := dark.band.GetBackground(); got != lipgloss.Color("#303f52") {
		t.Errorf("dark band %v", got)
	}
	if got := dark.band.GetForeground(); got != lipgloss.Color("#6ba6f0") {
		t.Errorf("the band's title %v, not in the accent", got)
	}

	if got := light.prompt.GetBackground(); got != lipgloss.Color("#e5ddc9") {
		t.Errorf("light prompt %v", got)
	}
	// A theme from before its prompt's color: blended from its own
	if got := dark.prompt.GetBackground(); got != lipgloss.Color("#201d18") {
		t.Errorf("dark prompt %v, not blended", got)
	}

	// No theme: the fallback, no panic
	_ = os.Remove(filepath.Join(dir, "theme.json"))
	if p := loadPalette(); !p.band.GetReverse() || !p.prompt.GetBold() {
		t.Error("no fallback without a theme")
	}
}
