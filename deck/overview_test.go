package main

import (
	"deck/glyphs"
	"deck/pullrequest"
	"deck/ui"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Not counted, but failing the CI all the same
func TestChecksCancelled(t *testing.T) {
	checks := []pullrequest.Check{{Name: "Ruby tests (1)", State: "CANCELLED"}, {Name: "Lint", State: "PENDING"},
		{Name: "Ruby tests (2)", State: "FAILURE"}, {Name: "Ruby tests (3)", State: "CANCELLED"}}
	lines := plainText(checkLines(checks, 60))
	failed, cancelled, running := strings.Index(lines, "Ruby tests (2)"), strings.Index(lines, glyphs.Canceled+"  Ruby tests (1)"), strings.Index(lines, "Lint")
	if failed < 0 || running < failed || cancelled < running {
		t.Errorf("order, glyphs:\n%s", lines)
	}
	if n := checksCount(checks); n != 1 {
		t.Errorf("counted %d, want the failing one", n)
	}
	if n := checksCount(checks[:2]); n != 0 {
		t.Errorf("none failing: counted %d, want none", n)
	}
	if ci, _ := pullrequest.CI(checks[:2]); ci != "FAILURE" {
		t.Errorf("CI %s", ci)
	}
}

// Those not counted come after the others of their state.
func TestChecksOrder(t *testing.T) {
	d := &detail{Details: pullrequest.Details{Checks: []pullrequest.Check{
		{Name: "green", State: "SUCCESS"},
		{Name: "security-scan", State: "PENDING", Ignored: true},
		{Name: "optional-green", State: "SUCCESS", Ignored: true},
		{Name: "rspec", State: "FAILURE"},
		{Name: "lint", State: "PENDING"},
		{Name: "optional-red", State: "FAILURE", Ignored: true},
	}}}
	var got []string
	for _, l := range checksParts(d, 76)[0][2:] {
		if f := strings.Fields(l); len(f) > 1 {
			got = append(got, f[1]) // the check's glyph, its name
		}
	}
	want := "rspec optional-red lint security-scan"
	if strings.Join(got, " ") != want {
		t.Errorf("order %q, want %q", strings.Join(got, " "), want)
	}
}

// In the merge queue, the merge group's checks come first, under a heading;
// their failures count, the passing count is the pull request's own.
func TestQueueChecks(t *testing.T) {
	m, s := demoModel(t)
	s.replies["github_pr_details"] = `{"queue_checks": [
	  {"name": "lockfile", "state": "FAILURE", "ignored": false},
	  {"name": "queue-lint", "state": "SUCCESS", "ignored": false}],
	 "checks": [{"name": "lint", "state": "SUCCESS", "ignored": false},
	            {"name": "rspec", "state": "SUCCESS", "ignored": false}],
	 "threads": []}`
	delete(m.details, "pr:acme/api#4133")
	pick(t, m, "#4133")
	m.selected().QueueCommit = "abc123"
	showTab(m, tabMain)
	if s.last(s.called) != "github_pr_details acme/api 4133 abc123" {
		t.Fatalf("called %q", s.called)
	}
	d := m.details["pr:acme/api#4133"]
	if d == nil || len(d.Checks) != 4 || !d.Checks[0].Queue || d.Checks[2].Queue {
		t.Fatalf("checks: %+v", d)
	}
	v := m.View()
	order := []string{"Overview │ " + ui.PickDigits[0].Glyph, "In the merge queue 1 passed", "lockfile", "On the pull request 2 passed"}
	inOrder(t, v, order...)
	d.Checks[0].State = "SUCCESS"
	if n := checksCount(d.Checks); n != 0 {
		t.Errorf("all passing: count %d, want none", n)
	}
}

// The approvals' bar has a segment per required approval, a code owner's
// missing too; all given, it says so, else how many are still required.
func TestApprovalBar(t *testing.T) {
	for _, c := range []struct{ given, required, owners, width int }{{1, 2, 0, 70}, {0, 3, 0, 40}, {3, 3, 0, 41},
		{1, 5, 0, 6}, {2, 1, 0, 10}, {3, 2, 1, 60}, {0, 0, 2, 30}} {
		l := approvalLines(c.given, c.required, c.owners, c.width)
		if n := ui.Width(l[1]); n != c.width {
			t.Errorf("%+v: bar %d wide", c, n)
		}
		left := max(c.required-c.given, 0) + c.owners
		if all := strings.Contains(l[0], "all given"); all != (left == 0) {
			t.Errorf("%+v: %q", c, l[0])
		}
		if left > 0 && !strings.Contains(ansi.Strip(l[0]), fmt.Sprintf("%d still required", left)) {
			t.Errorf("%+v: not %d still required: %q", c, left, ansi.Strip(l[0]))
		}
	}
}

// The checks' bar has a stretch per state (GitHub's order), as long as its
// share, with a gap between them and a cell at least each.
func TestChecksBar(t *testing.T) {
	checks := []pullrequest.Check{{State: "SUCCESS"}, {State: "SUCCESS"}, {State: "SUCCESS"}, {State: "FAILURE"}}
	for _, c := range []struct {
		checks  []pullrequest.Check
		skipped int
		width   int
		want    string // the stretches' lengths
	}{
		{checks, 4, 41, "15 19 5"},  // 1 failing, 3 passing, 4 skipped: 40 cells and 2 gaps
		{checks[:3], 0, 30, "30"},   // passing only: no gap
		{checks, 100, 20, "1 16 1"}, // a cell at least each
		{nil, 0, 20, ""},            // none
		{checks, 4, 2, "2"},         // too narrow for gaps: stretches run together
	} {
		bar := ansi.Strip(checksBar(c.checks, c.skipped, c.width))
		var got []string
		for _, s := range strings.Fields(bar) {
			got = append(got, strconv.Itoa(utf8.RuneCountInString(s)))
		}
		if c.want != "" && ui.Width(bar) != c.width || strings.Join(got, " ") != c.want {
			t.Errorf("%d checks, %d skipped, %d wide: %q (%s)", len(c.checks), c.skipped, c.width, bar, strings.Join(got, " "))
		}
	}
}

// Its description's thematic breaks rule across the card.
func TestOverviewTab(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 160, 30)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	if v := screen(m); !strings.Contains(v, "Overview │ "+ui.PickDigits[0].Glyph) || strings.Contains(v, "Description") || strings.Contains(v, "Checks │") {
		t.Errorf("its tab, the only one of both:\n%s", v)
	}
	v := plainText(overviewTab(m.details["pr:acme/api#4127"], 80))
	checks, desc := strings.Index(v, "rspec"), strings.Index(v, "Round in the currency")
	if checks < 0 || desc < checks || strings.Contains(v, "## Changes") || strings.Count(v, "╭") != 1 {
		t.Errorf("not one card, its checks (at %d) then its description (at %d):\n%s", checks, desc, v)
	}
	none := plainText(overviewTab(&detail{}, 40))
	if lines := strings.Split(none, "\n"); len(lines) != 6 || !strings.Contains(lines[2], "No checks") || !strings.Contains(lines[4], "No description") {
		t.Errorf("none:\n%s", none)
	}
	ruled := plainText(ui.CardBox(descriptionLines(&detail{Details: pullrequest.Details{Description: "---\n\nabove\n\n---\n\nbelow\n\n---"}}, 36), 40))
	if want := []string{"╭", "│ above", "├", "│ below", "╰"}; strings.Count(ruled, "\n") != len(want)-1 {
		t.Errorf("a break: not a rule across it, no blank line around:\n%s", ruled)
	} else {
		for i, l := range strings.Split(ruled, "\n") {
			if !strings.HasPrefix(l, want[i]) {
				t.Errorf("a break, line %d: %q, want %q…", i, l, want[i])
			}
		}
	}
}

