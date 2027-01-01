package main

import (
	"deck/source"
	"deck/ui"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// themeDir: where coloriage writes deck's theme, linking the current one
func themeDir() string {
	return filepath.Join(source.ConfigHome(), "deck")
}

func loadPalette() ui.Palette { return ui.LoadTheme(filepath.Join(themeDir(), "theme.json")) }

func init() { loadPalette().Apply() }

func watchPalette(p *tea.Program) {
	watch(map[string]string{themeDir(): "theme"}, time.Hour, nil, func([]string) { p.Send(loadPalette()) })
}
