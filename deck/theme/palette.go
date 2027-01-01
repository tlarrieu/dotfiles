// Package theme: what colors are decided by: the styles of a theme's file,
// blended from its colors, those that follow the mode, the glow and the fade.
//
// The styles are the package's variables, one theme at a time:
// Load(file).Apply(), then UseMode, on the program's goroutine, as they're
// read there.
package theme

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/lucasb-eyer/go-colorful"
)

// Styles from a theme's file (coloriage's: #rrggbb by name), blended from its
// colors. Without a theme: magenta, and reversed video for the band; the
// rest dimmed or plain.
var Band, BandCap, Prompt, CursorRow, CardLine, Match, Copying, CodeBack lipgloss.Style

// found, FoundHere: the search's matches, the one I'm on (coloriage's
// sel.dim, accent.dim)
var Found, FoundHere lipgloss.Style

var Pill, PillCap lipgloss.Style

// Behind: a side pill, behind a tab's not shown; no background: no theme.
// BandSide: behind the one shown's, its side not
var Behind, BandSide lipgloss.Style

// FrameLit: a selected comment's frame: the accent at 60% into the
// background; brighter, it outshone what it frames, fainter, it faded
var FrameLit lipgloss.Style

// BoxLit: the border of a request's card I'm in, the accent at 60%: told from
// the faint one of a card waiting on me, quieter than what's in it
var BoxLit lipgloss.Style

// Muted: text of less weight, not dimmed all the way (faint fades it whole)
var Muted lipgloss.Style

// Soft: a step back from the rest, short of dimmed
var Soft lipgloss.Style

// Past: an agent's earlier turns, dimmer than soft
var Past lipgloss.Style

// CodeInline: inline code's background, darker than CodeBack, as markview
// draws it in neovim; older themes: CodeBack
var CodeInline lipgloss.Style
var GlowFrom, GlowTo string
var GlowTones map[string]string

// FadeBg: the theme's background, faded into under a peek; "": no theme.
// FadeTones: the theme's colors by terminal index (0 to 15; the foreground's
// at -1)
var FadeBg string
var FadeTones map[int]string

var Bar = defaultBar

// Palette: a message too, for the program to apply
type Palette struct {
	accent, Band, bandCap, prompt, cursorRow, cardLine, match, copying, codeBack, codeInline lipgloss.Style
	pill, pillCap, behind                                                                    lipgloss.Style
	frameLit, muted, soft, past                                                              lipgloss.Style
	glowFrom, glowTo                                                                         string
	glowTones                                                                                map[string]string
	fadeBg                                                                                   string
	fadeTones                                                                                map[int]string
	bar                                                                                      barColors
	modes                                                                                    map[Mode]ModeTones
	found, foundHere, boxLit                                                                 lipgloss.Style
}

// BandDim: on the band, its ink faded into it: the foreground's, faded too,
// weighs more than the title
type ModeTones struct {
	Band, bandDim, BandCap, CursorRow, FrameLit lipgloss.Style
	on                                          bandOn
	side                                        lipgloss.Style
}

var BandDim lipgloss.Style

// bandOn: the band under the cursor: its ink and its back swapped
type bandOn struct{ Text, Dim, Cap lipgloss.Style }

var BandLit bandOn

func bandOnOf(ink, back string) bandOn {
	on := bandOn{Text: Bg(ink).Foreground(lipgloss.Color(back)), Cap: Fg(ink)}
	if back == "" {
		on.Text = Fg(ink).Reverse(true)
	}
	on.Dim = on.Text
	if c := Blend(back, ink, 0.6); c != "" {
		on.Dim = Bg(ink).Foreground(lipgloss.Color(c))
	}
	return on
}

func bandDimOf(band lipgloss.Style, ink, back string) lipgloss.Style {
	if c := Blend(ink, back, 0.45); c != "" {
		return Bg(back).Foreground(lipgloss.Color(c))
	}
	return band.Faint(true)
}

