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

	"deck/source"
)

// The palette's accent, and a section's band (the accent blended into the
// background), which the terminal's 16 colors lack: from coloriage's theme
// for deck, ~/.config/deck/theme.json, a link to the current variant's
// (light.json or dark.json, see coloriage/templates/deck.tmpl). Without
// it: magenta, and reversed video for the band. My prompts in the Agent tab
// on a background of their own, as Claude Code shows them (the theme's
// dimmed background, as coloriage gives Claude Code's): bold, without a
// theme. The cursor's row on a background of its own: 30% the band's,
// none without a theme (its mark tells it, see row). A card's border (a
// ticket's facts, see ticketTab): a tenth of the foreground into the
// background, dimmed without a theme. Code fenced (see markdown)
// on the prompts' background, inline on the theme's code one (darker,
// else the same), none without a theme. The Thinking label's
// glow (see glow.go): from the background (glowFrom) to the theme's blue
// (glowTo), "" without; a ticket's to mark done (see glowed): to each
// part's color, the theme's (glowTones: by terminal color, "" for the
// foreground), none without
var band, bandCap, prompt, cursorRow, cardLine, match, codeBack lipgloss.Style

// found, foundHere: the search's matches, the one I'm on (see search.go), as
// my nvim's Search and CurSearch: the text on a tenth of the accent into the
// background, the accent on a fifth of it (coloriage's sel.dim, accent.dim)
var found, foundHere lipgloss.Style

// pill, pillCap: a tab not shown's pill (see tabPill): a faint tint, its
// text dimmed
var pill, pillCap lipgloss.Style

// frameLit: a selected comment's frame (see framed): the accent softened,
// 60% of it into the background (bright, it outshone what it frames;
// faint, it faded), dimmed without a theme
var frameLit lipgloss.Style

// muted: text of less weight than the rest, not dimmed all the way (a
// toggle's, see mdBlocks): half the foreground into the background;
// plain without a theme (faint, the only other, fades it whole)
var muted lipgloss.Style

// soft: text a step back from the rest, well short of dimmed (what the
// agent runs, its last turn's: see softened): 70% of the foreground into
// the background; dimmed without a theme
var soft lipgloss.Style

// past: what an agent's earlier turns said (see transcriptTurns), dimmer
// than soft, still easy to read: 60% of the foreground into the
// background; dimmed without a theme
var past lipgloss.Style

// codeInline: inline code's background, darker than codeBack (the
// theme's code, as markview draws it in neovim; a theme from before it:
// codeBack)
var codeInline lipgloss.Style
var glowFrom, glowTo string
var glowTones map[string]string

// fadeBg: the theme's background, what deck fades into under a peek (see
// fade); "": no theme (its colors dropped, dimmed, instead). fadeTones: the
// theme's colors for the terminal's (by index, 0 to 15: the bright ones as
// the others; the foreground's at -1), to fade them alike
var fadeBg string
var fadeTones map[int]string

// barTones: the bottom line's colors (see barColors)
var barTones = defaultBar

// themeDir: where coloriage writes deck's theme, and links the current one
func themeDir() string {
	return filepath.Join(source.ConfigHome(), "deck")
}

// palette: the styles the theme's colors make (see loadPalette); a
// message too, for the program to apply (see watchPalette)
type palette struct {
	accent, band, bandCap, prompt, cursorRow, cardLine, match, codeBack, codeInline lipgloss.Style
	pill, pillCap                                                                   lipgloss.Style
	frameLit, muted, soft, past                                                     lipgloss.Style
	glowFrom, glowTo                                                                string
	glowTones                                                                       map[string]string
	fadeBg                                                                          string
	fadeTones                                                                       map[int]string
	bar                                                                             barColors
	modes                                                                           map[barMode]modeTones
	found, foundHere                                                                lipgloss.Style
}

// modeTones: what a mode's color makes (see useMode): its band (a pill's,
// a section's, the filter's), its band's ends, its cursor's row, its
// selection's frame
type modeTones struct{ band, bandCap, cursorRow, frameLit lipgloss.Style }

// modeColors: each mode's color but normal's (the accent's), as the bottom
// line tells it: typing green, a chord magenta, a cursor (comment mode,
// line mode) cyan, a range of lines blue; by the theme's name, by the
// terminal's color without it
var modeColors = map[barMode][2]string{modeInsert: {"green", "2"}, modeCommand: {"magenta", "5"}, modeLines: {"cyan", "6"}, modeVisual: {"blue", "4"}}

// modeStyles: modeTones by mode (normal's: the accent's), the palette's
// (see apply)
var modeStyles map[barMode]modeTones

