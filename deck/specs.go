package main

import (
	"path"
	"strings"

	"deck/board"
	"deck/settings"
)

// Specs: the files of a pull request that test its code (github.specs,
// patterns as noise's, whatever the repository), each paired to the code
// it tests by its path alone (see specKey, codeKeys). Its Code tab, at
// first: the code, each spec a line under the code it tests (none: in its
// place). S, is it tested right: each file of code, its specs in full
// after it; one with none, a line (untested, new: code there before may
// have its specs, unchanged); specs of code it doesn't change, in full in
// their place; its noise left out. Remembered by pull request (see
// prMarks). Local work's diffs: all of it, as it is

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

// prSpecs: whether a path of r's pull request is a spec (nil: none,
// local work)
func (m *model) prSpecs(r *board.Row) func(path string) bool {
	pr := detailRow(r)
	if workDiff(r) || pr == nil || !prRow(pr) {
		return nil
	}
	return noiseMatcher(m.specs)
}

// toggleSpecs: S, r's pull request's specs beside their code, in full; a
// line each again
func (m *model) toggleSpecs(r *board.Row) {
	if m.shownTab() != tabDiff || !m.detailShown() || m.prSpecs(r) == nil {
		m.say("S shows a pull request's specs beside its code, on its Code tab (see github.specs in %s)", settings.Shown())
		return
	}
	m.specsShown.toggle(detailKey(r), m.now)
}