// sideOf: a side pill's, unlit: a mode's color halfway into the background,
// darker than its band, short of the lit one
func sideOf(c, ink, back string) lipgloss.Style {
	tone := Blend(c, back, 0.5)
	if tone == "" {
		return Dim
	}
	return Bg(tone).Foreground(lipgloss.Color(Legible(c, ink, tone)))
}

// modeColors: each mode's color, normal's the accent's; by the theme's name,
// else the terminal's color
var modeColors = map[Mode][2]string{ModeInsert: {"green", "2"}, ModeCommand: {"magenta", "5"}, ModeLines: {"cyan", "6"}, ModeVisual: {"blue", "4"}}

var ModeStyles map[Mode]ModeTones

func UseMode(mode Mode) {
	t, ok := ModeStyles[mode]
	if !ok {
		t = ModeStyles[ModeNormal]
	}
	Band, BandDim, BandCap, CursorRow, FrameLit, BandLit, BandSide = t.Band, t.bandDim, t.BandCap, t.CursorRow, t.FrameLit, t.on, t.side
}

// barColors: the bottom line's, as my nvim's statusline has them (lualine's
// theme). No theme: the terminal's own colors
type barColors struct {
	Ink, Dark, Mid, Strip, StripInk, Fail, Stale string
	Modes                                        map[Mode][2]string // (dark, mid) by mode, but normal's
	ModeInk                                      string             // a mode's mid block's ink
}

// Mode: what keys do now, as nvim's modes tell it
type Mode int

const (
	ModeNormal  Mode = iota
	ModeInsert       // typing: the filter, a picker's, a prompt
	ModeVisual       // a range of lines (v)
	ModeCommand      // a chord begun
	ModeLines        // a cursor: comment mode, line mode
)

var defaultBar = barColors{Ink: "7", Dark: "0", Mid: "8", Fail: "1", Stale: "3",
	Modes: map[Mode][2]string{ModeInsert: {"2", "2"}, ModeVisual: {"4", "4"}, ModeCommand: {"5", "5"}, ModeLines: {"6", "6"}}, ModeInk: "0"}

