package theme

import "github.com/charmbracelet/lipgloss"

// The terminal's own palette (kitty's theme), as the rest of the desktop
func Fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

func Bg(c string) lipgloss.Style { return lipgloss.NewStyle().Background(lipgloss.Color(c)) }

var (
	Red, Green, Yellow, Blue, Magenta, Cyan = Fg("1"), Fg("2"), Fg("3"), Fg("4"), Fg("5"), Fg("6")

	Dim = lipgloss.NewStyle().Faint(true)

	Bold = lipgloss.NewStyle().Bold(true)

	Accent = Magenta
)

func Plain() lipgloss.Style { return lipgloss.NewStyle() }

// Tones: a text's color and its background's; "": none
func Tones(fg, bg string) lipgloss.Style {
	s := lipgloss.NewStyle()
	if fg != "" {
		s = s.Foreground(lipgloss.Color(fg))
	}
	if bg != "" {
		s = s.Background(lipgloss.Color(bg))
	}
	return s
}
