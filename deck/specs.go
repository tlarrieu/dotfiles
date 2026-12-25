package main

import (
	"path"
	"slices"
	"strings"

	"deck/board"
)

// Code with no spec is untested when new: code there before may have its
// specs, unchanged.

func trimExt(p string) string { return strings.TrimSuffix(p, path.Ext(p)) }

// codeKeys: the path past app/, its pack before it, extension dropped. A
// controller's request spec is keyed too (controllers/x: requests/x). Out of
// any app/: its path (lib/x).
func codeKeys(p string) []string {
	p = trimExt(p)
	prefix, rest := "", p
	if i := strings.LastIndex("/"+p, "/app/"); i >= 0 {
		prefix, rest = p[:i], p[i+len("app/"):]
	}
	keys := []string{prefix + "|" + rest}
	if r, ok := strings.CutPrefix(rest, "controllers/"); ok {
		keys = append(keys, prefix+"|requests/"+r)
	}
	return keys
}

// specKey: keyed as codeKeys keys code. Under spec/: the path past it; else
// beside it (Foo.spec.tsx, __tests__/Foo.test.ts: Foo's).
func specKey(p string) string {
	p = trimExt(p)
	for _, s := range []string{"_spec", ".spec", ".test"} {
		p = strings.TrimSuffix(p, s)
	}
	if i := strings.LastIndex("/"+p, "/spec/"); i >= 0 {
		return p[:i] + "|" + p[i+len("spec/"):]
	}
	p = strings.Replace(p, "__tests__/", "", 1)
	return codeKeys(p)[0]
}

// specKeys: what the spec at p may test, likeliest first. Go's: x_edge_test.go
// tests x_edge.go, else x.go.
func specKeys(p string) []string {
	stem, ok := strings.CutSuffix(p, "_test.go")
	if !ok {
		return []string{specKey(p)}
	}
	var keys []string
	dir, name := path.Split(stem)
	for name != "" {
		keys = append(keys, codeKeys(dir + name + ".go")[0])
		name = name[:max(strings.LastIndex(name, "_"), 0)]
	}
	return keys
}

// specPairs: spec's index to the code's index, the first its keys find. Those
// left (noise) pair with neither.
func specPairs(paths []string, spec, left func(i int) bool) map[int]int {
	byKey := map[string]int{}
	for i, p := range paths {
		if spec(i) || left(i) {
			continue
		}
		for _, k := range codeKeys(p) {
			if _, ok := byKey[k]; !ok {
				byKey[k] = i
			}
		}
	}
	pairs := map[int]int{}
	for i, p := range paths {
		if !spec(i) {
			continue
		}
		for _, k := range specKeys(p) {
			if c, ok := byKey[k]; ok {
				pairs[i] = c
				break
			}
		}
	}
	return pairs
}

// pairedSpans: local work's spans, each told a spec or not, and the code it
// tests.
func (m *model) pairedSpans(spans []fileSpan) []fileSpan {
	match := noiseMatcher(m.specs)
	if match == nil {
		return spans
	}
	spans = slices.Clone(spans)
	paths := make([]string, len(spans))
	for i, s := range spans {
		paths[i], spans[i].spec = s.path, match(s.path)
	}
	for i, c := range specPairs(paths, func(i int) bool { return spans[i].spec }, func(int) bool { return false }) {
		spans[i].of = paths[c]
	}
	return spans
}

// prSpecs: whether a path of r's pull request is a spec (nil: none,
// local work)
func (m *model) prSpecs(r *board.Row) func(path string) bool {
	pr := detailRow(r)
	if workDiff(r) || pr == nil || !prRow(pr) {
		return nil
	}
	return noiseMatcher(m.specs)
}
