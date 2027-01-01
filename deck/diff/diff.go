// Package diff: a unified diff read, then drawn: a card a file, its hunks
// side by side when there's room, notes under the lines they're on. What a
// note says is its owner's to draw.
package diff

import (
	"deck/clean"
	"deck/ui"
	"deck/work"
	"strconv"
	"strings"
)

const (
	MaxFiles = 100
	MaxLines = 4000
)

// Diff: Left: how many files past MaxFiles, not in Files
type Diff struct {
	Files []File
	Left  int
}

type File struct {
	Path, From string
	Add, Del   int
	Note       string // binary, new, deleted: its kind, told by its path
	Local      int    // its lines not pushed
	Unpushed   bool   // it, no lines to count
	Hunks      []Hunk
}

type Hunk struct {
	In    string
	Lines []ui.DiffLine
	Old   int // its first line's number in the old code
}

// Parse: a unified diff's files, from its diff --git headers, up to the
// caps
func Parse(text string) *Diff {
	text = clean.String(text) // others' text: any byte, so cleaned
	d := &Diff{}
	var f *File
	var h *Hunk
	lines, oldN, newN := 0, 0, 0
	full := func() bool { return len(d.Files) >= MaxFiles || lines >= MaxLines }
	for _, l := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			if full() {
				d.Left++
				f, h = nil, nil
				continue
			}
			d.Files = append(d.Files, File{})
			f, h = &d.Files[len(d.Files)-1], nil
			f.Path = work.DiffPath(l)
		case f == nil:
		case h == nil && strings.HasPrefix(l, "rename from "):
			f.From = work.Unquoted(strings.TrimPrefix(l, "rename from "))
		case h == nil && strings.HasPrefix(l, "rename to "):
			f.Path = work.Unquoted(strings.TrimPrefix(l, "rename to "))
		case h == nil && strings.HasPrefix(l, "new file"):
			f.Note = "new"
		case h == nil && strings.HasPrefix(l, "deleted file"):
			f.Note = "deleted"
		case h == nil && strings.HasPrefix(l, "Binary files"):
			f.Note = "binary"
		case h == nil && strings.HasPrefix(l, "+++ "), h == nil && strings.HasPrefix(l, "--- "):
		case strings.HasPrefix(l, "@@"):
			oldN, newN = hunkStarts(l)
			_, in, _ := strings.Cut(strings.TrimPrefix(l, "@@"), "@@")
			f.Hunks = append(f.Hunks, Hunk{In: strings.TrimSpace(in), Old: oldN})
			h = &f.Hunks[len(f.Hunks)-1]
		case h == nil || l == "" || l[0] == '\\':
		default:
			if lines >= MaxLines { // its counts still told
				f.Add += b2i(l[0] == '+')
				f.Del += b2i(l[0] == '-')
				continue
			}
			lines++
			switch l[0] {
			case '+':
				f.Add++
				h.Lines = append(h.Lines, ui.DiffLine{Sign: '+', Num: newN, Text: l[1:]})
				newN++
			case '-':
				f.Del++
				h.Lines = append(h.Lines, ui.DiffLine{Sign: '-', Num: oldN, Text: l[1:]})
				oldN++
			default:
				h.Lines = append(h.Lines, ui.DiffLine{Sign: ' ', Num: newN, Text: l[1:]})
				oldN++
				newN++
			}
		}
	}
	return d
}

// hunkStarts: a hunk header's @@ -a,b +c,d @@ first lines, old and new
func hunkStarts(l string) (int, int) {
	var old, new int
	for _, f := range strings.Fields(l) {
		n, _, _ := strings.Cut(f[min(1, len(f)):], ",")
		switch {
		case strings.HasPrefix(f, "-") && old == 0:
			old, _ = strconv.Atoi(n)
		case strings.HasPrefix(f, "+") && new == 0:
			new, _ = strconv.Atoi(n)
		}
	}
	return old, new
}

// Capped: cut at MaxLines
func (d *Diff) Capped() bool {
	n := 0
	for _, f := range d.Files {
		for _, h := range f.Hunks {
			n += len(h.Lines)
		}
	}
	return n >= MaxLines
}

// head: a file's head as searched; a rename's from-path too.
func (f File) head() string {
	if f.From != "" {
		return f.From + " → " + f.Path
	}
	return f.Path
}

// Matches: how often q is in it: its path, its code
func (f File) Matches(q string) int {
	n := len(ui.Occurrences(f.head(), q))
	for _, h := range f.Hunks {
		n += len(ui.Occurrences(h.In, q))
		for _, l := range ui.LineTexts(h.Lines) {
			n += len(ui.Occurrences(l, q))
		}
	}
	return n
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
