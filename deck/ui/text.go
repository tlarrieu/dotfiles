package ui

import (
	"deck/theme"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func Plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// SGR: the escape a style sets; "" for none (no colors)
func SGR(style interface{ Render(...string) string }) string {
	on := style.Render(" ")
	if i := strings.Index(on, " "); i > 0 {
		return on[:i]
	}
	return ""
}

// Hyperlink: s a link to url, as kitty shows them (shift+click: deck holds
// the mouse)
func Hyperlink(s, url string) string {
	if url == "" {
		return s
	}
	return "\x1b]8;;" + url + "\x1b\\" + s + "\x1b]8;;\x1b\\"
}

func WordPrefix(s, q string) bool {
	for _, word := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if strings.HasPrefix(word, q) {
			return true
		}
	}
	return false
}

func Width(s string) int { return lipgloss.Width(s) }

func Pad(s string, width int) string {
	if n := width - Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func PadLeft(s string, width int) string {
	if n := width - Width(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

// Cut: in time linear in s (a minified file's line, say).
func Cut(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if strings.Contains(s, "\n") { // a skill's description: a line all the same
		s = lineBreaks.ReplaceAllString(s, " ")
	}
	return ansi.Truncate(s, width, "…")
}

var lineBreaks = regexp.MustCompile(`\s*\n\s*`)

// CutLeft: as cut, from the left (a path keeps its file name)
func CutLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if n := Width(s); n > width {
		return ansi.TruncateLeft(s, n-width+1, "…")
	}
	return s
}

// Shade: line padded to width, on style's background throughout. Its styled
// parts reset it, so set again after each.
func Shade(line string, width int, style lipgloss.Style) string {
	set := SGR(style)
	if set == "" {
		return line
	}
	line = Pad(line, width)
	return set + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+set) + "\x1b[0m"
}

func Wrap(s string, width int, style lipgloss.Style) []string {
	return strings.Split(style.Width(max(width, 1)).Render(s), "\n")
}

func KeyHints(keys [][2]string, room int) string {
	var out string
	for _, k := range keys {
		hint := k[0] + " " + theme.Dim.Render(k[1])
		if out != "" {
			hint = theme.Dim.Render(" · ") + hint
		}
		if Width(out)+Width(hint) > room {
			break
		}
		out += hint
	}
	return out
}

func B2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ShortCount: thousands told as k
func ShortCount(n int) string {
	if n >= 1000 {
		return strconv.Itoa(n/1000) + "k"
	}
	return strconv.Itoa(n)
}

// TokenCount: millions as M too
func TokenCount(n int64) string {
	if n >= 999_500 {
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	}
	return ShortCount(int(n))
}
