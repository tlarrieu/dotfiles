package ui

import (
	"deck/theme"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type DiffLine struct {
	Sign  byte
	Num   int
	Text  string
	Mark  bool
	Show  int  // shown from further on (the search's); 0: from its start
	Local bool // not pushed: its rule thick, yellow
}

func DiffBlock(lines []DiffLine, file string, width int, base lipgloss.Style) []string {
	return DiffLines(lines, file, width, base, false, nil)
}

// DiffLines: as DiffBlock. bare (the Code tab's, in its cards): no background
// but the added and removed ones, across. No sign when those backgrounds tell.
// Marked lines get a bar (▎); marks: each line's color.
func DiffLines(lines []DiffLine, file string, width int, base lipgloss.Style, bare bool, marks []lipgloss.Style) []string {
	texts := LineTexts(lines)
	return DiffLinesIn(lines, texts, CodeColored(file, strings.Join(texts, "\n")), width, base, bare, marks)
}

// LineTexts: lines' texts as DiffLines shows them: tabs two spaces, common
// indent left out.
func LineTexts(lines []DiffLine) []string {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.Text
	}
	return Dedent(texts)
}

// Dedent: code's lines, changed in place: tabs two spaces, common indent
// left out.
func Dedent(texts []string) []string {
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
// none), whether some are marked, their signs told.
type lineCols struct {
	num                    int
	marked, signed, margin bool
}

func CodeCols(lines []DiffLine, bare bool) lineCols {
	c := lineCols{}
	// Bare, on the added and removed lines' backgrounds: no sign, they tell
	c.signed = !bare || SGR(Codes.Added) == "" || SGR(Codes.Removed) == ""
	for _, l := range lines {
		if l.Num > 0 {
			c.num = max(c.num, len(strconv.Itoa(l.Num)))
		}
		c.marked = c.marked || l.Mark
		c.margin = c.margin || !bare && SGR(theme.CodeBack) != "" || l.Sign == '+' && SGR(Codes.Added) != "" || l.Sign == '-' && SGR(Codes.Removed) != ""
	}
	return c
}

func (c lineCols) Lead() int {
	at := 2*b2i(c.marked) + b2i(c.margin) + 2*b2i(c.signed)
	if c.num > 0 {
		at += c.num + 3
	}
	return at
}

// DiffLinesIn: DiffLines with its texts and colored given: a split hunk's
// sides, colored as the hunk whole. colored nil: not yet, as is meanwhile.
func DiffLinesIn(lines []DiffLine, texts, colored []string, width int, base lipgloss.Style, bare bool, marks []lipgloss.Style) []string {
	if len(lines) == 0 {
		return nil
	}
	cols := CodeCols(lines, bare)
	numW, marked, signed := cols.num, cols.marked, cols.signed
	room := width // the background's: past the marks
	if marked {
		room = max(width-2, 1)
	}
	backs := make([]lipgloss.Style, len(lines))
	margin := ""
	for i, l := range lines {
		backs[i] = theme.CodeBack
		if bare {
			backs[i] = theme.Plain()
		}
		switch {
		case l.Sign == '+' && SGR(Codes.Added) != "":
			backs[i] = Codes.Added
		case l.Sign == '-' && SGR(Codes.Removed) != "":
			backs[i] = Codes.Removed
		}
		if SGR(backs[i]) != "" {
			margin = " " // as fenced code's, on a background
		}
	}
	var out []string
	for i, l := range lines {
		mark := ""
		if marked {
			mark = "  "
			if l.Mark {
				switch {
				case bare && i < len(marks):
					mark = marks[i].Render("▎") + " "
				case bare:
					mark = theme.Accent.Render("▎") + " "
				default:
					mark = theme.Accent.Render("▌") + " "
				}
			}
		}
		style, sign := base, " "
		switch l.Sign {
		case '+':
			style, sign = theme.Green.Inherit(base), "+"
		case '-':
			style, sign = theme.Red.Inherit(base), "-"
		}
		head := ""
		if signed {
			head = style.Render(sign) + " "
		}
		if numW > 0 {
			num := ""
			if l.Num > 0 {
				num = strconv.Itoa(l.Num)
			}
			sep := " "
			if bare { // an added line's green, a removed one's red: a line still, across the band
				rule := theme.CardLine
				if SGR(backs[i]) != "" && l.Sign != ' ' {
					rule = style
				}
				sep = " " + rule.Inherit(base).Render("│") + " "
				if l.Local {
					sep = " " + theme.Yellow.Inherit(base).Render("┃") + " "
				}
			}
			head = theme.Dim.Inherit(base).Render(fmt.Sprintf("%*s", numW, num)) + sep + head
		}
		head = margin + head
		text, left := "", max(room-Width(head), 1)
		if skip := l.SlidTo(texts[i], left); skip > 0 { // shown from further on
			gone := Width(string([]rune(texts[i])[:skip]))
			if colored != nil {
				text = Cut(ansi.TruncateLeft(colored[i], gone, "…"), left)
			} else {
				text = style.Render(Cut(ansi.TruncateLeft(texts[i], gone, "…"), left))
			}
		} else if colored != nil {
			text = Cut(colored[i], left)
		} else {
			text = style.Render(Cut(texts[i], left))
		}
		out = append(out, mark+onBack(backs[i], head+text, room))
	}
	return out
}

// onBack: s on back's background, width wide, padded. Without one: s as is.
func onBack(back lipgloss.Style, s string, width int) string {
	b := SGR(back)
	if b == "" {
		return s
	}
	pad := strings.Repeat(" ", max(width-Width(s), 0))
	return b + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+b) + pad + "\x1b[0m" // its own styles closed: the background again, after
}

// slideTo: the runes to leave out so that rune at shows a third of the way
// in.
func slideTo(at, room int) int { return max(at-room/3, 0) }

// SlidTo: the runes of text, l's as drawn, left out in room cells. Written to
// since it slid, it may be shorter: from its start again
func (l DiffLine) SlidTo(text string, room int) int {
	if at := l.Show - 1; at >= 0 && at < utf8.RuneCountInString(text) {
		return slideTo(at, room)
	}
	return 0
}
