package diff

import (
	"deck/theme"
	"deck/ui"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Removed lines pair with the added lines in their stead.

const SplitMinWidth = 160

// SplitSep: the rule between the sides, styled at call: theme colors load
// after deck starts.
func SplitSep() string { return " " + theme.CardLine.Render("│") + " " }

const SplitSepW = 3

// splitRow: a row of a split hunk: each side's line index in the hunk, -1
// blank.
type splitRow struct {
	left, right int
	old         int
}

func (r splitRow) at(right bool) int {
	if right {
		return r.right
	}
	return r.left
}

// splitRows: a hunk's lines paired as the split view shows them. old: its
// first line's number in the old file.
func splitRows(lines []ui.DiffLine, old int) []splitRow {
	var rows []splitRow
	for i := 0; i < len(lines); {
		if lines[i].Sign == ' ' {
			rows = append(rows, splitRow{i, i, old})
			old++
			i++
			continue
		}
		var dels, adds []int
		for ; i < len(lines) && lines[i].Sign == '-'; i++ {
			dels = append(dels, i)
		}
		for ; i < len(lines) && lines[i].Sign == '+'; i++ {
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

// splitHunk: a hunk side by side, inner wide. after: notes after each
// line, by index.
func splitHunk(lines []ui.DiffLine, marks []lipgloss.Style, after map[int][]Note, old int, file string, inner int) ([]string, []Placed, []Row) {
	lw := (inner - SplitSepW) / 2
	rw := inner - SplitSepW - lw
	rows := splitRows(lines, old)
	// Colored once as a whole, as the unified view does: a side's lines come
	// from it.
	texts := ui.LineTexts(lines)
	colored := ui.CodeColored(file, strings.Join(texts, "\n"))
	texted := make([][]ui.RowText, len(rows))
	side := func(right bool) []string {
		ls := make([]ui.DiffLine, len(rows))
		ms := make([]lipgloss.Style, len(rows))
		ts := make([]string, len(rows))
		var cs []string
		if colored != nil {
			cs = make([]string, len(rows))
		}
		for k, r := range rows {
			at := r.at(right)
			if at < 0 {
				continue
			}
			ls[k], ms[k], ts[k] = lines[at], marks[at], texts[at]
			if cs != nil && at < len(colored) {
				cs[k] = colored[at]
			}
			if !right && lines[at].Sign == ' ' {
				ls[k].Num = r.old
				ls[k].Mark = false // a kept line's marks: the new code's notes, on its right.
			}
		}
		width := lw
		if right {
			width = rw
		}
		lead, from := ui.CodeCols(ls, true).Lead(), 2
		if right {
			from += lw + SplitSepW
		}
		for k, r := range rows {
			at := r.at(right)
			if at < 0 {
				continue
			}
			t := ui.RowText{Text: ts[k], Col: from + lead, Room: max(width-lead, 1), Line: at, Slides: true, Right: right, Again: !right && r.left == r.right}
			t.Skip = ls[k].SlidTo(t.Text, t.Room)
			texted[k] = append(texted[k], t)
		}
		out := ui.DiffLinesIn(ls, ts, cs, width, theme.Plain(), true, ms)
		for k, r := range rows {
			if r.at(right) < 0 {
				out[k] = ""
			}
		}
		return out
	}
	left, right := side(false), side(true)
	var out []string
	var placed []Placed
	var codes []Row
	for k, r := range rows {
		c := Row{At: len(out), Split: true, texts: texted[k]}
		if r.left >= 0 && lines[r.left].Sign == '-' {
			c.Left = Ref{"LEFT", lines[r.left].Num}
		}
		if r.right >= 0 {
			c.Right = Ref{"RIGHT", lines[r.right].Num}
		}
		codes = append(codes, c)
		out = append(out, ui.Pad(ui.Cut(left[k], lw), lw)+SplitSep()+right[k])
		for _, s := range []struct {
			at    int
			right bool
		}{{r.left, false}, {r.right, true}} {
			if s.at < 0 || r.left == r.right && !s.right {
				continue
			}
			for _, n := range after[s.at] {
				if (n.Side == "LEFT") == s.right {
					continue
				}
				width, p := lw, Placed{At: len(out), Right: rw + SplitSepW}
				if s.right {
					width, p = rw, Placed{At: len(out), Left: lw + SplitSepW}
				}
				placed = append(placed, p)
				for _, l := range n.Draw(width) {
					if s.right {
						out = append(out, ui.Pad("", lw)+SplitSep()+l)
					} else {
						out = append(out, ui.Pad(ui.Cut(l, lw), lw)+SplitSep())
					}
				}
			}
		}
	}
	return out, placed, codes
}
