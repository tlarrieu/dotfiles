package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lucasb-eyer/go-colorful"

	"deck/source"
)

// Styles from coloriage's theme (~/.config/deck/theme.json), blended from
// its colors. Without a theme: magenta, and reversed video for the band; the
// rest dimmed or plain.
var band, bandCap, prompt, cursorRow, cardLine, match, copying, codeBack lipgloss.Style

// found, foundHere: the search's matches, the one I'm on (coloriage's
// sel.dim, accent.dim)
var found, foundHere lipgloss.Style

var pill, pillCap lipgloss.Style

// behind: a side pill, behind a tab's not shown; no background: no theme.
// bandSide: behind the one shown's, its side not
var behind, bandSide lipgloss.Style

// frameLit: a selected comment's frame: the accent at 60% into the
// background; brighter, it outshone what it frames, fainter, it faded
var frameLit lipgloss.Style

// boxLit: the border of a request's card I'm in, the accent at 60%: told from
// the faint one of a card waiting on me, quieter than what's in it
var boxLit lipgloss.Style

// muted: text of less weight, not dimmed all the way (faint fades it whole)
var muted lipgloss.Style

// soft: a step back from the rest, short of dimmed
var soft lipgloss.Style

// past: an agent's earlier turns, dimmer than soft
var past lipgloss.Style

// codeInline: inline code's background, darker than codeBack, as markview
// draws it in neovim; older themes: codeBack
var codeInline lipgloss.Style
var glowFrom, glowTo string
var glowTones map[string]string

// fadeBg: the theme's background, faded into under a peek; "": no theme.
// fadeTones: the theme's colors by terminal index (0 to 15; the foreground's
// at -1)
var fadeBg string
var fadeTones map[int]string

var barTones = defaultBar

// themeDir: where coloriage writes deck's theme, linking the current one
func themeDir() string {
	return filepath.Join(source.ConfigHome(), "deck")
}

// palette: a message too, for the program to apply
type palette struct {
	accent, band, bandCap, prompt, cursorRow, cardLine, match, copying, codeBack, codeInline lipgloss.Style
	pill, pillCap, behind                                                                    lipgloss.Style
	frameLit, muted, soft, past                                                              lipgloss.Style
	glowFrom, glowTo                                                                         string
	glowTones                                                                                map[string]string
	fadeBg                                                                                   string
	fadeTones                                                                                map[int]string
	bar                                                                                      barColors
	modes                                                                                    map[barMode]modeTones
	found, foundHere, boxLit                                                                 lipgloss.Style
}

// bandDim: on the band, its ink faded into it: the foreground's, faded too,
// weighs more than the title
type modeTones struct {
	band, bandDim, bandCap, cursorRow, frameLit lipgloss.Style
	on                                          bandOn
	side                                        lipgloss.Style
}

var bandDim lipgloss.Style

// bandOn: the band under the cursor: its ink and its back swapped
type bandOn struct{ text, dim, cap lipgloss.Style }

var bandLit bandOn

func bandOnOf(ink, back string) bandOn {
	on := bandOn{text: bg(ink).Foreground(lipgloss.Color(back)), cap: fg(ink)}
	if back == "" {
		on.text = fg(ink).Reverse(true)
	}
	on.dim = on.text
	if c := blend(back, ink, 0.6); c != "" {
		on.dim = bg(ink).Foreground(lipgloss.Color(c))
	}
	return on
}

func bandDimOf(band lipgloss.Style, ink, back string) lipgloss.Style {
	if c := blend(ink, back, 0.45); c != "" {
		return bg(back).Foreground(lipgloss.Color(c))
	}
	return band.Faint(true)
}

// sideOf: a side pill's, unlit: a mode's color halfway into the background,
// darker than its band, short of the lit one
func sideOf(c, ink, back string) lipgloss.Style {
	tone := blend(c, back, 0.5)
	if tone == "" {
		return dim
	}
	return bg(tone).Foreground(lipgloss.Color(legible(c, ink, tone)))
}

// modeColors: each mode's color, normal's the accent's; by the theme's name,
// else the terminal's color
var modeColors = map[barMode][2]string{modeInsert: {"green", "2"}, modeCommand: {"magenta", "5"}, modeLines: {"cyan", "6"}, modeVisual: {"blue", "4"}}

var modeStyles map[barMode]modeTones

func useMode(mode barMode) {
	t, ok := modeStyles[mode]
	if !ok {
		t = modeStyles[modeNormal]
	}
	band, bandDim, bandCap, cursorRow, frameLit, bandLit, bandSide = t.band, t.bandDim, t.bandCap, t.cursorRow, t.frameLit, t.on, t.side
}

