package diff

import "deck/ui"

// View: how the Code tab shows a pull request's files: noise last, faded
// or hidden; specs a line each, or in full in focus (one file at a time).
type View struct {
	Noise, Specs func(path string) bool
	HideNoise    bool
	Focus        bool
	Viewed       func(path string) (viewed, dismissed bool) // nil: none
	// Marked, open: the search's. Rows told apart; a file on a line opened,
	// a line of code shown from further on.
	Marked bool
	Open   string
	Slid   ui.Slid
}

// Entry: of: the code a spec tests ("": none in the pull request).
type Entry struct {
	File              int
	Faded, Line       bool
	Untested          bool
	Viewed, Dismissed bool // viewed: a line, but in focus; dismissed: changed since
	Spec              bool
	Of                string
	Specs             int
}

// Layout: the files in the order they show; hidden: the noise left out
func (d *Diff) Layout(notes []Note, view View) (out, hidden []Entry) {
	talked := map[string]bool{}
	for _, t := range notes {
		talked[t.Path] = talked[t.Path] || !t.Outdated
	}
	is := func(match func(string) bool, f File) bool {
		return match != nil && (match(f.Path) || f.From != "" && match(f.From))
	}
	noisy, spec := map[int]bool{}, map[int]bool{}
	for i, f := range d.Files {
		switch {
		case !talked[f.Path] && is(view.Noise, f):
			noisy[i] = true
		case is(view.Specs, f):
			spec[i] = true
		}
	}
	paths := make([]string, len(d.Files))
	for i, f := range d.Files {
		paths[i] = f.Path
	}
	pairs := SpecPairs(paths, func(i int) bool { return spec[i] }, func(i int) bool { return noisy[i] })
	tests, paired := map[int][]int{}, map[int]bool{}
	for i := range d.Files {
		if c, ok := pairs[i]; ok {
			tests[c], paired[i] = append(tests[c], i), true
		}
	}
	var noise []Entry
	for i := range d.Files {
		switch {
		case noisy[i]:
			noise = append(noise, Entry{File: i, Faded: true})
		case paired[i]:
		case spec[i]:
			out = append(out, Entry{File: i, Line: !view.Focus, Spec: true})
		default:
			alone := view.Focus && view.Specs != nil && len(tests[i]) == 0
			out = append(out, Entry{File: i, Untested: alone && d.Files[i].Note == "new", Specs: len(tests[i])})
			for _, s := range tests[i] {
				out = append(out, Entry{File: s, Line: !view.Focus, Spec: true, Of: d.Files[i].Path})
			}
		}
	}
	if view.HideNoise {
		hidden = noise
	} else {
		out = append(out, noise...)
	}
	for i, e := range out {
		if view.Viewed == nil {
			break
		}
		f := d.Files[e.File]
		out[i].Viewed, out[i].Dismissed = view.Viewed(f.Path)
		out[i].Line = out[i].Line || out[i].Viewed && !view.Focus
	}
	for i, e := range out {
		if view.Open != "" && d.Files[e.File].Path == view.Open {
			out[i].Line = false
		}
	}
	return out, hidden
}

func (e Entry) span(path string, top, bottom int) Span {
	return Span{Path: path, Top: top, Bottom: bottom, Viewed: e.Viewed, Spec: e.Spec, Faded: e.Faded, Line: e.Line,
		Untested: e.Untested, Of: e.Of}
}
