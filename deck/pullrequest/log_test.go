package pullrequest

import (
	"strings"
	"testing"
)

// GitHub's log lines: a timestamp first
func stamped(lines ...string) string {
	for i, l := range lines {
		lines[i] = "2026-12-04T11:14:00.6295116Z " + l
	}
	return strings.Join(lines, "\n")
}

// texts: an excerpt's lines, those strong after a *
func texts(lines []LogLine) string {
	var out []string
	for _, l := range lines {
		if l.Strong {
			out = append(out, "*"+l.Text)
		} else {
			out = append(out, l.Text)
		}
	}
	return strings.Join(out, "\n")
}

// RSpec's failed spec files come first, strong, each with its causes under
// it, once (a retry's again), then the count.
func TestLogExcerptRSpec(t *testing.T) {
	run := []string{
		"Failures:", "",
		"  1) Invoice rounds half to even",
		"     Failure/Error: expect(total).to eq(10.24)", "",
		"     \x1b[31m  expected: 10.24\x1b[0m",
		"            got: 10.25",
		"     # /usr/local/bundle/gems/rspec-3/lib/x.rb:1:in 'y'",
		"     # ./app/models/invoice.rb:88:in 'total'", "",
		"  2) PDF renders",
		"     Failure/Error: described_class.call(declaration)", "",
		"     RuntimeError:",
		"       Command failed with exit 1: yarn",
		"     Shared Example Group: \"renders\" called from ./spec/pdf_spec.rb:57",
		"     # ./app/lib/pdf.rb:102:in 'Kernel#system'", "",
		"  3) Invoice rounds down",
		"     Failure/Error: expect(total).to eq(1)", "",
		"       expected: 1",
		"            got: 2", "",
		"Finished in 2 seconds",
		"\x1b[31m3 examples, 3 failures\x1b[0m", "",
		"Failed examples:", "",
		"\x1b[31mrspec ./spec/models/invoice_spec.rb:12\x1b[0m \x1b[36m# Invoice rounds half to even\x1b[0m",
		"rspec './packs/pdf/spec/pdf_spec.rb[1:1:1:1]' # PDF renders",
		"rspec ./spec/models/invoice_spec.rb:30 # Invoice rounds down", "",
		"Randomized with seed 42",
	}
	retry := []string{"Failures:", "", "  1) PDF renders", "     Failure/Error: x", "", "     RuntimeError:",
		"       Command failed with exit 1: yarn", "", "1 example, 1 failure", "", "Failed examples:", "",
		"rspec './packs/pdf/spec/pdf_spec.rb[1:1:1:1]' # PDF renders", "", "9 examples, 3 failures"}
	log := stamped(append(append([]string{"##[group]Run bin/rspec", "##[endgroup]"}, run...),
		append(retry, "##[error]Process completed with exit code 1.")...)...)
	want := "*spec/models/invoice_spec.rb (2 failures)\n" +
		"  expected: 10.24\n  got: 10.25\n  expected: 1\n  got: 2\n" +
		"*packs/pdf/spec/pdf_spec.rb\n  RuntimeError: Command failed with exit 1: yarn\n" +
		"9 examples, 3 failures"
	if got := texts(LogExcerpt(log)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Without RSpec, GitHub's errors come after what their step printed.
func TestLogExcerptErrors(t *testing.T) {
	log := stamped("##[group]Run bin/lint", "bin/lint --all", "env:", "  CI: true", "##[endgroup]",
		"Inspecting 120 files", "app/a.rb:3:1: C: Style/Foo", "1 offense detected",
		"##[error]Process completed with exit code 1.")
	want := "Inspecting 120 files\napp/a.rb:3:1: C: Style/Foo\n1 offense detected\nProcess completed with exit code 1."
	if got := texts(LogExcerpt(log)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