// barColors: the bottom line's, as my nvim's statusline has them (lualine's
// theme). No theme: the terminal's own colors
type barColors struct {
	ink, dark, mid, strip, stripInk, fail, stale string
	modes                                        map[barMode][2]string // (dark, mid) by mode, but normal's
	modeInk                                      string                // a mode's mid block's ink
}

// barMode: what keys do now, as nvim's modes tell it
type barMode int

const (
	modeNormal  barMode = iota
	modeInsert          // typing: the filter, a picker's, a prompt
	modeVisual          // a range of lines (v)
	modeCommand         // a chord begun
	modeLines           // a cursor: comment mode, line mode
)

var defaultBar = barColors{ink: "7", dark: "0", mid: "8", fail: "1", stale: "3",
	modes: map[barMode][2]string{modeInsert: {"2", "2"}, modeVisual: {"4", "4"}, modeCommand: {"5", "5"}, modeLines: {"6", "6"}}, modeInk: "0"}

func loadPalette() palette {
	p := palette{magenta, lipgloss.NewStyle().Reverse(true).Inherit(magenta), magenta, bold, lipgloss.NewStyle(), dim, lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(),
		magenta.Faint(true), lipgloss.NewStyle(), dim, dim, "", "", nil, "", nil, defaultBar, nil, lipgloss.NewStyle(), lipgloss.NewStyle(), magenta}
	p.modes = map[barMode]modeTones{modeNormal: {p.band, p.band.Faint(true), p.bandCap, p.cursorRow, p.frameLit, bandOnOf("5", "0"), dim}}
	for mode, c := range modeColors { // no theme: the terminal's color, reversed, as the accent's
		ink := fg(c[1])
		back := lipgloss.NewStyle().Reverse(true).Inherit(ink)
		p.modes[mode] = modeTones{back, back.Faint(true), ink, lipgloss.NewStyle(), ink.Faint(true), bandOnOf(c[1], "0"), dim}
	}
	var theme struct {
		Accent, Band, Prompt, Code, Bg, Fg, Red, Green, Yellow, Blue, Magenta, Cyan string
	}
	data, err := os.ReadFile(filepath.Join(themeDir(), "theme.json"))
	if err != nil || json.Unmarshal(data, &theme) != nil || theme.Accent == "" {
		return p
	}
	p.fadeBg = blend(theme.Bg, theme.Bg, 1) // checked: "" unless #rrggbb
	p.fadeTones = map[int]string{}
	for i, c := range []string{theme.Bg, theme.Red, theme.Green, theme.Yellow, theme.Blue, theme.Magenta, theme.Cyan, theme.Fg} {
		if blend(c, c, 1) != "" {
			p.fadeTones[i], p.fadeTones[i+8] = c, c
		}
	}
	if blend(theme.Fg, theme.Fg, 1) != "" {
		p.fadeTones[-1] = theme.Fg
	}
	byName := map[string]string{"green": theme.Green, "magenta": theme.Magenta, "cyan": theme.Cyan, "blue": theme.Blue}
	soft := lipgloss.Color(cmp.Or(theme.Band, theme.Accent))
	p.accent = fg(theme.Accent)
	p.boxLit = fg(cmp.Or(blend(theme.Accent, theme.Bg, 0.6), theme.Accent))
	p.band = lipgloss.NewStyle().Background(soft).Foreground(lipgloss.Color(theme.Accent))
	p.bandCap = lipgloss.NewStyle().Foreground(soft)
	p.match = lipgloss.NewStyle().Background(soft)
	if c := blend(theme.Accent, theme.Bg, 0.1); c != "" {
		p.found = bg(c)
		p.copying = bg(blend(theme.Accent, theme.Bg, 0.25))
		if theme.Fg != "" {
			p.found = p.found.Foreground(lipgloss.Color(theme.Fg))
		}
		p.foundHere = bg(blend(theme.Accent, theme.Bg, 0.2)).Foreground(lipgloss.Color(theme.Accent))
	}
	if c := blend(cmp.Or(theme.Band, theme.Accent), theme.Bg, 0.3); c != "" {
		p.cursorRow = bg(c)
	}
	if c := blend(theme.Accent, theme.Bg, 0.6); c != "" {
		p.frameLit = fg(c)
	}
	p.modes[modeNormal] = modeTones{p.band, bandDimOf(p.band, theme.Accent, string(soft)), p.bandCap, p.cursorRow, p.frameLit, bandOnOf(theme.Accent, theme.Bg), sideOf(theme.Accent, theme.Fg, theme.Bg)}
	for mode, name := range modeColors {
		c := byName[name[0]]
		soft := blend(c, theme.Bg, 0.3)
		if soft == "" {
			continue
		}
		t := modeTones{band: bg(soft).Foreground(lipgloss.Color(c)),
			bandDim: bandDimOf(bg(soft).Foreground(lipgloss.Color(c)), c, soft), bandCap: fg(soft), frameLit: fg(blend(c, theme.Bg, 0.6)), on: bandOnOf(c, theme.Bg), side: sideOf(c, theme.Fg, theme.Bg)}
		if row := blend(soft, theme.Bg, 0.3); row != "" {
			t.cursorRow = bg(row)
		}
		p.modes[mode] = t
	}
	for style, f := range map[*lipgloss.Style]float64{&p.muted: 0.5, &p.soft: 0.7, &p.past: 0.6, &p.cardLine: 0.1} {
		if c := blend(theme.Fg, theme.Bg, f); c != "" {
			*style = fg(c)
		}
	}
	if c := blend(theme.Fg, theme.Bg, 0.07); c != "" {
		p.pill = bg(c).Inherit(dim)
		p.pillCap = fg(c)
		p.behind = bg(blend(theme.Fg, theme.Bg, 0.25))
	}
	// The prompt's: older themes lack it, so a twentieth of the foreground
	// into the background
	prompt := cmp.Or(theme.Prompt, blend(theme.Fg, theme.Bg, 0.05))
	if prompt != "" {
		p.prompt = bg(prompt)
		p.codeBack = p.prompt
	}
	if dim := blend(theme.Fg, theme.Bg, 0.6); dim != "" {
		p.bar = barColors{ink: theme.Bg, dark: theme.Fg, mid: dim, strip: prompt, stripInk: dim,
			fail: cmp.Or(theme.Red, "1"), stale: cmp.Or(theme.Yellow, "3"), modeInk: theme.Fg, modes: map[barMode][2]string{}}
		for mode, c := range map[barMode]string{modeInsert: theme.Green, modeVisual: theme.Blue, modeCommand: theme.Magenta, modeLines: theme.Cyan} {
			if soft := blend(c, theme.Bg, 0.2); soft != "" {
				p.bar.modes[mode] = [2]string{c, soft}
			}
		}
	}
	p.codeInline = p.codeBack
	if blend(theme.Code, theme.Code, 1) != "" {
		p.codeInline = bg(theme.Code)
	}
	if blend(theme.Bg, theme.Bg, 1) != "" {
		p.glowFrom = theme.Bg
	}
	if blend(theme.Blue, theme.Bg, 1) != "" {
		p.glowTo = theme.Blue
	}
	p.glowTones = map[string]string{}
	for k, c := range map[string]string{"": theme.Fg, "1": theme.Red, "2": theme.Green, "3": theme.Yellow, "4": theme.Blue, "5": theme.Magenta, "6": theme.Cyan} {
		if blend(c, c, 1) != "" {
			p.glowTones[k] = c
		}
	}
	return p
}

