package ui

import "github.com/charmbracelet/lipgloss"

// The terminal's own palette (kitty's theme), as the rest of the desktop
func Fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

func bg(c string) lipgloss.Style { return lipgloss.NewStyle().Background(lipgloss.Color(c)) }

var (
	Red, Green, Yellow, Blue, Magenta, Cyan = Fg("1"), Fg("2"), Fg("3"), Fg("4"), Fg("5"), Fg("6")

	Dim = lipgloss.NewStyle().Faint(true)

	Bold = lipgloss.NewStyle().Bold(true)

	Accent = Magenta
)
