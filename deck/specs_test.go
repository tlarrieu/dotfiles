package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"deck/settings"
)

// A spec and the code it tests, by their paths: mirrored under spec/ (the
// root's, a pack's), a controller's request spec, beside it (__tests__
// too); not those of another pack, nor another name
func TestSpecPairs(t *testing.T) {
	for _, c := range []struct {
		code, spec string
		pair       bool
	}{
		{"app/models/invoice.rb", "spec/models/invoice_spec.rb", true},
		{"packs/tax/app/services/refresh.rb", "packs/tax/spec/services/refresh_spec.rb", true},
		{"packs/a/b/app/lib/x.rb", "packs/a/b/spec/lib/x_spec.rb", true},
		{"lib/money.rb", "spec/lib/money_spec.rb", true},
		{"app/controllers/tax/returns_controller.rb", "spec/requests/tax/returns_controller_spec.rb", true},
		{"app/controllers/tax/returns_controller.rb", "spec/controllers/tax/returns_controller_spec.rb", true},
		{"app/javascript/pages/Foo.tsx", "app/javascript/pages/Foo.spec.tsx", true},
		{"app/javascript/pages/foo.ts", "app/javascript/pages/__tests__/foo.test.ts", true},
		{"src/Foo.tsx", "src/Foo.test.ts", true},
		{"packs/tax/app/services/refresh.rb", "packs/vat/spec/services/refresh_spec.rb", false},
		{"app/models/invoice.rb", "spec/models/invoice_line_spec.rb", false},
		{"app/models/invoice.rb", "spec/services/invoice_spec.rb", false},
		{"app/javascript/pages/Foo.tsx", "app/javascript/Foo.spec.tsx", false},
	} {
		if got := slices.Contains(codeKeys(c.code), specKey(c.spec)); got != c.pair {
			t.Errorf("%s, %s: %v (%q, %q)", c.code, c.spec, got, codeKeys(c.code), specKey(c.spec))
		}
	}
}

// specsDiff: a pull request's files, each a line added (paths: theirs)
// (+path: a new file)
func specsDiff(paths ...string) *rowDiff {
	var b strings.Builder
	for _, p := range paths {
		p, added := strings.CutPrefix(p, "+")
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n", p, p)
		if added {
			b.WriteString("new file mode 100644\n")
		}
		fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n@@ -1,1 +1,2 @@\n x\n+y\n", p, p)
	}
	return parseDiff(b.String())
}

// layoutOf: the Code tab's files as laid out, a word each: its path, its
// way (=: in full, -: a line, ~: faded, !: a line, untested)
func layoutOf(d *rowDiff, threads []thread, view codeView) string {
	entries, hidden := codeLayout(d, threads, view)
	var out []string
	for _, e := range entries {
		way := "="
		switch {
		case e.untested:
			way = "!"
		case e.line:
			way = "-"
		case e.faded:
			way = "~"
		}
		out = append(out, way+d.files[e.file].path)
	}
	if hidden > 0 {
		out = append(out, fmt.Sprintf("(%d hidden)", hidden))
	}
	return strings.Join(out, " ")
}

