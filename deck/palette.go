package main

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/charmbracelet/lipgloss"
)

// The palette's accent and background (coloriage's), which the terminal's
// 16 colors lack: read from rofi's theme for the current variant (light or
// dark, see ~/.config/rofi/variant.rasi), as scripts/lib/rofi.sh does.
// Without it: magenta, and reversed video for text on it
var (
	importRe = regexp.MustCompile(`@import\s+"([^"]+)"`)
	colorRe  = regexp.MustCompile(`(?m)^\s*([a-z-]+):\s*(#[0-9a-fA-F]{6});`)
)

func rofiColors() map[string]string {
	colors := map[string]string{}
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, _ := os.UserHomeDir()
		config = filepath.Join(home, ".config")
	}
	dir := filepath.Join(config, "rofi")
	variant := "dark"
	if data, err := os.ReadFile(filepath.Join(dir, "variant.rasi")); err == nil {
		if m := importRe.FindSubmatch(data); m != nil {
			variant = string(m[1])
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, variant+".rasi"))
	if err != nil {
		return colors
	}
	for _, m := range colorRe.FindAllSubmatch(data, -1) {
		if _, seen := colors[string(m[1])]; !seen {
			colors[string(m[1])] = string(m[2])
		}
	}
	return colors
}

// onAccent: text on the accent, in the background's color (a section's
// title)
var onAccent = lipgloss.NewStyle().Reverse(true).Inherit(magenta)

func init() {
	colors := rofiColors()
	if a := colors["accent"]; a != "" {
		accent = lipgloss.NewStyle().Foreground(lipgloss.Color(a))
		onAccent = lipgloss.NewStyle().Background(lipgloss.Color(a))
		if bg := colors["bg"]; bg != "" {
			onAccent = onAccent.Foreground(lipgloss.Color(bg))
		}
	}
}
