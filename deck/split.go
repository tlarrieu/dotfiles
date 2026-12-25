package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// The split view: a hunk's old code left, new right, row for row, on a wide
// window; narrower, unified as ever. Removed lines pair with the added lines
// in their stead.

const splitMinWidth = 160

// splitSep: the rule between the sides, styled at call: theme colors load
// after deck starts.
func splitSep() string { return " " + cardLine.Render("│") + " " }

const splitSepW = 3

// splitRow: a row of a split hunk: each side's line index in the hunk, -1
// blank.
type splitRow struct {
	left, right int
	old         int
}

// splitRows: a hunk's lines paired as the split view shows them. old: its
// first line's number in the old file.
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

// splitHunk: a hunk side by side, inner wide. after: threads after each
// line, by index.
func splitHunk(lines []diffLine, marks []lipgloss.Style, after map[int][]thread, old int, file string, inner int,
	now, seen time.Time, group *int) ([]string, []stop, []codeRow) {
	lw := (inner - splitSepW) / 2
	rw := inner - splitSepW - lw
	rows := splitRows(lines, old)
	// Colored once as a whole, as the unified view does: a side's lines come
	// from it.
	texts := lineTexts(lines)
	colored := codeColored(file, strings.Join(texts, "\n"))
	texted := make([][]rowText, len(rows))
	side := func(right bool) []string {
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
				ls[k].mark = false // a kept line's marks: the new code's threads, on its right.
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
		for k, r := range rows {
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
			if s.at < 0 || r.left == r.right && !s.right {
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