// Load: file's; "", missing or not one: the palette without a theme
func Load(file string) Palette {
	p := Palette{Magenta, lipgloss.NewStyle().Reverse(true).Inherit(Magenta), Magenta, Bold, lipgloss.NewStyle(), Dim, lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(),
		Magenta.Faint(true), lipgloss.NewStyle(), Dim, Dim, "", "", nil, "", nil, defaultBar, nil, lipgloss.NewStyle(), lipgloss.NewStyle(), Magenta}
	p.modes = map[Mode]ModeTones{ModeNormal: {p.Band, p.Band.Faint(true), p.bandCap, p.cursorRow, p.frameLit, bandOnOf("5", "0"), Dim}}
	for mode, c := range modeColors { // no theme: the terminal's color, reversed, as the accent's
		ink := Fg(c[1])
		back := lipgloss.NewStyle().Reverse(true).Inherit(ink)
		p.modes[mode] = ModeTones{back, back.Faint(true), ink, lipgloss.NewStyle(), ink.Faint(true), bandOnOf(c[1], "0"), Dim}
	}
	var theme struct {
		Accent, Band, Prompt, Code, Bg, Fg, Red, Green, Yellow, Blue, Magenta, Cyan string
	}
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &theme) != nil || theme.Accent == "" {
		return p
	}
	p.fadeBg = Blend(theme.Bg, theme.Bg, 1) // checked: "" unless #rrggbb
	p.fadeTones = map[int]string{}
	for i, c := range []string{theme.Bg, theme.Red, theme.Green, theme.Yellow, theme.Blue, theme.Magenta, theme.Cyan, theme.Fg} {
		if Blend(c, c, 1) != "" {
			p.fadeTones[i], p.fadeTones[i+8] = c, c
		}
	}
	if Blend(theme.Fg, theme.Fg, 1) != "" {
		p.fadeTones[-1] = theme.Fg
	}
	byName := map[string]string{"green": theme.Green, "magenta": theme.Magenta, "cyan": theme.Cyan, "blue": theme.Blue}
	soft := lipgloss.Color(cmp.Or(theme.Band, theme.Accent))
	p.accent = Fg(theme.Accent)
	p.boxLit = Fg(cmp.Or(Blend(theme.Accent, theme.Bg, 0.6), theme.Accent))
	p.Band = lipgloss.NewStyle().Background(soft).Foreground(lipgloss.Color(theme.Accent))
	p.bandCap = lipgloss.NewStyle().Foreground(soft)
	p.match = lipgloss.NewStyle().Background(soft)
	if c := Blend(theme.Accent, theme.Bg, 0.1); c != "" {
		p.found = Bg(c)
		p.copying = Bg(Blend(theme.Accent, theme.Bg, 0.25))
		if theme.Fg != "" {
			p.found = p.found.Foreground(lipgloss.Color(theme.Fg))
		}
		p.foundHere = Bg(Blend(theme.Accent, theme.Bg, 0.2)).Foreground(lipgloss.Color(theme.Accent))
	}
	if c := Blend(cmp.Or(theme.Band, theme.Accent), theme.Bg, 0.3); c != "" {
		p.cursorRow = Bg(c)
	}
	if c := Blend(theme.Accent, theme.Bg, 0.6); c != "" {
		p.frameLit = Fg(c)
	}
	p.modes[ModeNormal] = ModeTones{p.Band, bandDimOf(p.Band, theme.Accent, string(soft)), p.bandCap, p.cursorRow, p.frameLit, bandOnOf(theme.Accent, theme.Bg), sideOf(theme.Accent, theme.Fg, theme.Bg)}
	for mode, name := range modeColors {
		c := byName[name[0]]
		soft := Blend(c, theme.Bg, 0.3)
		if soft == "" {
			continue
		}
		t := ModeTones{Band: Bg(soft).Foreground(lipgloss.Color(c)),
			bandDim: bandDimOf(Bg(soft).Foreground(lipgloss.Color(c)), c, soft), BandCap: Fg(soft), FrameLit: Fg(Blend(c, theme.Bg, 0.6)), on: bandOnOf(c, theme.Bg), side: sideOf(c, theme.Fg, theme.Bg)}
		if row := Blend(soft, theme.Bg, 0.3); row != "" {
			t.CursorRow = Bg(row)
		}
		p.modes[mode] = t
	}
	for style, f := range map[*lipgloss.Style]float64{&p.muted: 0.5, &p.soft: 0.7, &p.past: 0.6, &p.cardLine: 0.1} {
		if c := Blend(theme.Fg, theme.Bg, f); c != "" {
			*style = Fg(c)
		}
	}
	if c := Blend(theme.Fg, theme.Bg, 0.07); c != "" {
		p.pill = Bg(c).Inherit(Dim)
		p.pillCap = Fg(c)
		p.behind = Bg(Blend(theme.Fg, theme.Bg, 0.25))
	}
	// The prompt's: older themes lack it, so a twentieth of the foreground
	// into the background
	prompt := cmp.Or(theme.Prompt, Blend(theme.Fg, theme.Bg, 0.05))
	if prompt != "" {
		p.prompt = Bg(prompt)
		p.codeBack = p.prompt
	}
	if dim := Blend(theme.Fg, theme.Bg, 0.6); dim != "" {
		p.bar = barColors{Ink: theme.Bg, Dark: theme.Fg, Mid: dim, Strip: prompt, StripInk: dim,
			Fail: cmp.Or(theme.Red, "1"), Stale: cmp.Or(theme.Yellow, "3"), ModeInk: theme.Fg, Modes: map[Mode][2]string{}}
		for mode, c := range map[Mode]string{ModeInsert: theme.Green, ModeVisual: theme.Blue, ModeCommand: theme.Magenta, ModeLines: theme.Cyan} {
			if soft := Blend(c, theme.Bg, 0.2); soft != "" {
				p.bar.Modes[mode] = [2]string{c, soft}
			}
		}
	}
	p.codeInline = p.codeBack
	if Blend(theme.Code, theme.Code, 1) != "" {
		p.codeInline = Bg(theme.Code)
	}
	if Blend(theme.Bg, theme.Bg, 1) != "" {
		p.glowFrom = theme.Bg
	}
	if Blend(theme.Blue, theme.Bg, 1) != "" {
		p.glowTo = theme.Blue
	}
	p.glowTones = map[string]string{}
	for k, c := range map[string]string{"": theme.Fg, "1": theme.Red, "2": theme.Green, "3": theme.Yellow, "4": theme.Blue, "5": theme.Magenta, "6": theme.Cyan} {
		if Blend(c, c, 1) != "" {
			p.glowTones[k] = c
		}
	}
	return p
}