// Those passed are counted by the title, not listed (but shards, and by
// workflow); the others are.
func TestChecksPassed(t *testing.T) {
	text := func(checks ...pullrequest.Check) string {
		return plainText(checksParts(&detail{Details: pullrequest.Details{Checks: checks}}, 60)[0])
	}
	green := text(pullrequest.Check{Name: "lint", State: "SUCCESS"}, pullrequest.Check{Name: "rspec", State: "SUCCESS"}, pullrequest.Check{Name: "docs", State: "SKIPPED"})
	if lines := strings.Split(green, "\n"); len(lines) != 2 || !strings.Contains(lines[0], "Checks 2 passed, 1 skipped") {
		t.Errorf("all passing:\n%s", green)
	}
	cancelled := text(pullrequest.Check{Name: "lint", State: "SUCCESS"}, pullrequest.Check{Name: "deploy", State: "CANCELLED"})
	if !strings.Contains(cancelled, "1 passed") || !strings.Contains(cancelled, "deploy") || strings.Contains(cancelled, "lint") {
		t.Errorf("one cancelled:\n%s", cancelled)
	}
	optional := text(pullrequest.Check{Name: "lint", State: "SUCCESS"}, pullrequest.Check{Name: "approvals", State: "FAILURE", Ignored: true})
	if !strings.Contains(optional, "1 passed") || !strings.Contains(optional, "approvals") || strings.Contains(optional, "lint") {
		t.Errorf("one not counted failing:\n%s", optional)
	}
	red := text(pullrequest.Check{Name: "lint", State: "SUCCESS"}, pullrequest.Check{Name: "rspec", State: "FAILURE"})
	if !strings.Contains(red, "1 passed") || strings.Contains(red, "lint") || !strings.Contains(red, "rspec") {
		t.Errorf("one failing:\n%s", red)
	}
}

