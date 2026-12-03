package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
)

// The terminal's own cursor where one types (kitty's, as configured: a
// steady beam), rather than the inputs' drawn block. Bubble Tea v1 keeps
// it hidden, with no say on where it goes: the inputs mark their cursor's
// spot (cursorMark), View finds it in the frame and takes the mark out
// (placeCursor), and the output puts the cursor there after each frame
// (cursorOutput)

// cursorMark: zero cells wide, as an escape sequence (an APC nothing reads)
const cursorMark = "\x1b_deck-cursor\x1b\\"

// markCursor: as a style's transform, the mark before what the cursor is on
func markCursor(s string) string { return cursorMark + s }

// cursorAt: the last frame's cursor, row and column (nil: none shown)
var cursorAt atomic.Pointer[[2]int]

// placeCursor: the frame without its mark, the cursor kept where it was
func placeCursor(frame string) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		j := strings.Index(l, cursorMark)
		if j < 0 {
			continue
		}
		// An input's block is the cell in reverse video: not anymore
		before := strings.TrimSuffix(l[:j], "\x1b[7m")
		lines[i] = before + l[j+len(cursorMark):]
		cursorAt.Store(&[2]int{i, ansi.StringWidth(before)})
		return strings.Join(lines, "\n")
	}
	cursorAt.Store(nil)
	return frame
}

// cursorOutput: the terminal, the cursor shown where the frame has it after
// each write (Bubble Tea writes a frame at once), hidden again once there's
// none; left alone on leaving the alternate screen (deck quitting)
type cursorOutput struct {
	*os.File
	shown bool
}

func (o *cursorOutput) Write(p []byte) (int, error) {
	n, err := o.File.Write(p)
	if err != nil || bytes.Contains(p, []byte("\x1b[?1049l")) {
		return n, err
	}
	switch at := cursorAt.Load(); {
	case at != nil:
		_, _ = fmt.Fprintf(o.File, "\x1b[%d;%dH%s", at[0]+1, at[1]+1, ansi.ShowCursor)
		o.shown = true
	case o.shown:
		_, _ = o.File.WriteString(ansi.HideCursor)
		o.shown = false
	}
	return n, err
}
