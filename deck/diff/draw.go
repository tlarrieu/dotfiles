package diff

import (
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/charmbracelet/lipgloss"
)

// viewedSplit: the cells before the rule after a viewed file's mark
const viewedSplit = 4

// Draw: its files as cards, width wide, their hunks a rule apart. Notes whose
// lines it doesn't show are left out.
func (d *Diff) Draw(notes []Note, width int, view View) ([]string, []Placed, Marks) {
	if len(d.Files) == 0 {
		return ui.EmptyCard(glyphs.ChangesLocal, "No changes", width), nil, Marks{}
	}
	var marks Marks
	diffMarksOf := &marks // marks is shadowed in a hunk: its lines' colors
	view.HideNoise = view.HideNoise && view.Noise != nil
	entries, hidden := d.Layout(notes, view)
	for _, e := range hidden {
		marks.Hidden = append(marks.Hidden, e.span(d.Files[e.File].Path, -1, -1))
	}
	var all, placed []Placed // placed: in the card being drawn
	inner := max(width-4, 1)
	byPath := map[string][]Note{}
	for _, n := range notes {
		if n.Path != "" {
			byPath[n.Path] = append(byPath[n.Path], n)
		}
	}
	var out []string
	for _, e := range entries {
		f := d.Files[e.File]
		counts := theme.Green.Render(fmt.Sprintf("+%d", f.Add)) + " " + theme.Red.Render(fmt.Sprintf("−%d", f.Del))
		switch {
		case e.Untested:
			counts = theme.Yellow.Render("untested") + theme.Dim.Render(" · ") + counts
		case !view.Focus || view.Specs == nil || e.Faded:
		case e.Of != "":
			counts = theme.Dim.Render("tests "+filepath.Base(e.Of)+" · ") + counts
		case e.Specs > 0:
			counts = theme.Dim.Render(ui.Plural(e.Specs, "spec")+" · ") + counts
		case !e.Spec:
			counts = theme.Dim.Render("no spec · ") + counts
		}
		if f.Note != "" {
			counts = theme.Dim.Render(f.Note+" · ") + counts
		}
		switch {
		case f.Local > 0:
			counts = theme.Yellow.Render(strconv.Itoa(f.Local)+" local") + theme.Dim.Render(" · ") + counts
		case f.Unpushed:
			counts = theme.Yellow.Render("local") + theme.Dim.Render(" · ") + counts
		}
		if e.Dismissed {
			counts = theme.Yellow.Render("changed since viewed") + theme.Dim.Render(" · ") + counts
		}
		// its path cut from the left, its name kept
		room := max(inner-ui.Width(counts)-3, 1)
		mark := ""
		if e.Viewed {
			mark, room = theme.Green.Render(glyphs.Viewed+" ")+theme.CardLine.Render("│")+" ", max(room-4, 1)
		}
		headed := ui.RowText{Text: f.head(), Col: 2 + 4*ui.B2i(e.Viewed), Room: room, Skip: ui.TailSkip(f.head(), room)}
		name := theme.Bold.Render(ui.CutLeft(f.Path, room))
		if f.From != "" {
			name = ui.CutLeft(theme.Dim.Render(f.From+" → ")+name, room)
		}
		name = mark + name
		card := []string{name + ui.CardCell + counts}
		if view.Marked {
			card[0] = marks.markTexts(card[0], headed)
		}
		if e.Line {
			box := ui.CardBox(card, width)
			if e.Viewed {
				box[0], box[len(box)-1] = ui.Joint(box[0], viewedSplit, "┬"), ui.Joint(box[len(box)-1], viewedSplit, "┴")
			}
			marks.Files = append(marks.Files, e.span(f.Path, len(out), len(out)+len(box)-1))
			out = append(out, box...)
			continue
		}
		// Its head a code row, for line mode; the notes on the whole file
		// under it.
		diffMarksOf.Codes = append(diffMarksOf.Codes, Row{At: len(out) + 1, Hunk: -1, Path: f.Path, File: true})
		for _, n := range byPath[f.Path] {
			if n.OnFile && !n.BarOnly {
				card = append(card, ui.CardRule)
				placed = append(placed, Placed{At: len(card)})
				card = append(card, n.Draw(inner)...)
			}
		}
		on := map[int]bool{} // notes on a hunk already
		for nth, h := range f.Hunks {
			card = append(card, ui.CardRule)
			marks.Hunks = append(marks.Hunks, len(out)+1+len(card))
			if h.In != "" {
				in := theme.Dim.Render(ui.Cut("⋯ "+h.In, inner))
				if view.Marked {
					in = marks.markTexts(in, ui.RowText{Text: h.In, Col: 4, Room: max(inner-2, 1)})
				}
				card = append(card, in)
			}
			lines := slices.Clone(h.Lines)
			if at := view.Slid; at.Path == f.Path && at.Hunk == nth && at.Line < len(lines) {
				lines[at.Line].Show = at.At + 1
			}
			marks := make([]lipgloss.Style, len(lines))
			marked := make([]int, len(lines))
			after := map[int][]Note{}
			for i, n := range byPath[f.Path] {
				if on[i] {
					continue
				}
				if at := n.At(lines); at >= 0 {
					on[i] = true
					if !n.BarOnly {
						after[at] = append(after[at], n)
					}
					for _, k := range n.mark(lines, at) {
						if n.Rank > marked[k] {
							marked[k], marks[k] = n.Rank, n.Bar
						}
					}
				}
			}
			hunk := len(diffMarksOf.Hunks) - 1
			if inner >= SplitMinWidth {
				rows, at, codes := splitHunk(lines, marks, after, h.Old, f.Path, inner)
				for _, p := range at {
					p.At += len(card)
					placed = append(placed, p)
				}
				for _, c := range codes {
					if view.Marked {
						for i := range c.texts {
							c.texts[i].Hunk = nth
						}
						rows[c.At] = diffMarksOf.markTexts(rows[c.At], c.texts...)
					}
					c.texts = nil
					c.At += len(out) + 1 + len(card)
					c.Hunk, c.Path = hunk, f.Path
					diffMarksOf.Codes = append(diffMarksOf.Codes, c)
				}
				card = append(card, rows...)
				continue
			}
			texts, lead := ui.LineTexts(lines), ui.CodeCols(lines, true).Lead()
			for k, row := range ui.DiffLines(lines, f.Path, inner, theme.Plain(), true, marks) {
				if view.Marked {
					t := ui.RowText{Text: texts[k], Col: 2 + lead, Room: max(inner-lead, 1), Hunk: nth, Line: k, Slides: true}
					t.Skip = lines[k].SlidTo(t.Text, t.Room)
					row = diffMarksOf.markTexts(row, t)
				}
				c := Row{At: len(out) + 1 + len(card), Hunk: hunk, Path: f.Path}
				if l := lines[k]; l.Sign == '-' {
					c.Left = Ref{"LEFT", l.Num}
				} else {
					c.Right = Ref{"RIGHT", l.Num}
				}
				diffMarksOf.Codes = append(diffMarksOf.Codes, c)
				card = append(card, row)
				for _, n := range after[k] {
					placed = append(placed, Placed{At: len(card)})
					card = append(card, n.Draw(inner)...)
				}
			}
		}
		for _, p := range placed { // in its box: a border above, one and a space beside
			all = append(all, Placed{At: p.At + len(out) + 1, Left: p.Left + 2, Right: p.Right + 2})
		}
		placed = nil
		box := ui.CardBox(card, width)
		if e.Faded {
			for k, l := range box {
				if box[k] = theme.Fade(l); view.Marked { // marked: its mark kept, not faded
					if id := ui.FoldOf(l); id != "" && ui.FoldOf(box[k]) == "" {
						box[k] = ui.MarkFold(id, box[k])
					}
				}
			}
		}
		marks.Files = append(marks.Files, e.span(f.Path, len(out), len(out)+len(box)-1))
		out = append(out, box...)
	}
	if len(entries) == 0 {
		out = ui.EmptyCard(glyphs.ChangesLocal, "Nothing but noise", width)
	}
	return out, all, marks
}
