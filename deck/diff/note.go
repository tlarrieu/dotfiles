package diff

import (
	"deck/ui"

	"github.com/charmbracelet/lipgloss"
)

// Note: something said on a file's lines (Start to Line, of Side's code:
// LEFT the old one), a comment thread, say
type Note struct {
	Path, Side  string
	Start, Line int
	Outdated    bool // its lines gone: on none
	OnFile      bool // on the whole file: under its head
	BarOnly     bool // its lines' bar alone, not drawn
	Bar         lipgloss.Style
	Rank        int // whose bar a line with several has: the highest's
	// Draw: its card, width wide; called once per Placed, in their order
	Draw func(width int) []string
}

// Placed: where a note was drawn: its first line, the cells left and right
// of it
type Placed struct{ At, Left, Right int }

// At: the index in lines where n ends; "-1": not there, or outdated.
// On the new code, an added or kept line; on the old (LEFT), a removed one.
func (n Note) At(lines []ui.DiffLine) int {
	if n.Outdated || n.Line <= 0 {
		return -1
	}
	for i, l := range lines {
		if l.Num == n.Line && n.onSide(l) {
			return i
		}
	}
	return -1
}

func (n Note) onSide(l ui.DiffLine) bool {
	if n.Side == "LEFT" {
		return l.Sign == '-'
	}
	return l.Sign != '-'
}

// mark: indexes of the lines n is on, from its start to at (its last).
// The other side's code, between them, is passed over.
func (n Note) mark(lines []ui.DiffLine, at int) []int {
	start := n.Start
	if start <= 0 || start > n.Line {
		start = n.Line
	}
	var on []int
	for k := at; k >= 0; k-- {
		if !n.onSide(lines[k]) {
			continue
		}
		if lines[k].Num < start {
			break
		}
		lines[k].Mark = true
		on = append(on, k)
	}
	return on
}
