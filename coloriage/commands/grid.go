package commands

import (
	"strings"

	"deck/glyphs"
	"deck/theme"
	"deck/ui"

	"github.com/charmbracelet/lipgloss"

	"github.com/tlarrieu/coloriage/colors"
)

// A grid of cards, one a theme: its name over its colors, on its own
// background

const (
	cardWide = 20 // its border's in
	cardHigh = 4
	gap      = 1 // between two, side by side
	above    = 1 // a line, blank (see shapes.place)
	below    = 2 // a blank one, and the filter's
)

type card struct {
	id      int // its images' (see shapes)
	name    string
	palette colors.Palette
	current bool
}

func cards(all []string, current, mode string) []card {
	out := make([]card, 0, len(all))
	for i, name := range all {
		if t, err := colors.LoadTheme(name); err == nil {
			out = append(out, card{i + 1, name, t.Of(mode), name == current})
		}
	}
	return out
}

// draw: on: the one picked, framed in its accent. shaped: on an image, its
// background and frame (see shapes); else its cells painted
func (c card) draw(on, shaped bool) []string {
	p, inner := c.palette, cardWide-2
	back := theme.Plain()
	if !shaped {
		back = theme.Bg(p.Bg.Base.String())
	}
	tone := func(c colors.Color) lipgloss.Style { return back.Foreground(lipgloss.Color(c.String())) }

	mark := " "
	if c.current {
		mark = glyphs.Success
	}
	name := tone(p.Fg.Base).Bold(true).Render(ui.Pad(" "+ui.Cut(c.name, inner-4), inner-2)) + tone(p.Accent.Base).Render(mark+" ")
	dots := back.Render(" ")
	for _, c := range []colors.CompositeColor{p.Red, p.Yellow, p.Green, p.Cyan, p.Blue, p.Magenta} {
		dots += tone(c.Base).Render("●") + back.Render(" ")
	}
	dots += back.Render(strings.Repeat(" ", max(inner-ui.Width(dots), 0)))
	if shaped {
		blank := strings.Repeat(" ", cardWide)
		return []string{blank, " " + name + " ", " " + dots + " ", blank}
	}

	edge, b := tone(p.Bg.Dimmer), lipgloss.RoundedBorder()
	if on {
		edge = tone(p.Accent.Base)
	}
	return []string{
		edge.Render(b.TopLeft + strings.Repeat(b.Top, inner) + b.TopRight),
		edge.Render(b.Left) + name + edge.Render(b.Right),
		edge.Render(b.Left) + dots + edge.Render(b.Right),
		edge.Render(b.BottomLeft + strings.Repeat(b.Bottom, inner) + b.BottomRight),
	}
}

// grid: how the cards are laid out in a window: as many a row as fit, those
// that don't fit under scrolled to
type grid struct {
	columns, rows int // in sight
	width         int // the window's
	top           int
	filter        int // its line
	from          int // the first row in sight
}

// fit: for n cards, the one picked in sight, in the window's middle; most:
// unfiltered, so that the filter's line stays put
func (g *grid) fit(width, height, n, most, sel int) {
	g.columns = max(min((width+gap)/(cardWide+gap), most), 1)
	g.rows = max((height-above-below)/cardHigh, 1)
	all := (n + g.columns - 1) / g.columns
	row := sel / g.columns
	g.from = max(min(max(min(g.from, row), row-g.rows+1), all-g.rows), 0)
	g.width, g.filter = width, max(height-1, 0)
	if height-above-below > min((most+g.columns-1)/g.columns, g.rows)*cardHigh { // room to take it off the edge
		g.filter--
	}
	high := min(all, g.rows) * cardHigh
	g.top = max(min((height-high)/2, g.filter-1-high), above)
}

// left: where a row starts, among n cards: in the middle, be it not full
func (g *grid) left(row, n int) int {
	in := min(n-row*g.columns, g.columns)
	return max((g.width-in*(cardWide+gap)+gap)/2, 0)
}

func (g *grid) draw(shown []card, sel int, shaped bool) []string {
	var lines []string
	for row := g.from; row < g.from+g.rows && row*g.columns < len(shown); row++ {
		drawn := make([]string, cardHigh)
		for i := range drawn {
			drawn[i] = strings.Repeat(" ", g.left(row, len(shown)))
		}
		for k := row * g.columns; k < min((row+1)*g.columns, len(shown)); k++ {
			for i, l := range shown[k].draw(k == sel, shaped) {
				if k > row*g.columns {
					drawn[i] += strings.Repeat(" ", gap)
				}
				drawn[i] += l
			}
		}
		lines = append(lines, drawn...)
	}
	return lines
}

// at: the card under a cell, among n; -1: none
func (g *grid) at(x, y, n int) int {
	if y -= g.top; y < 0 || y/cardHigh >= g.rows {
		return -1
	}
	row := g.from + y/cardHigh
	if x -= g.left(row, n); x < 0 || x%(cardWide+gap) >= cardWide || x/(cardWide+gap) >= g.columns {
		return -1
	}
	if k := row*g.columns + x/(cardWide+gap); k < n {
		return k
	}
	return -1
}