// blend: f of a, the rest of b ("#rrggbb" both); "" if either isn't one
func blend(a, b string, f float64) string {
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

// legible: tone on bg, its hue kept, its lightness brought toward ink's until
// it's seen there; as it is unless all are "#rrggbb"
func legible(tone, ink, bg string) string {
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

// apply: on the program's goroutine only (Update), as View reads them
func (p palette) apply() {
	accent, band, bandCap, prompt, cursorRow, cardLine, match, copying, codeBack, codeInline = p.accent, p.band, p.bandCap, p.prompt, p.cursorRow, p.cardLine, p.match, p.copying, p.codeBack, p.codeInline
	bandDim, bandLit, bandSide = p.modes[modeNormal].bandDim, p.modes[modeNormal].on, p.modes[modeNormal].side
	frameLit, muted, soft, past, modeStyles = p.frameLit, p.muted, p.soft, p.past, p.modes
	pill, pillCap, behind = p.pill, p.pillCap, p.behind
	found, foundHere, boxLit = p.found, p.foundHere, p.boxLit
	glowFrom, glowTo, glowTones = p.glowFrom, p.glowTo, p.glowTones
	fadeBg, fadeTones = p.fadeBg, p.fadeTones
	barTones = p.bar
}

func init() { loadPalette().apply() }

func watchPalette(p *tea.Program) {
	watch(map[string]string{themeDir(): "theme"}, time.Hour, nil, func([]string) { p.Send(loadPalette()) })
}