// The specs: a line each after the code they test (none: in their place),
// threads on them or not; S: in full after it, code with none a line
// (new: untested), noise left out
func TestSpecsLayout(t *testing.T) {
	d := specsDiff("spec/models/invoice_spec.rb", "app/models/invoice.rb", "spec/factories/invoices.rb", "logo.png",
		"lib/money.rb", "+lib/rate.rb", "app/controllers/returns_controller.rb", "spec/requests/returns_controller_spec.rb",
		"spec/models/invoice/total_spec.rb")
	view := codeView{noise: noiseMatcher([]string{"*.png"}), specs: noiseMatcher(settings.DefaultSpecs)}
	threads := []thread{{ID: "T1", Path: "spec/models/invoice_spec.rb", Line: 2}}
	want := "=app/models/invoice.rb -spec/models/invoice_spec.rb -spec/factories/invoices.rb =lib/money.rb =lib/rate.rb " +
		"=app/controllers/returns_controller.rb -spec/requests/returns_controller_spec.rb -spec/models/invoice/total_spec.rb ~logo.png"
	if got := layoutOf(d, threads, view); got != want {
		t.Errorf("a line each:\n%s\nwant\n%s", got, want)
	}
	view.hideNoise = true
	if got := layoutOf(d, threads, view); !strings.HasSuffix(got, "total_spec.rb (1 hidden)") {
		t.Errorf("noise hidden: %s", got)
	}
	view.showSpecs, view.hideNoise = true, false
	want = "=app/models/invoice.rb =spec/models/invoice_spec.rb =spec/factories/invoices.rb -lib/money.rb !lib/rate.rb " +
		"=app/controllers/returns_controller.rb =spec/requests/returns_controller_spec.rb =spec/models/invoice/total_spec.rb"
	if got := layoutOf(d, threads, view); got != want {
		t.Errorf("beside their code:\n%s\nwant\n%s", got, want)
	}
	// Noise first: a spec it matches, noise
	view = codeView{noise: noiseMatcher([]string{"spec/factories/**"}), specs: noiseMatcher(settings.DefaultSpecs)}
	if got := layoutOf(d, nil, view); !strings.Contains(got, "~spec/factories/invoices.rb") {
		t.Errorf("a spec of the noise: %s", got)
	}
}

// S on a pull request's Code tab: its specs in full beside their code,
// told on its head (code with none, there before: a line, not untested); again,
// a line each. Remembered by pull request
func TestSpecsCodeTab(t *testing.T) {
	m, s := demoModel(t)
	m.specs = settings.DefaultSpecs
	m.specsShown.file = filepath.Join(t.TempDir(), "specs-shown")
	s.replies["github_pr_diff"] = sampleDiff
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabDiff)
	view := ansi.Strip(m.View())
	if strings.Contains(view, "+describe Invoice do") || !strings.Contains(view, "spec/invoice_spec.rb") {
		t.Errorf("the spec not a line:\n%s", view)
	}
	press(m, "S")
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "describe Invoice do") || strings.Contains(view, "untested") || strings.Contains(view, "lines.sum") {
		t.Errorf("not beside their code:\n%s", view)
	}
	// Told on its head, in a cell at its title's end, its edge joined
	head := headOf(t, view, "#4127")
	if !strings.HasSuffix(strings.TrimRight(head[1], " "), "│ "+gSpecMode+" spec mode │") || !strings.HasPrefix(head[0], "╭") ||
		strings.Count(head[0], "┬") != 2 || strings.Count(head[len(head)-1], "┴") != 2 {
		t.Errorf("not told on its head:\n%s", strings.Join(head, "\n"))
	}
	if was := loadPRMarks(m.specsShown.file); !was.on("pr:acme/api#4127") {
		t.Error("not kept")
	}
	press(m, "S")
	if view = ansi.Strip(m.View()); strings.Contains(view, "describe Invoice do") {
		t.Errorf("in full still:\n%s", view)
	}
	// Local work: all of it, as it is
	lines, _ := diffTabStops(parseDiff(sampleDiff), nil, 80, time.Time{}, time.Time{}, codeView{showSpecs: true})
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "describe Invoice do") {
		t.Error("no specs, S on: the spec not shown")
	}
}

// headOf: the pane's head in view (a title a line long), the line with
// its id in it (with) and those over, under it, from its border on (the
// list beside it left out)
func headOf(t *testing.T, view, with string) []string {
	t.Helper()
	lines := strings.Split(view, "\n")
	for i, l := range lines {
		if at := strings.Index(l, with); at >= 0 && i > 0 && i+1 < len(lines) {
			col := strings.LastIndex(l[:at], "│ ") // (its glyph's cell's rule)
			col = strings.LastIndex(l[:max(col, 0)], "│")
			if col < 0 {
				break
			}
			cells := len([]rune(l[:col]))
			var out []string
			for _, h := range lines[i-1 : i+2] {
				out = append(out, string([]rune(h)[min(cells, len([]rune(h))):]))
			}
			return out
		}
	}
	t.Fatalf("no head with %q:\n%s", with, view)
	return nil
}
