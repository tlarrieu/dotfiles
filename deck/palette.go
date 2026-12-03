package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	tea "github.com/charmbracelet/bubbletea"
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

// rofiDir: where coloriage writes rofi's theme, on each switch
func rofiDir() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, _ := os.UserHomeDir()
		config = filepath.Join(home, ".config")
	}
	return filepath.Join(config, "rofi")
}

func rofiColors() map[string]string {
	colors := map[string]string{}
	dir := rofiDir()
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

// A section's band (band), and its rounded ends (bandCap): the accent
// blended into the background, for a softer header; its title in the
// accent. Without the palette: reversed magenta (see loadPalette)
var band, bandCap lipgloss.Style

// blend: color from blended into color to (both #rrggbb) by percent, as
// scripts/lib/rofi.sh's blend
func blend(from, to string, percent int) string {
	var f, t [3]int
	if _, err := fmt.Sscanf(from, "#%02x%02x%02x", &f[0], &f[1], &f[2]); err != nil {
		return from
	}
	if _, err := fmt.Sscanf(to, "#%02x%02x%02x", &t[0], &t[1], &t[2]); err != nil {
		return from
	}
	out := "#"
	for i := range f {
		out += fmt.Sprintf("%02x", f[i]+(t[i]-f[i])*percent/100)
	}
	return out
}

// palette: the styles the theme's colors make (see loadPalette); a
// message too, for the program to apply (see watchPalette)
type palette struct{ accent, band, bandCap lipgloss.Style }

func loadPalette() palette {
	p := palette{magenta, lipgloss.NewStyle().Reverse(true).Inherit(magenta), magenta}
	colors := rofiColors()
	a := colors["accent"]
	if a == "" {
		return p
	}
	p.accent = lipgloss.NewStyle().Foreground(lipgloss.Color(a))
	soft := a
	if bg := colors["bg"]; bg != "" {
		soft = blend(a, bg, 70)
	}
	p.band = lipgloss.NewStyle().Background(lipgloss.Color(soft)).Foreground(lipgloss.Color(a))
	p.bandCap = lipgloss.NewStyle().Foreground(lipgloss.Color(soft))
	return p
}

// apply: on the program's goroutine only (Update), as View reads them
func (p palette) apply() { accent, band, bandCap = p.accent, p.band, p.bandCap }

func init() { loadPalette().apply() }

// watchPalette sends p the palette again as the color scheme switches
// (the terminal's own 16 colors switch by themselves)
func watchPalette(p *tea.Program) {
	watch([]string{rofiDir()}, time.Hour, func() { p.Send(loadPalette()) })
}
