package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// The palette follows the variant coloriage switches to
func TestPaletteSwitch(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	dir := filepath.Join(config, "rofi")
	write := func(name, text string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("light.rasi", "* {\n  bg: #f1e9d6;\n  accent: #28579e;\n}\n")
	write("dark.rasi", "* {\n  bg: #1f1b16;\n  accent: #7aa2f7;\n}\n")

	write("variant.rasi", `@import "light"`)
	light := loadPalette()
	write("variant.rasi", `@import "dark"`)
	dark := loadPalette()

	if got, want := light.band.GetBackground(), lipgloss.Color(blend("#28579e", "#f1e9d6", 70)); got != want {
		t.Errorf("light band %v, want %v", got, want)
	}
	if got, want := dark.band.GetBackground(), lipgloss.Color(blend("#7aa2f7", "#1f1b16", 70)); got != want {
		t.Errorf("dark band %v, want %v", got, want)
	}
	if dark.accent.GetForeground() != dark.band.GetForeground() {
		t.Error("the band's title is not in the accent")
	}
}

func TestBlend(t *testing.T) {
	if got := blend("#28579e", "#f1e9d6", 70); got != "#b4bdc5" {
		t.Errorf("blend: %s", got)
	}
	if got := blend("nope", "#ffffff", 50); got != "nope" {
		t.Errorf("bad color blended: %s", got)
	}
}
