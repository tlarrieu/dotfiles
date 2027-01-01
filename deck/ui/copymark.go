package ui

import (
	"deck/glyphs"
	"encoding/base64"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A drawn line has lost what a copy needs: where it was wrapped, what was cut
// off it, which of it is deck's drawing. A mark where its text starts tells:
// zero cells wide (an APC nothing reads), taken out before it's shown.
// Its payload in base64: some UTF-8 would end it

const CopyMark, CopyMarkEnd = "\x1b_deck-copy:", "\x1b\\"

const (
	CopyStart = 't' // its text's start; payload: what stands for the lead before it ("- ")
	CopyMore  = '+' // the rest of the line above's; payload: what the wrapping took between them
	CopyCode  = 'c' // code's; payload: the line whole, when cut
	copyHead  = 'C' // as CopyCode, its block's first line
	copyCut   = 'l' // a line cut, out of code's blocks; payload: as CopyCode
	copyRow   = 'r' // a table's row; payload: as CopyCode, its columns not aligned
	CopyEnd   = 'x' // deck's own from there on
)

func MarkCopy(kind byte, payload string) string {
	return CopyMark + string(kind) + base64.StdEncoding.EncodeToString([]byte(payload)) + CopyMarkEnd
}

// Uncopied: lines without those marks
func Uncopied(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		for {
			before, rest, ok := strings.Cut(l, CopyMark)
			if !ok {
				break
			}
			_, after, _ := strings.Cut(rest, CopyMarkEnd)
			l = before + after
		}
		out[i] = l
	}
	return out
}

// Copied: a card's line, for a copy: kind 0, no mark; its text's columns, from
// at to end; shown: all it shows
type copied struct {
	Kind    byte
	Payload string
	At, End int
	Own     int // where what's before its text and not deck's starts: a tool's name
	Shown   string
}

// drawnLead: deck's own before a text unmarked: a tool's bullet, its result's
// bend, a quote's bar
var drawnLead = regexp.MustCompile("^(?:[" + glyphs.Bullet + glyphs.BulletTie + "] |" + glyphs.LinkLast + " |" + glyphs.LinkTee + " |" + ToolBar + "|(?:▎ ?)+)")

func CopiedOf(line string) copied {
	c := copied{At: -1, End: -1}
	for i := 0; ; {
		j := strings.Index(line[i:], CopyMark)
		if j < 0 {
			break
		}
		col := Width(line[:i+j])
		i += j + len(CopyMark)
		n := strings.Index(line[i:], CopyMarkEnd)
		if n < 1 {
			break
		}
		switch kind := line[i]; {
		case kind == CopyEnd:
			c.End = col
		case c.Kind == 0:
			payload, _ := base64.StdEncoding.DecodeString(line[i+1 : i+n])
			c.Kind, c.Payload, c.At = kind, string(payload), col
		}
		i += n + len(CopyMarkEnd)
	}
	c.Shown = ansi.Strip(line)
	body := ""
	if Width(c.Shown) > 4 {
		body = ansi.Cut(c.Shown, 2, Width(c.Shown)-1) // out of its card's edges
	}
	lead := 2 + Width(drawnLead.FindString(body))
	if c.At < 0 {
		c.At = lead
	}
	if c.Own = c.At; c.Kind == copyCut && lead < c.At && strings.TrimSpace(ansi.Cut(c.Shown, lead, c.At)) != "" {
		c.Own = lead
	}
	if strings.HasPrefix(c.Shown, "├") || strings.Contains(line, "\x1b_deck-pic;") {
		c.End = c.At
	}
	if last := 2 + Width(strings.TrimRight(body, " ")); c.End < 0 || c.End > last {
		c.End = last
	}
	c.End = max(c.End, c.At)
	return c
}

// Text: what it shows from column a to b (excluded), as copied: whole past
// where it was cut
func (c copied) Text(a, b int) string {
	from, to := max(a, c.At), min(b, c.End)
	if a < c.At && c.Own < c.At {
		return ansi.Cut(c.Shown, max(a, c.Own), min(b, c.At)) + c.Text(c.At, b)
	}
	if to <= from {
		return ""
	}
	if c.Payload != "" && to == c.End {
		switch c.Kind {
		case CopyCode, copyHead, copyCut:
			return strings.TrimRight(ansi.Cut(c.Payload, from-c.At, Width(c.Payload)), " ")
		case copyRow:
			if from == c.At {
				return c.Payload
			}
		}
	}
	said := strings.TrimRight(ansi.Cut(c.Shown, from, to), " ")
	if from == c.At && strings.Trim(said, "─") == "" {
		said = "---"
	}
	if c.Kind == CopyStart && a < c.At {
		said = c.Payload + said
	}
	return said
}

func (c copied) Code() bool { return c.Kind == CopyCode || c.Kind == copyHead }

// CutCopied: a line cut to width, copied whole
func CutCopied(l string, width int, style lipgloss.Style) string {
	whole := ""
	if Width(l) > width {
		whole = l
	}
	return MarkCopy(copyCut, whole) + style.Render(Cut(l, width))
}

// WrapCopied: as wrap, each line marked
func WrapCopied(s string, width int, style lipgloss.Style) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\t", "    "), "\n") {
		parts := Wrap(l, width, style)
		at := 0
		for i, part := range parts {
			said := strings.TrimSpace(ansi.Strip(part))
			gap := " "
			if j := strings.Index(l[at:], said); j >= 0 {
				if between := l[at : at+j]; strings.TrimSpace(between) == "" {
					gap = between
				}
				at += j + len(said)
			}
			mark := MarkCopy(CopyStart, "")
			if i > 0 {
				mark = MarkCopy(CopyMore, gap)
			}
			out = append(out, mark+part)
		}
	}
	return out
}

// ToolBar: down a call's lines, from its bullet to its result, and on to the next one's
const ToolBar = "│  "