// Blend: f of a, the rest of b ("#rrggbb" both); "" if either isn't one
func Blend(a, b string, f float64) string {
	var ra, ga, ba, rb, gb, bb int
	if _, err := fmt.Sscanf(a, "#%02x%02x%02x", &ra, &ga, &ba); err != nil || len(a) != 7 {
		return ""
	}
	if _, err := fmt.Sscanf(b, "#%02x%02x%02x", &rb, &gb, &bb); err != nil || len(b) != 7 {
		return ""
	}
	mix := func(x, y int) int { return int(math.Round(f*float64(x) + (1-f)*float64(y))) }
	return fmt.Sprintf("#%02x%02x%02x", mix(ra, rb), mix(ga, gb), mix(ba, bb))
}

// seenOn: a glyph's contrast at least, as WCAG has it
const seenOn = 3.0

// Legible: tone on bg, its hue kept, its lightness brought toward ink's until
// it's seen there; as it is unless all are "#rrggbb"
func Legible(tone, ink, bg string) string {
	c, err1 := colorful.Hex(tone)
	i, err2 := colorful.Hex(ink)
	b, err3 := colorful.Hex(bg)
	if cmp.Or(err1, err2, err3) != nil {
		return tone
	}
	lum := func(c colorful.Color) float64 {
		r, g, b := c.LinearRgb()
		return 0.2126*r + 0.7152*g + 0.0722*b
	}
	seen := func(c colorful.Color) bool {
		x, y := lum(c), lum(b)
		return (max(x, y)+0.05)/(min(x, y)+0.05) >= seenOn
	}
	h, chroma, from := c.Hcl()
	_, _, to := i.Hcl()
	for f := 0.0; f <= 1 && !seen(c); f += 0.05 {
		c = colorful.Hcl(h, chroma, from+(to-from)*f).Clamped()
	}
	return c.Hex()
}

// Apply: on the program's goroutine only (Update), as View reads them
func (p Palette) Apply() {
	Accent, Band, BandCap, Prompt, CursorRow, CardLine, Match, Copying, CodeBack, CodeInline = p.accent, p.Band, p.bandCap, p.prompt, p.cursorRow, p.cardLine, p.match, p.copying, p.codeBack, p.codeInline
	BandDim, BandLit, BandSide = p.modes[ModeNormal].bandDim, p.modes[ModeNormal].on, p.modes[ModeNormal].side
	FrameLit, Muted, Soft, Past, ModeStyles = p.frameLit, p.muted, p.soft, p.past, p.modes
	Pill, PillCap, Behind = p.pill, p.pillCap, p.behind
	Found, FoundHere, BoxLit = p.found, p.foundHere, p.boxLit
	GlowFrom, GlowTo, GlowTones = p.glowFrom, p.glowTo, p.glowTones
	FadeBg, FadeTones = p.fadeBg, p.fadeTones
	Bar = p.bar
}

func init() { Load("").Apply() }
