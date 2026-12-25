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

// The terminal's own cursor shows where one types. Bubble Tea v1 keeps it
// hidden, with no say on where it goes: inputs mark their spot (cursorMark),
// placeCursor takes the mark out of the frame, cursorOutput puts the cursor
// there after each frame.

// cursorMark: zero cells wide: an APC escape nothing reads
const cursorMark = "\x1b_deck-cursor\x1b\\"

func markCursor(s string) string { return cursorMark + s }

// cursorAt: the last frame's cursor, row and column; nil: none shown
var cursorAt atomic.Pointer[[2]int]

// placeCursor: the frame without its mark. Bubble Tea writes no frame the
// same as the last one: a cursor alone moving (ctrl+a, ←) stays put till
// something else is drawn.
func placeCursor(frame string) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		j := strings.Index(l, cursorMark)
		if j < 0 {
			continue
		}
		// An input's block is the cell in reverse video; the mark's cell
		// drops that, other attributes kept
		before := unreverse(l[:j])
		col := ansi.StringWidth(before)
		lines[i] = fmt.Sprintf("\x1b[%dG\x1b[G", col+1) + before + l[j+len(cursorMark):]
		cursorAt.Store(&[2]int{i, col})
		return strings.Join(lines, "\n")
	}
	cursorAt.Store(nil)
	return frame
}

// unreverse: s without the reverse video its last SGR turns on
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
// none. Kitty's commands pending before the frame; on leaving, the images
// freed
type cursorOutput struct {
	*os.File
	mu    sync.Mutex // Bubble Tea writes from its renderer's goroutine, its loop's, lend's
	shown bool
	lent  atomic.Bool // the terminal another's: nothing written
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

const leaves = "\x1b[?1049l"

// WriteString: Bubble Tea's sequences alone (a title, a mode), none while
// the terminal's lent
func (o *cursorOutput) WriteString(s string) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.lent.Load() {
		return len(s), nil
	}
	if strings.Contains(s, leaves) {
		flushGraphics(o.File, true)
	}
	return o.File.WriteString(s)
}

// cutCols: line's columns from to to, as ansi.Cut. Its cursor's mark is kept
// in the piece the cursor is in alone; ansi.Cut keeps the escapes wherever
// they are
func cutCols(line string, from, to int) string {
	out := ansi.Cut(line, from, to)
	j := strings.Index(line, cursorMark)
	if j < 0 {
		return out
	}
	if col := ansi.StringWidth(line[:j]); col < from || col >= to && to < ansi.StringWidth(line) {
		out = strings.ReplaceAll(out, cursorMark, "")
	}
	return out
}