// useMode: the styles following the mode (band, bandCap, cursorRow,
// frameLit) in mode's color, for the frame drawn (see View)
func useMode(mode barMode) {
	t, ok := modeStyles[mode]
	if !ok {
		t = modeStyles[modeNormal]
	}
	band, bandCap, cursorRow, frameLit = t.band, t.bandCap, t.cursorRow, t.frameLit
}

// barColors: the bottom line's (see viewBottom), as my nvim's statusline
// has them (lualine's theme, see config/nvim/lua/colors): its ends' blocks
// (dark, a, z; mid, b, y) by mode, ink the background's; its strip, c,
// the prompt's, its ink the foreground dimmed; a failure's ink, red (on the strip);
// stale data's, yellow (see staleAfter).
// No theme: the terminal's own colors
type barColors struct {
	ink, dark, mid, strip, stripInk, fail, stale string
	modes                                        map[barMode][2]string // (dark, mid) by mode, but normal's
	modeInk                                      string                // a mode's mid block's ink
}

// barMode: what keys do now, as nvim's modes tell it (see barModeOf)
type barMode int

const (
	modeNormal  barMode = iota
	modeInsert          // typing: the filter, a picker's, a prompt
	modeVisual          // a range of lines (v, see lines.go)
	modeCommand         // a chord begun
	modeLines           // a cursor: comment mode (see talk.go), line mode (lines.go)
)

// defaultBar: the terminal's colors, no theme
var defaultBar = barColors{ink: "7", dark: "0", mid: "8", fail: "1", stale: "3",
	modes: map[barMode][2]string{modeInsert: {"2", "2"}, modeVisual: {"4", "4"}, modeCommand: {"5", "5"}, modeLines: {"6", "6"}}, modeInk: "0"}

