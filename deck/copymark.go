package main

import (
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

const copyMark, copyMarkEnd = "\x1b_deck-copy:", "\x1b\\"

const (
	copyStart = 't' // its text's start; payload: what stands for the lead before it ("- ")
	copyMore  = '+' // the rest of the line above's; payload: what the wrapping took between them
	copyCode  = 'c' // code's; payload: the line whole, when cut
	copyHead  = 'C' // as copyCode, its block's first line
	copyCut   = 'l' // a line cut, out of code's blocks; payload: as copyCode
	copyRow   = 'r' // a table's row; payload: as copyCode, its columns not aligned
	copyEnd   = 'x' // deck's own from there on
)

func markCopy(kind byte, payload string) string {
	return copyMark + string(kind) + base64.StdEncoding.EncodeToString([]byte(payload)) + copyMarkEnd
}

// uncopied: lines without those marks
func uncopied(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		for {
			before, rest, ok := strings.Cut(l, copyMark)
			if !ok {
				break
			}
			_, after, _ := strings.Cut(rest, copyMarkEnd)
			l = before + after
		}
		out[i] = l
	}
	return out
}

// copied: a card's line, for a copy: kind 0, no mark; its text's columns, from
// at to end; shown: all it shows
type copied struct {
	kind    byte
	payload string
	at, end int
	own     int // where what's before its text and not deck's starts: a tool's name
	shown   string
}

// drawnLead: deck's own before a text unmarked: a tool's bullet, its result's
// bend, a quote's bar
var drawnLead = regexp.MustCompile("^(?:[" + gBullet + gBulletTie + "] |" + gLinkLast + " |" + gLinkTee + " |" + toolBar + "|(?:▎ ?)+)")

func copiedOf(line string) copied {
	c := copied{at: -1, end: -1}
	for i := 0; ; {
		j := strings.Index(line[i:], copyMark)
		if j < 0 {
			break
		}
		col := w(line[:i+j])
		i += j + len(copyMark)
		n := strings.Index(line[i:], copyMarkEnd)
		if n < 1 {
			break
		}
		switch kind := line[i]; {
		case kind == copyEnd:
			c.end = col
		case c.kind == 0:
			payload, _ := base64.StdEncoding.DecodeString(line[i+1 : i+n])
			c.kind, c.payload, c.at = kind, string(payload), col
		}
		i += n + len(copyMarkEnd)
	}
	c.shown = ansi.Strip(line)
	body := ""
	if w(c.shown) > 4 {
		body = ansi.Cut(c.shown, 2, w(c.shown)-1) // out of its card's edges
	}
	lead := 2 + w(drawnLead.FindString(body))
	if c.at < 0 {
		c.at = lead
	}
	if c.own = c.at; c.kind == copyCut && lead < c.at && strings.TrimSpace(ansi.Cut(c.shown, lead, c.at)) != "" {
		c.own = lead
	}
	if strings.HasPrefix(c.shown, "├") || strings.Contains(line, "\x1b_deck-pic;") {
		c.end = c.at
	}
	if last := 2 + w(strings.TrimRight(body, " ")); c.end < 0 || c.end > last {
		c.end = last
	}
	c.end = max(c.end, c.at)
	return c
}

// text: what it shows from column a to b (excluded), as copied: whole past
// where it was cut
func (c copied) text(a, b int) string {
	from, to := max(a, c.at), min(b, c.end)
	if a < c.at && c.own < c.at {
		return ansi.Cut(c.shown, max(a, c.own), min(b, c.at)) + c.text(c.at, b)
	}
	if to <= from {
		return ""
	}
	if c.payload != "" && to == c.end {
		switch c.kind {
		case copyCode, copyHead, copyCut:
			return strings.TrimRight(ansi.Cut(c.payload, from-c.at, w(c.payload)), " ")
		case copyRow:
			if from == c.at {
				return c.payload
			}
		}
	}
	said := strings.TrimRight(ansi.Cut(c.shown, from, to), " ")
	if from == c.at && strings.Trim(said, "─") == "" {
		said = "---"
	}
	if c.kind == copyStart && a < c.at {
		said = c.payload + said
	}
	return said
}

func (c copied) code() bool { return c.kind == copyCode || c.kind == copyHead }

// cutCopied: a line cut to width, copied whole
func cutCopied(l string, width int, style lipgloss.Style) string {
	whole := ""
	if w(l) > width {
		whole = l
	}
	return markCopy(copyCut, whole) + style.Render(cut(l, width))
}

// wrapCopied: as wrap, each line marked
func wrapCopied(s string, width int, style lipgloss.Style) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\t", "    "), "\n") {
		parts := wrap(l, width, style)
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
			mark := markCopy(copyStart, "")
			if i > 0 {
				mark = markCopy(copyMore, gap)
			}
			out = append(out, mark+part)
		}
	}
	return out
}
