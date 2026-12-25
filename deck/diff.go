package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A diff's lines, as deck shows them (the code a thread is on, a
// suggestion): added and removed ones on neovim's backgrounds for them
// (see codes.added; code's until it answers), the others on code's (see
// codeBack), across the width, a margin in it; each its number (those
// told), its sign, its text colored as the file's language (see
// codeColored), as is meanwhile (added ones green, removed ones red); the
// lines commented marked (▌) before them. Their common indent left out,
// each cut to the width

// diffLine: a diff's line: its sign ('+', '-', ' '), its number (0: none),
// its text, commented (marked)
type diffLine struct {
	sign byte
	num  int
	text string
	mark bool
	show int // shown from further on, for its rune show-1 (the search's, see slid; 0: from its start)
}

func diffBlock(lines []diffLine, file string, width int, base lipgloss.Style) []string {
	return diffLines(lines, file, width, base, false, nil)
}

// diffLines: as diffBlock; bare (the Code tab's, in its cards): the lines
// kept on no background (the added and removed ones on theirs, across), a
// rule between their numbers and their code (on a background, as its
// line: green added, red removed), no sign before them when their
// backgrounds tell what's added and removed, those marked by a bar (▎) as
// its threads' (marks: each line's color, its thread's, see threadBar)
func diffLines(lines []diffLine, file string, width int, base lipgloss.Style, bare bool, marks []lipgloss.Style) []string {
	texts := lineTexts(lines)
	return diffLinesIn(lines, texts, codeColored(file, strings.Join(texts, "\n")), width, base, bare, marks)
}

// lineTexts: lines' texts as diffLines shows them: tabs two spaces, no
// trailing space, their common indent left out
func lineTexts(lines []diffLine) []string {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	return dedent(texts)
}

// dedent: code's lines (changed in place), tabs two spaces, their common
// indent left out
func dedent(texts []string) []string {
	indent := -1
	for i, t := range texts {
		t = strings.TrimRight(strings.ReplaceAll(t, "\t", "  "), " \r\n")
		texts[i] = t
		if t != "" {
			if n := len(t) - len(strings.TrimLeft(t, " ")); indent < 0 || n < indent {
				indent = n
			}
		}
	}
	for i, t := range texts {
		texts[i] = t[min(max(indent, 0), len(t)):]
	}
	return texts
}

// lineCols: what's before a diff's lines' text: their numbers' width (0:
// none), whether some are marked, their signs told, a margin before them
type lineCols struct {
	num                    int
	marked, signed, margin bool
}

func codeCols(lines []diffLine, bare bool) lineCols {
	c := lineCols{}
	// Bare, on the added and removed lines' backgrounds: no sign, they tell
	c.signed = !bare || sgrOf(codes.added) == "" || sgrOf(codes.removed) == ""
	for _, l := range lines {
		if l.num > 0 {
			c.num = max(c.num, len(itoa(l.num)))
		}
		c.marked = c.marked || l.mark
		c.margin = c.margin || !bare && sgrOf(codeBack) != "" || l.sign == '+' && sgrOf(codes.added) != "" || l.sign == '-' && sgrOf(codes.removed) != ""
	}
	return c
}

// lead: the column their text starts at, bare
func (c lineCols) lead() int {
	at := 2*b2i(c.marked) + b2i(c.margin) + 2*b2i(c.signed)
	if c.num > 0 {
		at += c.num + 3
	}
	return at
}

// diffLinesIn: diffLines, its texts given (see lineTexts), colored
// (nil: not yet, as is meanwhile): a split hunk's sides, colored as the
// hunk whole (see splitHunk)
func diffLinesIn(lines []diffLine, texts, colored []string, width int, base lipgloss.Style, bare bool, marks []lipgloss.Style) []string {
	if len(lines) == 0 {
		return nil
	}
	cols := codeCols(lines, bare)
	numW, marked, signed := cols.num, cols.marked, cols.signed
	room := width // (the background's: past the marks)
	if marked {
		room = max(width-2, 1)
	}
	backs := make([]lipgloss.Style, len(lines))
	margin := ""
	for i, l := range lines {
		backs[i] = codeBack
		if bare {
			backs[i] = plain()
		}
		switch {
		case l.sign == '+' && sgrOf(codes.added) != "":
			backs[i] = codes.added
		case l.sign == '-' && sgrOf(codes.removed) != "":
			backs[i] = codes.removed
		}
		if sgrOf(backs[i]) != "" {
			margin = " " // (as fenced code's, on a background)
		}
	}
	var out []string
	for i, l := range lines {
		mark := ""
		if marked {
			mark = "  "
			if l.mark {
				switch {
				case bare && i < len(marks):
					mark = marks[i].Render("▎") + " "
				case bare:
					mark = accent.Render("▎") + " "
				default:
					mark = accent.Render("▌") + " "
				}
			}
		}
		style, sign := base, " "
		switch l.sign {
		case '+':
			style, sign = green.Inherit(base), "+"
		case '-':
			style, sign = red.Inherit(base), "-"
		}
		head := ""
		if signed {
			head = style.Render(sign) + " "
		}
		if numW > 0 {
			num := ""
			if l.num > 0 {
				num = itoa(l.num)
			}
			sep := " "
			if bare { // (an added line's green, a removed one's red: a line still, across the band)
				rule := cardLine
				if sgrOf(backs[i]) != "" && l.sign != ' ' {
					rule = style
				}
				sep = " " + rule.Inherit(base).Render("│") + " "
			}
			head = dim.Inherit(base).Render(fmt.Sprintf("%*s", numW, num)) + sep + head
		}
		head = margin + head
		text, left := "", max(room-w(head), 1)
		if skip := slideTo(l.show-1, left); l.show > 0 && skip > 0 { // (from further on: see slid)
			gone := w(string([]rune(texts[i])[:min(skip, len([]rune(texts[i])))]))
			if colored != nil {
				text = cut(ansi.TruncateLeft(colored[i], gone, "…"), left)
			} else {
				text = style.Render(cut(ansi.TruncateLeft(texts[i], gone, "…"), left))
			}
		} else if colored != nil {
			text = cut(colored[i], left)
		} else {
			text = style.Render(cut(texts[i], left))
		}
		out = append(out, mark+onBack(backs[i], head+text, room))
	}
	return out
}

// onBack: s on back's background, width wide (padded); as is without one
func onBack(back lipgloss.Style, s string, width int) string {
	b := sgrOf(back)
	if b == "" {
		return s
	}
	pad := strings.Repeat(" ", max(width-w(s), 0))
	return b + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+b) + pad + "\x1b[0m" // (its own styles closed: the background again, after)
}
