package diff

import (
	"deck/ui"
	"strconv"
)

// Marks: where a diff's tab has its hunks (their first lines), and its
// files' cards.
type Marks struct {
	Hunks  []int
	Files  []Span
	Hidden []Span
	Codes  []Row
	Texts  [][]ui.RowText
}

type Span struct {
	Path         string
	Top, Bottom  int
	Viewed, Spec bool
	Faded        bool
	Line         bool
	Untested     bool
	Of           string
}

// Row: a file's head has no lines, no ref, hunk -1.
type Row struct {
	At, Hunk    int
	Path        string
	Split, File bool
	Left, Right Ref
	texts       []ui.RowText
}

// Ref: a line as GitHub has it: side LEFT (old code) or RIGHT (new, kept
// or added).
type Ref struct {
	Side string
	Num  int
}

// Shifted: m, its lines moved by n (n < 0: up)
func (m Marks) Shifted(n int) Marks {
	out := Marks{Hunks: make([]int, len(m.Hunks)), Files: make([]Span, len(m.Files)), Hidden: m.Hidden, Texts: m.Texts,
		Codes: make([]Row, len(m.Codes))}
	for i, c := range m.Codes {
		c.At += n
		out.Codes[i] = c
	}
	for i, h := range m.Hunks {
		out.Hunks[i] = h + n
	}
	for i, f := range m.Files {
		f.Top, f.Bottom = f.Top+n, f.Bottom+n
		out.Files[i] = f
	}
	return out
}

func (m *Marks) markTexts(row string, texts ...ui.RowText) string {
	m.Texts = append(m.Texts, texts)
	return ui.MarkFold(ui.TextMark+strconv.Itoa(len(m.Texts)-1), row)
}

// Ref: its line on the right (else the left), or on the one side it has
func (c Row) Ref(right bool) Ref {
	if right && c.Right.Side != "" || c.Left.Side == "" {
		return c.Right
	}
	return c.Left
}
