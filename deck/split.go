package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// The split view: a diff's tab wide enough (its cards' inside
// splitMinWidth wide at least: full screen on a wide window), each hunk
// side by side, the old code on the left, the new on the right, a rule
// between them, row for row: a line kept on both, those removed by those
// added in their stead (their first with the first, and on), a side with
// fewer blank under its own. A thread under its last line on its side,
// the other blank beside it. Narrower: unified, as ever

// splitMinWidth: how wide a card's inside is, at least, to split
const splitMinWidth = 160

// splitSep: the rule between the sides, dim as the cards' (styled as
// drawn: the theme's colors read after deck starts, see cardLine)
func splitSep() string { return " " + cardLine.Render("│") + " " }

// splitSepW: how wide it is
const splitSepW = 3

// splitRow: a row of a split hunk: its lines on each side (by their
// index in the hunk; -1: blank), the old code's number of a line kept
type splitRow struct {
	left, right int
	old         int
}

// splitRows: a hunk's lines, paired as the split view shows them (old:
// its first line's number in the old code)
func splitRows(lines []diffLine, old int) []splitRow {
	var rows []splitRow
	for i := 0; i < len(lines); {
		if lines[i].sign == ' ' {
			rows = append(rows, splitRow{i, i, old})
			old++
			i++
			continue
		}
		var dels, adds []int
		for ; i < len(lines) && lines[i].sign == '-'; i++ {
			dels = append(dels, i)
		}
		for ; i < len(lines) && lines[i].sign == '+'; i++ {
			adds = append(adds, i)
		}
		old += len(dels)
		for k := range max(len(dels), len(adds)) {
			r := splitRow{-1, -1, 0}
			if k < len(dels) {
				r.left = dels[k]
			}
			if k < len(adds) {
				r.right = adds[k]
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// splitHunk: a hunk's lines side by side, inner wide (see above); marks:
// each line's thread's color (see diffLines), after: the threads after
// each line (by its index). Its stops, its threads' comments' (lines
// from 0; their columns inside inner, see stop)
func splitHunk(lines []diffLine, marks []lipgloss.Style, after map[int][]thread, old int, file string, inner int,
	now, seen time.Time, group *int) ([]string, []stop, []codeRow) {
	lw := (inner - splitSepW) / 2
	rw := inner - splitSepW - lw
	rows := splitRows(lines, old)
	// Colored as the hunk whole, its sides' lines from it: as the unified
	// view colors it (one block, the same: colored once, for either)
	texts := lineTexts(lines)
	colored := codeColored(file, strings.Join(texts, "\n"))
	texted := make([][]rowText, len(rows)) // (as searched: see searchdiff.go)
	side := func(right bool) []string {    // (a side's lines, a row each, blank: none there)
		ls := make([]diffLine, len(rows))
		ms := make([]lipgloss.Style, len(rows))
		ts := make([]string, len(rows))
		var cs []string
		if colored != nil {
			cs = make([]string, len(rows))
		}
		for k, r := range rows {
			at := r.left
			if right {
				at = r.right
			}
			if at < 0 {
				continue
			}
			ls[k], ms[k], ts[k] = lines[at], marks[at], texts[at]
			if cs != nil && at < len(colored) {
				cs[k] = colored[at]
			}
			if !right && lines[at].sign == ' ' {
				ls[k].num = r.old
				ls[k].mark = false // (a kept line's marks the new code's threads': on its right alone, see onSide)
			}
		}
		width := lw
		if right {
			width = rw
		}
		lead, from := codeCols(ls, true).lead(), 2
		if right {
			from += lw + splitSepW
		}
		for k, r := range rows {
			at := r.left
			if right {
				at = r.right
			}
			if at < 0 {
				continue
			}
			t := rowText{text: ts[k], col: from + lead, room: max(width-lead, 1), line: at, slides: true, right: right, again: !right && r.left == r.right}
			if ls[k].show > 0 {
				t.skip = slideTo(ls[k].show-1, t.room)
			}
			texted[k] = append(texted[k], t)
		}
		out := diffLinesIn(ls, ts, cs, width, plain(), true, ms)
		for k, r := range rows { // (blank: nothing drawn, its number's rule neither)
			if r.left < 0 && !right || r.right < 0 && right {
				out[k] = ""
			}
		}
		return out
	}
	left, right := side(false), side(true)
	var out []string
	var stops []stop
	var codes []codeRow
	for k, r := range rows {
		c := codeRow{at: len(out), split: true, texts: texted[k]}
		if r.left >= 0 && lines[r.left].sign == '-' {
			c.left = lineRef{"LEFT", lines[r.left].num}
		}
		if r.right >= 0 {
			c.right = lineRef{"RIGHT", lines[r.right].num}
		}
		codes = append(codes, c)
		out = append(out, pad(cut(left[k], lw), lw)+splitSep()+right[k])
		for _, s := range []struct {
			at    int
			right bool
		}{{r.left, false}, {r.right, true}} {
			if s.at < 0 || r.left == r.right && !s.right { // (a line kept: its threads the new code's, on the right)
				continue
			}
			for _, t := range after[s.at] {
				if (t.Side == "LEFT") == s.right {
					continue
				}
				width := lw
				if s.right {
					width = rw
				}
				inline, at := threadInlineStops(t, width, now, seen)
				for i := range at {
					if s.right {
						at[i].left += lw + splitSepW
					} else {
						at[i].right += rw + splitSepW
					}
				}
				stops = append(stops, grouped(shifted(at, len(out)), group)...)
				for _, l := range inline {
					if s.right {
						out = append(out, pad("", lw)+splitSep()+l)
					} else {
						out = append(out, pad(cut(l, lw), lw)+splitSep())
					}
				}
			}
		}
	}
	return out, stops, codes
}
