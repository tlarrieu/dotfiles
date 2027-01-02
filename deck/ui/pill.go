package ui

import (
	"deck/glyphs"
	"deck/theme"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Pill: a tab's name, its count after a bar. The active one on a pill,
// the others dim, a cell each side with no theme, so none moves. key:
// its key's glyph first, dimmed ("": none).
func Pill(key, name string, on bool) string {
	style, tinted := theme.Pill, theme.Pill.GetBackground() != (lipgloss.NoColor{})
	if on {
		style = theme.Band.Bold(true)
	}
	mark := ""
	for r, _ := utf8.DecodeRuneInString(name); r >= 0xe000 && r <= 0xf8ff || r >= 0xf0000; r, _ = utf8.DecodeRuneInString(name) {
		glyph, rest, _ := strings.Cut(name, " ")
		mark, name = mark+glyph+" ", rest
	}
	// The count after a bar: a hole through the pill, the bar its full cell
	// height in the background's color.
	text := ""
	if tab, count, ok := strings.Cut(name, " "); ok {
		bar := style.Render("│")
		if theme.FadeBg != "" && (on || tinted) {
			bar = style.Faint(false).Foreground(theme.Fg(theme.FadeBg).GetForeground()).Render("│") // not faint: the hole whole
		}
		text = style.Render(mark+tab+" ") + bar + style.Render(" "+count)
	} else {
		text = style.Render(mark + name)
	}
	if key != "" {
		text = style.Bold(false).Faint(true).Render(key+" ") + text // two cells wide: its space styled with it
	}
	switch {
	case on:
		return banded(text)
	case !tinted:
		return " " + theme.Dim.Render(ansi.Strip(text)) + " "
	}
	return theme.PillCap.Render(glyphs.CapLeft) + text + theme.PillCap.Render(glyphs.CapRight)
}

// PillInk: the color of the active pill's text, the mode's as it is
func PillInk() lipgloss.Style {
	if c := theme.Band.GetForeground(); c != (lipgloss.NoColor{}) {
		return lipgloss.NewStyle().Foreground(c)
	}
	return theme.Accent
}

func banded(s string) string {
	return theme.BandCap.Render(glyphs.CapLeft) + s + theme.BandCap.Render(glyphs.CapRight)
}

// KeptPill: what an input on the bottom line holds, kept by enter, its glyph
// first.
func KeptPill(glyph, what string) string {
	return " " + theme.Accent.Render(glyph+" "+what)
}

// PillCount: a tab's count after its name, as a numeric glyph (0 its own);
// past 9, one telling 9+. A space after it, styled with it, two cells wide.
func PillCount(n int) string {
	switch {
	case n <= 0:
		return " " + glyphs.Zero + " "
	case n <= len(PickDigits):
		return " " + PickDigits[n-1].Glyph + " "
	}
	return " " + glyphs.NinePlus + " "
}

// Edged: p's side pill behind it, a cell more than count, told on it ("": its
// edge alone). Of the tab shown (on): in the mode's color, whole once lit (its
// side the one shown), else between the pill's and that; of another: grey
func Edged(p, count string, on, lit bool) string {
	side, front := theme.Behind, theme.PillCap
	if on {
		side, front = theme.BandSide, theme.BandCap
		if lit {
			side = theme.BandLit.Text
		}
	}
	under, ok := strings.CutSuffix(p, front.Render(glyphs.CapRight))
	if theme.Behind.GetBackground() == (lipgloss.NoColor{}) || !ok { // no theme: no two tones to tell the cards apart by
		side = theme.Dim
		if lit {
			side = theme.BandCap.Bold(true)
		}
		return p + side.Render(count+")")
	}
	c := side.GetBackground()
	if count != "" {
		count = side.Render(count)
	}
	return under + front.Background(c).Render(glyphs.CapRight) + count + lipgloss.NewStyle().Foreground(c).Render(glyphs.CapRight)
}

type TabSpot struct{ X, End, Tab int }

// PillBar: pills two cells apart, their spots noted, to be joined by a cell: the
// other is each one's, its side pill's edge there when something's on that side,
// wider by its count. Too wide: those counts go first, the edges kept, then
// keys, then the last tabs; the active one kept.
// sides: by tab, those with a side pill, its count; lit: the one on is on that side
func PillBar(build func(keys bool) []string, tabs []int, sides map[int]string, on int, lit bool, width int) (pills []string, spots []TabSpot) {
	pills = build(true)
	total := func() int {
		n := 0
		for _, t := range tabs {
			n += Width(sides[t])
		}
		for _, p := range pills {
			n += Width(p) + 2
		}
		if len(tabs) > 0 {
			if _, ok := sides[tabs[len(tabs)-1]]; ok {
				n++
			}
		}
		return n - 2
	}
	if total() > width {
		for t := range sides {
			sides[t] = ""
		}
	}
	if total() > width {
		pills = build(false)
	}
	for i := len(pills) - 1; i >= 0 && len(pills) > 1 && total() > width; i-- {
		if tabs[i] != on {
			pills, tabs = slices.Delete(pills, i, i+1), slices.Delete(tabs, i, i+1)
		}
	}
	x := 0
	for i, p := range pills {
		spot := TabSpot{x, x + Width(p), tabs[i]}
		if count, ok := sides[tabs[i]]; ok {
			pills[i] = Edged(p, count, tabs[i] == on, tabs[i] == on && lit)
			spot.End += Width(count) + 1
		} else if i < len(pills)-1 {
			pills[i] += " "
		}
		spots = append(spots, spot)
		x = max(spot.End+1, x+Width(p)+2)
	}
	return pills, spots
}

// Chip: a field's value on a pill, its glyph first, styled; unset: dimmed
func Chip(glyph, text string, glyphStyle lipgloss.Style, set bool) string {
	back := theme.Pill.GetBackground()
	tinted := back != (lipgloss.NoColor{})
	if text != "" { // (the glyph: two cells)
		text = " " + text
	}
	switch {
	case !tinted:
		if set {
			return "(" + glyphStyle.Render(glyph+" ") + text + ")"
		}
		return theme.Dim.Render("(" + glyph + " " + text + ")")
	case !set:
		return theme.PillCap.Render(glyphs.CapLeft) + theme.Pill.Faint(true).Render(glyph+" "+text) + theme.PillCap.Render(glyphs.CapRight)
	}
	return theme.PillCap.Render(glyphs.CapLeft) + glyphStyle.Background(back).Render(glyph+" ") + theme.Pill.Render(text) + theme.PillCap.Render(glyphs.CapRight)
}
