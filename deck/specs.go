package main

import (
	"slices"

	"deck/board"
	"deck/diff"
)

// Code with no spec is untested when new: code there before may have its
// specs, unchanged.

// pairedSpans: local work's spans, each told a spec or not, and the code it
// tests.
func (m *model) pairedSpans(spans []diff.Span) []diff.Span {
	match := noiseMatcher(m.specs)
	if match == nil {
		return spans
	}
	spans = slices.Clone(spans)
	paths := make([]string, len(spans))
	for i, s := range spans {
		paths[i], spans[i].Spec = s.Path, match(s.Path)
	}
	for i, c := range diff.SpecPairs(paths, func(i int) bool { return spans[i].Spec }, func(int) bool { return false }) {
		spans[i].Of = paths[c]
	}
	return spans
}

// prSpecs: whether a path of r's pull request is a spec (nil: none,
// local work)
func (m *model) prSpecs(r *board.Row) func(path string) bool {
	pr := diffPR(r)
	if pr == nil {
		return nil
	}
	return noiseMatcher(m.specs)
}
