package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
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

// placeCursor: the frame without its mark, the cursor kept where it was.
// Its line told apart by its column (moved to, then back: nothing drawn):
// Bubble Tea writes no frame the same as the last one, the cursor alone
// moved (ctrl+a, ←) staying put till something else was drawn
func placeCursor(frame string) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		j := strings.Index(l, cursorMark)
		if j < 0 {
			continue
		}
		// An input's block is the cell in reverse video: not anymore (its
		// other attributes kept: faint, on a placeholder)
		before := unreverse(l[:j])
		col := ansi.StringWidth(before)
		lines[i] = fmt.Sprintf("\x1b[%dG\x1b[G", col+1) + before + l[j+len(cursorMark):]
		cursorAt.Store(&[2]int{i, col})
		return strings.Join(lines, "\n")
	}
	cursorAt.Store(nil)
	return frame
}

// unreverse: s without the reverse video its last SGR sequence turns on
// (\x1b[7m gone, \x1b[7;2m as \x1b[2m)
func unreverse(s string) string {
	start := strings.LastIndex(s, "\x1b[")
	if start < 0 || !strings.HasSuffix(s, "m") || strings.Trim(s[start+2:len(s)-1], "0123456789;") != "" {
		return s // not one right before the mark
	}
	var kept []string
	for _, p := range strings.Split(s[start+2:len(s)-1], ";") {
		if p != "7" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return s[:start]
	}
	return s[:start] + "\x1b[" + strings.Join(kept, ";") + "m"
}

// cursorOutput: the terminal, the cursor shown where the frame has it after
// each write (Bubble Tea writes a frame at once), hidden again once there's
// none; left alone on leaving the alternate screen (deck quitting). Kitty's
// commands pending (see sendPic) before the frame; on leaving, the
// images freed
type cursorOutput struct {
	*os.File
	mu    sync.Mutex // (Bubble Tea writes from its renderer's goroutine, its loop's, lend's)
	shown bool
	lent  atomic.Bool // the terminal another's (see lend): nothing written
}

func (o *cursorOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.lent.Load() {
		return len(p), nil
	}
	leaving := bytes.Contains(p, []byte(leaves))
	flushGraphics(o.File, leaving)
	n, err := o.File.Write(p)
	if err != nil || leaving {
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

// leaves: what leaves the alternate screen
const leaves = "\x1b[?1049l"

// WriteString: Bubble Tea's sequences alone (a title, a mode: no frame), as
// the file's own, but none while the terminal's lent
func (o *cursorOutput) WriteString(s string) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.lent.Load() {
		return len(s), nil
	}
	if strings.Contains(s, leaves) { // (Bubble Tea's way out)
		flushGraphics(o.File, true)
	}
	return o.File.WriteString(s)
}

// cutCols: line's columns from to to, as ansi.Cut, its cursor's mark kept
// in the piece the cursor is in alone (ansi.Cut keeps every escape
// sequence, wherever: the mark copied in each piece, the cursor put on
// the first's spot)
func cutCols(line string, from, to int) string {
	out := ansi.Cut(line, from, to)
	j := strings.Index(line, cursorMark)
	if j < 0 {
		return out
	}
	if col := ansi.StringWidth(line[:j]); col < from || col >= to && to < ansi.StringWidth(line) { // (at its end: the last piece's)
		out = strings.ReplaceAll(out, cursorMark, "")
	}
	return out
}
