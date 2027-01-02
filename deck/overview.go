package main

import (
	"cmp"
	"deck/board"
	"deck/glyphs"
	"deck/pullrequest"
	"deck/theme"
	"deck/ui"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// overviewTab: a card joined to the pane's head
func overviewTab(d *detail, width int) []string {
	inner := max(width-4, 1)
	parts := checksParts(d, inner)
	if right := (inner - 3) / 2; right >= columnMin && reviewsPart(d, 1) != nil {
		left := inner - 3 - right
		var checks []string
		for i, p := range checksParts(d, right)[1:] {
			if i > 0 {
				checks = append(checks, "")
			}
			checks = append(checks, p...)
		}
		parts = [][]string{ui.SideBySide(reviewsPart(d, left), checks, left, right)}
	}
	var card []string
	for _, p := range append(parts, descriptionLines(d, inner)) {
		if len(card) > 0 {
			card = append(card, ui.CardRule)
		}
		card = append(card, p...)
	}
	return ui.CardBox(card, width)
}

// columnMin: the narrowest a column of the Overview tab's reviews or checks
// may be, side by side; narrower, one under the other.
const columnMin = 56

// descriptionLines: a pull request's description as markdown, its images
// shown; thematic breaks are rules across the card.
func descriptionLines(d *detail, inner int) []string {
	body := cleanBody(d.Description)
	if strings.TrimSpace(body) == "" {
		return []string{theme.Dim.Render(glyphs.Note + " No description")}
	}
	hr := strings.Repeat("─", inner)
	var card []string
	for _, l := range ui.Markdown(body, inner, theme.Plain()) {
		switch {
		case ansi.Strip(l) == hr:
			card = append(ui.TrimBlank(card), ui.CardRule)
		case l == "" && (len(card) == 0 || card[len(card)-1] == ui.CardRule):
		default:
			card = append(card, l)
		}
	}
	card = ui.TrimBlank(card)
	if len(card) > 0 && card[len(card)-1] == ui.CardRule {
		card = card[:len(card)-1]
	}
	if len(card) > 0 && card[0] == ui.CardRule {
		card = card[1:]
	}
	return card
}

// checksCount: the checks failing, the merge group's too, those left out of
// the CI aside.
func checksCount(checks []pullrequest.Check) int {
	failing := 0
	for _, c := range checks {
		if !c.Ignored && c.State == "FAILURE" {
			failing++
		}
	}
	return failing
}

// checkOrder: failing, running, cancelled (another run's, a merge queue
// entry gone: none of their own), passing (shards only, the others by workflow).
var checkOrder = map[string]int{"FAILURE": 0, "PENDING": 1, "CANCELLED": 2, "SUCCESS": 3}

func reviewsPart(d *detail, inner int) []string {
	if len(d.Reviewers) == 0 && d.ApprovalsRequired+d.OwnersMissing == 0 {
		return nil
	}
	head := []string{theme.Bold.Render("Reviews")}
	if d.ApprovalsRequired+d.OwnersMissing > 0 {
		head = approvalLines(d.Approvals, d.ApprovalsRequired, d.OwnersMissing, inner)
	}
	return append(head, reviewLines(d.Reviewers, inner)...)
}

func checksParts(d *detail, inner int) [][]string {
	var queue, own []pullrequest.Check
	var skipped []pullrequest.Check
	for _, c := range d.Checks {
		switch {
		case c.State == "SKIPPED":
			skipped = append(skipped, c)
		case c.Queue:
			queue = append(queue, c)
		default:
			own = append(own, c)
		}
	}
	var parts [][]string
	part := func(lines ...string) { parts = append(parts, lines) }
	if rev := reviewsPart(d, inner); rev != nil {
		part(rev...)
	}
	title := "Checks"
	if len(queue) > 0 {
		part(checksPart(theme.Bold.Render("In the merge queue"), queue, nil, inner)...)
		title = "On the pull request"
	}
	head := theme.Bold.Render(title)
	if len(d.Checks) == 0 {
		part(head, theme.Dim.Render("No checks"))
	} else {
		part(checksPart(head, own, skipped, inner)...)
	}
	return parts
}

// shardName: a job split in numbered ones: "Ruby tests (3)".
var shardName = regexp.MustCompile(`^(.+) \(\d+\)$`)

// foldShards: a job's shards still to finish on one line, those passed once
// none is, the longest's time on it; those failed or cancelled keep theirs,
// for their log.
func foldShards(checks []pullrequest.Check) []pullrequest.Check {
	type job struct {
		name    string
		ignored bool
	}
	jobOf := func(c pullrequest.Check) (job, bool) {
		m := shardName.FindStringSubmatch(c.Name)
		if m == nil {
			return job{}, false
		}
		return job{m[1], c.Ignored}, true
	}
	shards, done, passed := map[job]int{}, map[job]int{}, map[job]int{}
	for _, c := range checks {
		if j, ok := jobOf(c); ok {
			shards[j]++
			done[j] += ui.B2i(c.State != "PENDING")
			passed[j] += ui.B2i(c.State == "SUCCESS")
		}
	}
	var out []pullrequest.Check
	at := map[job]int{}
	for _, c := range checks {
		j, ok := jobOf(c)
		state, n := "PENDING", done[j]
		if n == shards[j] {
			state, n = "SUCCESS", passed[j] // not the failed ones, on lines of their own
		}
		if ok && c.State == "SUCCESS" && state == "PENDING" {
			continue // in that line's count
		}
		if !ok || c.State != state || shards[j] == 1 {
			out = append(out, c)
			continue
		}
		i, seen := at[j]
		if !seen {
			at[j] = len(out)
			c.Name, c.Shards, c.Done = j.name, shards[j], n
			out = append(out, c)
			continue
		}
		out[i].Running = out[i].Running || c.Running
		out[i].Took = max(out[i].Took, c.Took)
	}
	return out
}

// checksMost: a section's checks take no more lines, logs aside, unless those
// failing, running, cancelled or sharded do by themselves.
const checksMost = 15

// workflowLines: the checks passed and skipped with no line of their own: one
// per workflow with several, most passed first, the others together on the
// last, for the lines to add up to the title's counts; none when no workflow
// has several. Past most lines, the smallest workflows go with the others.
func workflowLines(checks []pullrequest.Check, most, width int) []string {
	type tally struct {
		name            string
		passed, skipped int
	}
	by := map[string]*tally{}
	for _, c := range checks {
		t := by[c.Workflow]
		if t == nil {
			t = &tally{name: c.Workflow}
			by[c.Workflow] = t
		}
		t.passed += ui.B2i(c.State == "SUCCESS")
		t.skipped += ui.B2i(c.State == "SKIPPED")
	}
	var lines []*tally
	others := &tally{name: "Others"}
	fold := func(t *tally) {
		others.passed += t.passed
		others.skipped += t.skipped
	}
	for name, t := range by {
		if name != "" && t.passed+t.skipped > 1 {
			lines = append(lines, t)
		} else {
			fold(t)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	byPassed := func(a, b *tally) int {
		return cmp.Or(b.passed-a.passed, b.skipped-a.skipped, strings.Compare(a.name, b.name))
	}
	if len(lines)+ui.B2i(others.passed+others.skipped > 0) > most {
		slices.SortFunc(lines, func(a, b *tally) int {
			return cmp.Or(b.passed+b.skipped-a.passed-a.skipped, byPassed(a, b))
		})
		kept := max(most-1, 0)
		for _, t := range lines[kept:] {
			fold(t)
		}
		lines = lines[:kept]
	}
	slices.SortFunc(lines, byPassed)
	if others.passed+others.skipped > 0 {
		lines = append(lines, others)
	}
	// In columns, one no line has left out
	cell := func(n, most int, word string) string {
		text := func(n int) string { return fmt.Sprintf("  %d %s", n, word) }
		switch {
		case most == 0:
			return ""
		case n == 0:
			return strings.Repeat(" ", ui.Width(text(most)))
		}
		return strings.Repeat(" ", ui.Width(text(most))-ui.Width(text(n))) + text(n)
	}
	var mostPassed, mostSkipped int
	for _, t := range lines {
		mostPassed, mostSkipped = max(mostPassed, t.passed), max(mostSkipped, t.skipped)
	}
	var out []string
	for _, t := range lines {
		f, style := face{glyph: glyphs.Skipped, style: theme.Dim}, theme.Dim
		if t.passed > 0 {
			f, style = faces["SUCCESS"], theme.Plain()
		}
		right := cell(t.passed, mostPassed, "passed") + cell(t.skipped, mostSkipped, "skipped")
		room := max(width-ui.Width(right)-3, 1)
		out = append(out, f.style.Render(f.glyph+" ")+" "+ui.Pad(style.Render(ui.Cut(t.name, room)), room)+theme.Dim.Render(right))
	}
	return out
}

func checksPart(head string, checks, skipped []pullrequest.Check, inner int) []string {
	passed := count(checks, func(c pullrequest.Check) bool { return c.State == "SUCCESS" })
	var shown []pullrequest.Check
	tallied := slices.Clone(skipped)
	for _, c := range foldShards(checks) {
		if c.State == "SUCCESS" && c.Shards == 0 {
			tallied = append(tallied, c)
		} else {
			shown = append(shown, c)
		}
	}
	var counts []string
	if passed > 0 {
		counts = append(counts, fmt.Sprintf("%d passed", passed))
	}
	if len(skipped) > 0 {
		counts = append(counts, fmt.Sprintf("%d skipped", len(skipped)))
	}
	if len(counts) > 0 {
		head += " " + theme.Dim.Render(strings.Join(counts, ", "))
	}
	return slices.Concat([]string{head, checksBar(checks, len(skipped), inner)}, checkLines(shown, inner), workflowLines(tallied, checksMost-len(shown), inner))
}

// checksBar: checks, skipped ones too, as GitHub's merge box shows them: a
// stretch per state in order, a cell at least.
func checksBar(checks []pullrequest.Check, skipped, width int) string {
	states := []struct {
		state string
		style lipgloss.Style
	}{{"SUCCESS", theme.Green}, {"SKIPPED", theme.Dim}, {"CANCELLED", theme.Dim}, {"PENDING", theme.Blue}, {"FAILURE", theme.Red}}
	counts := make([]int, len(states))
	for _, c := range checks {
		for i, s := range states {
			if c.State == s.state {
				counts[i]++
			}
		}
	}
	counts[1] += skipped
	var segs []ui.BarSeg
	for i, n := range counts {
		if n > 0 {
			segs = append(segs, ui.BarSeg{N: n, Style: states[i].style})
		}
	}
	return ui.StretchBar(segs, width)
}

// approvalLines: the approvals given of those required, a segment each; code
// owners still missing, a segment each, never given.
func approvalLines(given, required, owners, width int) []string {
	given = min(given, required) // more than required: all given, owners aside
	left := required - given + owners
	note := theme.Green.Render("all given")
	if left > 0 {
		note = theme.Dim.Render(fmt.Sprintf("%d still required", left))
	}
	segs := make([]ui.BarSeg, required+owners)
	for i := range segs {
		segs[i] = ui.BarSeg{N: 1, Style: theme.Dim}
		if i < given {
			segs[i].Style = theme.Green
		}
	}
	return []string{theme.Bold.Render("Approvals") + " " + note, ui.StretchBar(segs, width)}
}

var reviewFaces = map[string]face{
	"REQUESTED":         {glyphs.ReviewRequired, theme.Yellow, "requested"},
	"APPROVED":          faces["APPROVED"],
	"CHANGES_REQUESTED": faces["CHANGES_REQUESTED"],
	"COMMENTED":         {glyphs.Comment, theme.Dim, "commented"},
	"DISMISSED":         {glyphs.Comment, theme.Dim, "dismissed"},
}

// reviewLines: a team's members linked under it
func reviewLines(rs []pullrequest.Reviewer, width int) []string {
	var out []string
	var line func(r pullrequest.Reviewer, lead string)
	line = func(r pullrequest.Reviewer, lead string) {
		f, ok := reviewFaces[r.State]
		if !ok {
			f = face{glyphs.ReviewRequired, theme.Dim, strings.ToLower(r.State)}
		}
		if r.CodeOwner {
			f.glyph = glyphs.CodeOwner
		}
		notes := []string{f.style.Render(f.word)}
		if r.CodeOwner {
			notes = append(notes, theme.Plain().Render("code owner"))
		}
		if r.Stale {
			notes = append(notes, theme.Dim.Render("older commit"))
		}
		if r.Again {
			notes = append(notes, theme.Yellow.Render("asked again"))
		}
		right := strings.Join(notes, theme.Dim.Render(" · "))
		name := r.Name
		if r.Bot {
			name += " (bot)"
		}
		style := theme.Plain()
		if r.Team {
			style = theme.Bold
		}
		if r.State != "REQUESTED" && r.State != "CHANGES_REQUESTED" && r.Stale || r.Bot {
			style = theme.Dim
		}
		room := width - ui.Width(right) - ui.Width(lead) - 4
		out = append(out, lead+f.style.Render(f.glyph+" ")+" "+
			ui.Pad(style.Render(ui.Cut(name, max(room, 1))), room+1)+right)
		for i, m := range r.Members {
			line(m, theme.Dim.Render(map[bool]string{true: glyphs.LinkLast, false: glyphs.LinkTee}[i == len(r.Members)-1]+" "))
		}
	}
	for _, r := range rs {
		line(r, "")
	}
	return out
}

func checkLines(checks []pullrequest.Check, width int) []string {
	shown := slices.Clone(checks)
	sort.SliceStable(shown, func(i, j int) bool {
		if a, b := checkOrder[shown[i].State], checkOrder[shown[j].State]; a != b {
			return a < b
		}
		return !shown[i].Ignored && shown[j].Ignored
	})
	var out []string
	for _, c := range shown {
		f := faces[c.State]
		took := ""
		switch {
		case c.Running:
			took = "running " + board.Span(c.Took, true, false)
		case c.Took > 0:
			took = board.Span(c.Took, true, false)
		}
		name := c.Name
		style := theme.Plain()
		if c.Ignored {
			name += " (not counted)"
			style = theme.Dim
		}
		took = theme.Dim.Render(took)
		if c.Shards > 0 {
			took = strings.TrimRight(style.Render(fmt.Sprintf("%d/%d", c.Done, c.Shards))+"  "+took, " ")
		}
		out = append(out, f.style.Render(f.glyph+" ")+" "+
			ui.Pad(style.Render(ui.Cut(name, max(width-ui.Width(took)-4, 1))), width-ui.Width(took)-3)+took)
		// Its log's excerpt, wrapped, behind a bar.
		for _, l := range c.Log {
			text := strings.TrimLeft(l.Text, " ")
			indent, style := l.Text[:len(l.Text)-len(text)], theme.Dim
			if l.Strong {
				style = theme.Plain()
			}
			for _, part := range ui.Wrap(text, width-5-len(indent), theme.Plain()) {
				out = append(out, theme.Dim.Render("   │ ")+style.Render(indent+strings.TrimRight(part, " ")))
			}
		}
	}
	return out
}
