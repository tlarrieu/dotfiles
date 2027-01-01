package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type BarSeg struct {
	N     int
	Style lipgloss.Style
}

// StretchBar: each segment a cell at least; a gap between them, unless
// too narrow.
func StretchBar(segs []BarSeg, width int) string {
	total := 0
	for _, s := range segs {
		total += s.N
	}
	if total == 0 || width <= 0 {
		return ""
	}
	gaps := len(segs) - 1
	if width-gaps < len(segs) {
		gaps = 0
	}
	room := width - gaps
	cells := make([]int, len(segs))
	rems := make([]int, len(segs))
	used := 0
	for i, s := range segs {
		cells[i], rems[i] = s.N*room/total, s.N*room%total
		used += cells[i]
	}
	for used < room {
		best := 0
		for i := range rems {
			if rems[i] > rems[best] {
				best = i
			}
		}
		cells[best]++
		rems[best] = -1
		used++
	}
	for i := range cells {
		for cells[i] == 0 && room >= len(segs) {
			longest := 0
			for j := range cells {
				if cells[j] > cells[longest] {
					longest = j
				}
			}
			cells[longest]--
			cells[i]++
		}
	}
	var b strings.Builder
	for i, s := range segs {
		if i > 0 && gaps > 0 {
			b.WriteString(" ")
		}
		b.WriteString(s.Style.Render(strings.Repeat("━", max(cells[i], 0))))
	}
	return b.String()
}
