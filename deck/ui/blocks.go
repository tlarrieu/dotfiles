package ui

import (
	"deck/glyphs"
	"deck/theme"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
)

// Block: a block of a status line, as nvim's: fg, bg: "": none. lead: a
// glyph its text may start with, in leadFg
type Block struct{ Text, Fg, Bg, Lead, LeadFg string }

// Before: b before right's, in one block with the first when of its color; no
// text: none
func (b Block) Before(right []Block) []Block {
	if b.Text == "" {
		return right
	}
	if len(right) > 0 && right[0].Bg == b.Bg {
		b.Text += " " + glyphs.SepThinRight + " " + right[0].Text
		return append([]Block{b}, right[1:]...)
	}
	return append([]Block{b}, right...)
}

// DrawBlocks: a status line's ends, slanted into each other, then into the
// strip between them
func DrawBlocks(left, right []Block) (l, r string) {
	strip := theme.Bar.Strip
	for i, b := range left {
		next := strip
		if i+1 < len(left) {
			next = left[i+1].Bg
		}
		l += b.draw() + theme.Tones(b.Bg, next).Render(glyphs.SepRight)
	}
	prev := strip
	for _, b := range right {
		r += theme.Tones(b.Bg, prev).Render(glyphs.SepLeft) + b.draw()
		prev = b.Bg
	}
	return l, r
}

func (b Block) draw() string {
	text := " " + b.Text + " "
	if rest, ok := strings.CutPrefix(text, " "+b.Lead+" "); ok && b.Lead != "" {
		return theme.Tones(b.LeadFg, b.Bg).Render(" "+b.Lead+" ") + theme.Tones(b.Fg, b.Bg).Render(rest)
	}
	return theme.Tones(b.Fg, b.Bg).Render(text)
}

// TypedWide: how wide they are: a bit more than the narrowest picker.
const TypedWide = 58

// TypedBox: an input's box, to draw over the app, its glyph first, count at its
// end; terms: a filter's, its words' hint told while it's empty
func TypedBox(glyph string, in textinput.Model, count string, terms bool, width int) []string {
	inner := max(min(TypedWide, width-8), 1)
	bar := theme.Tones(theme.Bar.Ink, theme.Bar.Dark)
	lead := PromptLead(glyph)
	typed := TypedIn
	if terms {
		typed = TypedTerms
	}
	line := lead + typed(in.Value(), in.Position(), max(inner-Width(lead)-Width(count)-2, 1))
	line += strings.Repeat(" ", max(inner+1-Width(line)-Width(count), 0)) + count
	blank := Shade(strings.Repeat(" ", inner+2), inner+2, bar)
	return []string{blank, Shade(Pad(line, inner+2), inner+2, bar), blank}
}
