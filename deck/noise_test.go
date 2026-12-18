package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"deck/settings"
)

// .gitattributes' patterns: a name at any depth with no slash, from the
// root with one, * and ? within a name, ** at any depth, classes
func TestGlobRegexp(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		match         bool
	}{
		{"*.lock", "yarn.lock", true},
		{"*.lock", "web/yarn.lock", true},
		{"*.lock", "yarn.locked", false},
		{"/yarn.lock", "yarn.lock", true},
		{"/yarn.lock", "web/yarn.lock", false},
		{"db/structure.sql", "db/structure.sql", true},
		{"db/structure.sql", "packs/db/structure.sql", false},
		{"sorbet/rbi/**", "sorbet/rbi/gems/rails.rbi", true},
		{"sorbet/rbi/**", "sorbet/rbi.rb", false},
		{"**/__snapshots__/*", "app/js/__snapshots__/Foo.snap", true},
		{"**/__snapshots__/*", "__snapshots__/Foo.snap", true},
		{"**/__snapshots__/*", "app/__snapshots__/a/Foo.snap", false},
		{"app/**/*.de.yml", "app/pages/Dumps/translations/dumps.de.yml", true},
		{"app/**/*.de.yml", "app/dumps.de.yml", true},
		{"*.?s", "a/b.ts", true},
		{"*.?s", "a/b.tsx", false},
		{"*.[ch]", "lib/x.h", true},
		{"*.[!ch]", "lib/x.h", false},
		{".github/CODEOWNERS-*", ".github/CODEOWNERS-backend", true},
		{"a+b.txt", "a+b.txt", true},
		{"a+b.txt", "aab.txt", false},
	} {
		if got := noiseMatcher([]string{c.pattern})(c.path); got != c.match {
			t.Errorf("%s on %s: %v, want %v (%s)", c.pattern, c.path, got, c.match, globRegexp(c.pattern))
		}
	}
	if noiseMatcher(nil) != nil {
		t.Error("no pattern: a matcher still")
	}
}

// The patterns a .gitattributes marks linguist-generated, those alone
func TestLinguistGenerated(t *testing.T) {
	text := "# generated\n/.yarn/releases/** binary\n.github/CODEOWNERS-* linguist-generated\n" +
		"db/mandatory.txt   linguist-generated=true -diff\nvendor/** -linguist-generated\n" +
		"lib/kept.rb linguist-generated=false\n\"with space.yml\" linguist-generated\n\n"
	got := strings.Join(linguistGenerated(text), " ")
	if got != ".github/CODEOWNERS-* db/mandatory.txt" {
		t.Errorf("%q", got)
	}
}

// github_noise: a repository's patterns, as the setting has them; none
// there: seeded once from its .gitattributes (none there: an empty list,
// seeded still), written under its name (dots and all)
func TestGithubNoise(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := settings.Ensure(); err != nil {
		t.Fatal(err)
	}
	read := 0
	attrs := func(text string, err error) func() (string, error) {
		return func() (string, error) { read++; return text, err }
	}
	if _, err := githubNoise("acme/web.app", attrs("", errors.New("HTTP 502"))); err == nil {
		t.Error("GitHub failing: no error")
	}
	if s := settings.Load(); s.GitHub.Noise["acme/web.app"] != nil {
		t.Errorf("seeded, GitHub failing: %v", s.GitHub.Noise)
	}
	out, err := githubNoise("acme/web.app", attrs("gen/** linguist-generated\n", nil))
	if err != nil || out != `["gen/**"]` {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := githubNoise("acme/web.app", attrs("other/** linguist-generated\n", nil)); err != nil || read != 2 {
		t.Errorf("read again, seeded: %d %v", read, err)
	}
	if out, _ := githubNoise("acme/api", attrs("", nil)); out != "[]" {
		t.Errorf("none: %q", out)
	}
	s := settings.Load()
	if strings.Join(s.GitHub.Noise["acme/web.app"], " ") != "gen/**" || s.GitHub.Noise["acme/api"] == nil {
		t.Errorf("%v", s.GitHub.Noise)
	}
}

// A pull request's Code tab: its noise last, faded; a file of it a thread
// is on, in its place; h hides it (told under the rest), shown again on
// the next press, remembered by pull request. Its repository's patterns
// asked for once
func TestNoiseCodeTab(t *testing.T) {
	m, s := demoModel(t)
	m.noiseHidden.file = filepath.Join(t.TempDir(), "noise-hidden")
	s.replies["github_pr_diff"] = sampleDiff
	s.replies["github_noise"] = `["*.png", "app/models/**"]`
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	if strings.Join(s.noise, "|") != "github_noise acme/api" {
		t.Fatalf("its noise asked for: %q", s.noise)
	}
	m.diffs[diffKey(m.selected())].stale()
	drain(m, m.fetchDetails())
	if len(s.noise) != 1 {
		t.Errorf("asked again, known: %q", s.noise)
	}
	view := ansi.Strip(m.View())
	inv, spec, logo := strings.Index(view, "app/models/invoice.rb"), strings.Index(view, "spec/invoice_spec.rb"), strings.Index(view, "logo.png")
	if inv < 0 || spec < 0 || logo < 0 || spec > inv || spec > logo {
		t.Errorf("the noise not last:\n%s", view)
	}
	d := m.diffs[diffKey(m.selected())]
	// A thread on one: in its place; an outdated one (not shown): noise
	// still
	lines, _ := diffTabStops(d, []thread{{ID: "T1", Path: "app/models/invoice.rb", Line: 11}}, 80, m.now, m.lookSince, m.codeView(m.selected()))
	tab := ansi.Strip(strings.Join(lines, "\n"))
	if strings.Index(tab, "app/models/invoice.rb") > strings.Index(tab, "spec/invoice_spec.rb") {
		t.Errorf("a thread on it, last still:\n%s", tab)
	}
	lines, _ = diffTabStops(d, []thread{{ID: "T1", Path: "app/models/invoice.rb", Line: 11, Outdated: true}}, 80, m.now, m.lookSince, m.codeView(m.selected()))
	tab = ansi.Strip(strings.Join(lines, "\n"))
	if strings.Index(tab, "app/models/invoice.rb") < strings.Index(tab, "spec/invoice_spec.rb") {
		t.Errorf("an outdated thread on it, in its place:\n%s", tab)
	}
	// h: hidden, then shown
	press(m, "h")
	view = ansi.Strip(m.View())
	if strings.Contains(view, "logo.png") || strings.Contains(view, "app/models/invoice.rb") || strings.Contains(view, "noise hidden") {
		t.Errorf("not hidden (told dimmed on its head alone, see TestDiffSizeShown):\n%s", view)
	}
	if data, _ := os.ReadFile(m.noiseHidden.file); !strings.HasPrefix(string(data), "pr:acme/api#4127\t") {
		t.Errorf("not kept: %q", data)
	}
	if was := loadPRMarks(m.noiseHidden.file); !was.on("pr:acme/api#4127") {
		t.Error("not read back")
	}
	press(m, "h")
	if view = ansi.Strip(m.View()); !strings.Contains(view, "logo.png") {
		t.Errorf("not shown again:\n%s", view)
	}
	if data, _ := os.ReadFile(m.noiseHidden.file); strings.TrimSpace(string(data)) != "" {
		t.Errorf("kept, shown: %q", data)
	}
	// Elsewhere than its Code tab: told
	showTab(m, tabDiscussion)
	press(m, "h")
	if !strings.Contains(ansi.Strip(m.View()), "h hides a pull request's noise") {
		t.Error("not told")
	}
}