func loadPalette() palette {
	p := palette{magenta, lipgloss.NewStyle().Reverse(true).Inherit(magenta), magenta, bold, lipgloss.NewStyle(), dim, lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(), lipgloss.NewStyle(),
		magenta.Faint(true), lipgloss.NewStyle(), dim, dim, "", "", nil, "", nil, defaultBar, nil, lipgloss.NewStyle(), lipgloss.NewStyle()}
	p.modes = map[barMode]modeTones{modeNormal: {p.band, p.bandCap, p.cursorRow, p.frameLit}}
	for mode, c := range modeColors { // (no theme: the terminal's color, reversed, as the accent's)
		ink := fg(c[1])
		p.modes[mode] = modeTones{lipgloss.NewStyle().Reverse(true).Inherit(ink), ink, lipgloss.NewStyle(), ink.Faint(true)}
	}
	var theme struct {
		Accent, Band, Prompt, Code, Bg, Fg, Red, Green, Yellow, Blue, Magenta, Cyan string
	}
	data, err := os.ReadFile(filepath.Join(themeDir(), "theme.json"))
	if err != nil || json.Unmarshal(data, &theme) != nil || theme.Accent == "" {
		return p
	}
	p.fadeBg = blend(theme.Bg, theme.Bg, 1) // (checked: "" unless #rrggbb)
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
	p.accent = lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Accent))
	// The band's title in the accent
	p.band = lipgloss.NewStyle().Background(soft).Foreground(lipgloss.Color(theme.Accent))
	p.bandCap = lipgloss.NewStyle().Foreground(soft)
	p.match = lipgloss.NewStyle().Background(soft) // (what the filter matched, in the rows: see highlight)
	if c := blend(theme.Accent, theme.Bg, 0.1); c != "" {
		p.found = lipgloss.NewStyle().Background(lipgloss.Color(c))
		if theme.Fg != "" {
			p.found = p.found.Foreground(lipgloss.Color(theme.Fg))
		}
		p.foundHere = lipgloss.NewStyle().Background(lipgloss.Color(blend(theme.Accent, theme.Bg, 0.2))).Foreground(lipgloss.Color(theme.Accent))
	}
	if c := blend(cmp.Or(theme.Band, theme.Accent), theme.Bg, 0.3); c != "" {
		p.cursorRow = lipgloss.NewStyle().Background(lipgloss.Color(c))
	}
	if c := blend(theme.Accent, theme.Bg, 0.6); c != "" { // (a selected comment's frame: the accent, softened, see frameLit)
		p.frameLit = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	p.modes[modeNormal] = modeTones{p.band, p.bandCap, p.cursorRow, p.frameLit}
	for mode, name := range modeColors { // (as the accent's: its band 30% of it into the background, as the theme's is, near enough)
		c := byName[name[0]]
		soft := blend(c, theme.Bg, 0.3)
		if soft == "" {
			continue
		}
		t := modeTones{band: lipgloss.NewStyle().Background(lipgloss.Color(soft)).Foreground(lipgloss.Color(c)),
			bandCap: lipgloss.NewStyle().Foreground(lipgloss.Color(soft)), frameLit: lipgloss.NewStyle().Foreground(lipgloss.Color(blend(c, theme.Bg, 0.6)))}
		if row := blend(soft, theme.Bg, 0.3); row != "" {
			t.cursorRow = lipgloss.NewStyle().Background(lipgloss.Color(row))
		}
		p.modes[mode] = t
	}
	if c := blend(theme.Fg, theme.Bg, 0.5); c != "" {
		p.muted = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	if c := blend(theme.Fg, theme.Bg, 0.7); c != "" {
		p.soft = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	if c := blend(theme.Fg, theme.Bg, 0.6); c != "" {
		p.past = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	if c := blend(theme.Fg, theme.Bg, 0.1); c != "" {
		p.cardLine = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	if c := blend(theme.Fg, theme.Bg, 0.07); c != "" { // (a tab not shown's pill: a tint, as a card's line)
		p.pill = lipgloss.NewStyle().Background(lipgloss.Color(c)).Inherit(dim)
		p.pillCap = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	// The prompt's: a theme from before it, a twentieth of the foreground
	// into the background (as coloriage's dimmed one, near enough)
	if c := cmp.Or(theme.Prompt, blend(theme.Fg, theme.Bg, 0.05)); c != "" {
		p.prompt = lipgloss.NewStyle().Background(lipgloss.Color(c))
		p.codeBack = p.prompt
	}
	if dim := blend(theme.Fg, theme.Bg, 0.6); dim != "" { // (nvim's fg.dim, as its palette has it: #7b7671 of #2b2826 on #f4ede4)
		p.bar = barColors{ink: theme.Bg, dark: theme.Fg, mid: dim, strip: cmp.Or(theme.Prompt, blend(theme.Fg, theme.Bg, 0.05)), stripInk: dim,
			fail: cmp.Or(theme.Red, "1"), stale: cmp.Or(theme.Yellow, "3"), modeInk: theme.Fg, modes: map[barMode][2]string{}}
		for mode, c := range map[barMode]string{modeInsert: theme.Green, modeVisual: theme.Blue, modeCommand: theme.Magenta, modeLines: theme.Cyan} {
			if soft := blend(c, theme.Bg, 0.2); soft != "" { // (nvim's .dim, near enough)
				p.bar.modes[mode] = [2]string{c, soft}
			}
		}
	}
	p.codeInline = p.codeBack
	if blend(theme.Code, theme.Code, 1) != "" {
		p.codeInline = lipgloss.NewStyle().Background(lipgloss.Color(theme.Code))
	}
	if blend(theme.Bg, theme.Bg, 1) != "" {
		p.glowFrom = theme.Bg
	}
	if blend(theme.Blue, theme.Bg, 1) != "" { // (both colors)
		p.glowTo = theme.Blue
	}
	p.glowTones = map[string]string{}
	for k, c := range map[string]string{"": theme.Fg, "1": theme.Red, "2": theme.Green, "3": theme.Yellow, "4": theme.Blue, "5": theme.Magenta, "6": theme.Cyan} {
		if blend(c, c, 1) != "" { // (a theme from before them: none)
			p.glowTones[k] = c
		}
	}
	return p
}

// blend: f of the color a, the rest of b ("#rrggbb" both), "" if either
// isn't one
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

// apply: on the program's goroutine only (Update), as View reads them
func (p palette) apply() {
	accent, band, bandCap, prompt, cursorRow, cardLine, match, codeBack, codeInline = p.accent, p.band, p.bandCap, p.prompt, p.cursorRow, p.cardLine, p.match, p.codeBack, p.codeInline
	frameLit, muted, soft, past, modeStyles = p.frameLit, p.muted, p.soft, p.past, p.modes
	pill, pillCap = p.pill, p.pillCap
	found, foundHere = p.found, p.foundHere
	glowFrom, glowTo, glowTones = p.glowFrom, p.glowTo, p.glowTones
	fadeBg, fadeTones = p.fadeBg, p.fadeTones
	barTones = p.bar
}

func init() { loadPalette().apply() }

// watchPalette sends p the palette again as the color scheme switches
// (coloriage relinks theme.json; the terminal's 16 colors switch by
// themselves)
func watchPalette(p *tea.Program) {
	watch(map[string]string{themeDir(): "theme"}, time.Hour, nil, func([]string) { p.Send(loadPalette()) })
}