// The lines add up to the title's counts.
func TestChecksByWorkflow(t *testing.T) {
	var checks []pullrequest.Check
	add := func(workflow, state string, names ...string) {
		for _, n := range names {
			checks = append(checks, pullrequest.Check{Name: n, State: state, Workflow: workflow})
		}
	}
	add("Tests", "SUCCESS", "Ruby tests (1)", "Lint", "Types", "Ruby tests (2)", "Browser tests (1)")
	add("Tests", "PENDING", "Browser tests (2)")
	add("Tests", "SKIPPED", "Report")
	add("App", "SKIPPED", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	add("Gems", "SUCCESS", "gate")
	add("Gems", "SKIPPED", "specs")
	add("Labels", "SKIPPED", "label")
	add("", "SUCCESS", "scan", "secrets")
	lines := strings.Split(plainText(checksParts(&detail{Details: pullrequest.Details{Checks: checks}}, 50)[0]), "\n")
	var got []string
	for i, l := range lines {
		if n := ui.Width(l); n > 50 {
			t.Errorf("%d cells wide: %q", n, l)
		}
		if i != 1 { // the bar
			got = append(got, strings.Join(strings.Fields(l), " "))
		}
	}
	want := []string{"Checks 8 passed, 13 skipped", glyphs.Pending + " Browser tests 1/2", glyphs.Success + " Ruby tests 2/2",
		glyphs.Success + " Tests 2 passed 1 skipped", glyphs.Success + " Gems 1 passed 1 skipped", glyphs.Skipped + " App 10 skipped",
		glyphs.Success + " Others 2 passed 1 skipped"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if a, b := strings.Index(lines[4], "passed"), strings.Index(lines[7], "passed"); a != b {
		t.Errorf("not in columns:\n%s", strings.Join(lines, "\n"))
	}
}

// Past the most lines, the workflows with the fewest checks go with the
// others; a check with its own line never does.
func TestChecksCapped(t *testing.T) {
	for _, c := range []struct{ running, workflows, lines int }{
		{0, 15, 15}, {0, 16, 15}, {3, 12, 15}, {3, 20, 15}, {14, 5, 15}, {20, 5, 21},
	} {
		var checks []pullrequest.Check
		for i := range c.running {
			checks = append(checks, pullrequest.Check{Name: fmt.Sprintf("job-%d", i), State: "PENDING"})
		}
		passed, skipped := 0, 0
		for i := range c.workflows {
			for range i + 2 { // the first the smallest
				checks = append(checks, pullrequest.Check{Name: "a", State: "SUCCESS", Workflow: fmt.Sprintf("wf-%d", i)})
				passed++
			}
			checks = append(checks, pullrequest.Check{Name: "b", State: "SKIPPED", Workflow: fmt.Sprintf("wf-%d", i)})
			skipped++
		}
		text := plainText(checksParts(&detail{Details: pullrequest.Details{Checks: checks}}, 60)[0])
		lines := strings.Split(text, "\n")[2:]
		if len(lines) != c.lines {
			t.Errorf("%+v: %d lines\n%s", c, len(lines), text)
		}
		if n := strings.Count(text, "job-"); n != c.running {
			t.Errorf("%+v: %d running listed", c, n)
		}
		folded := c.running+c.workflows > checksMost
		if strings.Contains(text, "Others") != folded || folded && strings.Contains(text, "wf-0 ") {
			t.Errorf("%+v: the smallest not folded\n%s", c, text)
		}
		for _, l := range lines {
			f := strings.Fields(l)
			for i, word := range f {
				n, _ := strconv.Atoi(f[max(i-1, 0)])
				switch word {
				case "passed":
					passed -= n
				case "skipped":
					skipped -= n
				}
			}
		}
		if passed != 0 || skipped != 0 {
			t.Errorf("%+v: off by %d passed, %d skipped\n%s", c, passed, skipped, text)
		}
	}
}

func TestChecksShards(t *testing.T) {
	checks := []pullrequest.Check{
		{Name: "Ruby tests (1)", State: "PENDING", Running: true, Took: 2 * time.Minute},
		{Name: "Ruby tests (2)", State: "SUCCESS", Took: time.Minute},
		{Name: "Ruby tests (3)", State: "FAILURE", Took: time.Minute},
		{Name: "Ruby tests (10)", State: "PENDING", Running: true, Took: 5 * time.Minute},
		{Name: "Ruby tests (11)", State: "PENDING"},
		{Name: "Browser tests (1)", State: "PENDING"},
		{Name: "Browser tests (2)", State: "PENDING"},
		{Name: "Build (with assets)", State: "PENDING"},
		{Name: "Build (without assets)", State: "PENDING"},
		{Name: "Deploy (1)", State: "PENDING"},
		{Name: "Seeds (1)", State: "SUCCESS"},
		{Name: "Store tests (1)", State: "SUCCESS", Took: time.Minute},
		{Name: "Store tests (2)", State: "SUCCESS", Took: 3 * time.Minute},
		{Name: "Flaky tests (1)", State: "SUCCESS", Took: time.Minute},
		{Name: "Flaky tests (2)", State: "FAILURE", Took: 2 * time.Minute},
	}
	var got []string
	for _, l := range strings.Split(plainText(checksParts(&detail{Details: pullrequest.Details{Checks: checks}}, 60)[0]), "\n")[2:] {
		if n := ui.Width(l); n > 60 {
			t.Errorf("%d cells wide: %q", n, l)
		}
		got = append(got, strings.Join(strings.Fields(l)[1:], " "))
	}
	want := []string{"Ruby tests (3) 1m", "Flaky tests (2) 2m", "Ruby tests 2/5 running 5m", "Browser tests 0/2",
		"Build (with assets)", "Build (without assets)", "Deploy (1)",
		"Store tests 2/2 3m", "Flaky tests 1/2 1m"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if checks[0].Name != "Ruby tests (1)" || checks[0].Shards != 0 {
		t.Errorf("the pull request's own checks changed: %+v", checks[0])
	}
}

// Wide enough, the Overview tab puts reviews and checks side by side;
// narrower, or with no reviews, one under the other.
func TestOverviewColumns(t *testing.T) {
	m, _ := demoModel(t)
	resize(m, 300, 40)
	pickKey(t, m, "pr:acme/api#4127")
	showTab(m, tabMain)
	d := m.details["pr:acme/api#4127"]
	lines := strings.Split(plainText(overviewTab(d, 2*columnMin+7)), "\n")
	approvals, checks := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "Approvals") && strings.Contains(l, "Checks") {
			approvals, checks = i, i
		}
	}
	if approvals != 1 || checks != 1 || strings.Count(lines[0], "┬") != 1 {
		t.Fatalf("wide: not side by side:\n%s", strings.Join(lines, "\n"))
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "├") && strings.Count(l, "┴") == 1 }) {
		t.Errorf("wide: its edge not joined to the description's rule:\n%s", strings.Join(lines, "\n"))
	}
	narrow := plainText(overviewTab(d, 2*columnMin+6))
	if strings.Contains(narrow, "┬") || strings.Index(narrow, "Checks") < strings.Index(narrow, "Approvals") {
		t.Errorf("narrow: not one under the other:\n%s", narrow)
	}
	alone := plainText(overviewTab(&detail{Details: pullrequest.Details{Checks: d.Checks}}, 200))
	if strings.Contains(alone, "┬") {
		t.Errorf("no reviews: in columns:\n%s", alone)
	}
	// In its pane: the edge joined to the head's bottom (┼ under its size's
	// cell, ┬ else)
	view := screen(m)
	for _, l := range strings.Split(view, "\n") {
		if at := strings.Index(l, "├───┴"); at >= 0 {
			l = l[at:]
			if strings.Count(l, "┬")+strings.Count(l, "┼") != 1 {
				t.Errorf("its head's bottom, the edge not joined: %q", l)
			}
			return
		}
	}
	t.Errorf("no head's bottom:\n%s", view)
}
