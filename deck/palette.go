package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The palette's accent, and a section's band (the accent blended into the
// background), which the terminal's 16 colors lack: from coloriage's theme
// for deck, ~/.config/deck/theme.json, a link to the current variant's
// (light.json or dark.json, see coloriage/templates/deck.tmpl). Without
// it: magenta, and reversed video for the band
var band, bandCap lipgloss.Style

// themeDir: where coloriage writes deck's theme, and links the current one
func themeDir() string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, _ := os.UserHomeDir()
		config = filepath.Join(home, ".config")
	}
	return filepath.Join(config, "deck")
}

// palette: the styles the theme's colors make (see loadPalette); a
// message too, for the program to apply (see watchPalette)
type palette struct{ accent, band, bandCap lipgloss.Style }

func loadPalette() palette {
	p := palette{magenta, lipgloss.NewStyle().Reverse(true).Inherit(magenta), magenta}
	var theme struct{ Accent, Band string }
	data, err := os.ReadFile(filepath.Join(themeDir(), "theme.json"))
	if err != nil || json.Unmarshal(data, &theme) != nil || theme.Accent == "" {
		return p
	}
	soft := lipgloss.Color(or(theme.Band, theme.Accent))
	p.accent = lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Accent))
	// The band's title in the accent
	p.band = lipgloss.NewStyle().Background(soft).Foreground(lipgloss.Color(theme.Accent))
	p.bandCap = lipgloss.NewStyle().Foreground(soft)
	return p
}

// apply: on the program's goroutine only (Update), as View reads them
func (p palette) apply() { accent, band, bandCap = p.accent, p.band, p.bandCap }

func init() { loadPalette().apply() }

// watchPalette sends p the palette again as the color scheme switches
// (coloriage relinks theme.json; the terminal's 16 colors switch by
// themselves)
func watchPalette(p *tea.Program) {
	watch([]string{themeDir()}, time.Hour, func() { p.Send(loadPalette()) })
}
