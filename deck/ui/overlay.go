package ui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func Overlay(frame string, box []string, left, top int) string {
	lines := strings.Split(frame, "\n")
	wide := 0
	for _, b := range box {
		wide = max(wide, ansi.StringWidth(b))
	}
	for i := range box {
		at := top + i
		if at >= len(lines)-1 {
			break
		}
		l := Unlinked(lines[at])
		before := ansi.Truncate(l, left, "")
		before += strings.Repeat(" ", max(left-ansi.StringWidth(before), 0))
		lines[at] = before + "\x1b[0m" + box[i] + "\x1b[0m" + ansi.TruncateLeft(l, left+wide, "")
	}
	return strings.Join(lines, "\n")
}

// OverPop: pop over content's last lines; short content gets blank lines
// over it.
func OverPop(content, pop []string, room int) []string {
	if len(pop) == 0 {
		return content
	}
	out := append([]string{}, content...)
	for len(out) < min(len(pop), room) {
		out = append(out, "")
	}
	at := max(len(out)-len(pop), 0)
	copy(out[at:], pop[max(len(pop)-(len(out)-at), 0):])
	return out
}

// Unlinked: l with its hyperlinks (OSC 8) and images (kitty's placeholders)
// gone: under a peek, nothing to click there. Its styles kept: the list's rows
// are on the same lines
func Unlinked(l string) string {
	return picCell.ReplaceAllString(oscSeq.ReplaceAllString(l, ""), " ")
}

// placeholder: the character kitty draws an image's cells over
const placeholder = '\U0010EEEE'

var (
	oscSeq = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	// an image's cell, its row and column as combining marks
	picCell = regexp.MustCompile(string(placeholder) + `\p{Mn}*`)
)
