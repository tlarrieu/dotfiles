package main

import (
	"path"
	"slices"
	"strings"

	"deck/board"
)

// Specs: the files of a pull request that test its code (github.specs,
// patterns as noise's, whatever the repository), each paired to the code
// it tests by its path alone (see specKey, codeKeys). Its Code tab beside
// the list: the code, each spec a line under the code it tests (none: in
// its place). Full screen, a file at a time (see focus.go): each spec in
// full after its code, ctrl+k from one to the other; code with none,
// untested when new (code there before may have its specs, unchanged).
// Local work's diffs: all of it, as it is; ctrl+k there still

// trimExt: p without its extension (its last dot's, in its name)
func trimExt(p string) string { return strings.TrimSuffix(p, path.Ext(p)) }

// codeKeys: what a spec of the code at p is keyed by (see specKey): its
// path past app/ (its pack's, packs/x/app/, its root's), its pack's before
// it, its extension dropped; a controller's, its request spec's too
// (controllers/x: requests/x). Out of any app/: its path (lib/x)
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

// specKey: what the spec at p tests, keyed as codeKeys keys it: under a
// spec/ (its pack's, its root's), its path past it as code's past app/;
// else beside it (Foo.spec.tsx, __tests__/Foo.test.ts: Foo's). Its
// suffix (_spec, .spec, .test) and extension dropped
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

// specKeys: what the spec at p may test, the likeliest first: specKey's;
// Go's (x_test.go, beside x.go), a file its name starts as too, the
// longest first (x_edge_test.go: x_edge.go, else x.go)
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

// specPairs: each spec among paths (its index), the code it tests (its
// index: the first its keys find), none: left out; those left (noise):
// neither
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

// pairedSpans: spans, local work's (laid out as they are, see above),
// each told a spec or not, the code it tests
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
