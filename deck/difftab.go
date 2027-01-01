package main

import (
	"deck/board"
	"deck/diff"
	"deck/glyphs"
	"deck/theme"
	"deck/ui"
	"deck/work"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const diffFresh = time.Minute

type rowDiff struct {
	diff.Diff
	code  work.Code // where it's from, but for its diffs
	fresh *rowDiff  // what's new in it since I marked it seen; nil: nothing
	// what it was asked with: its pull request's commit
	askedHead string
	head      string // a pull request's: the commit its diff is of, read before the diff; "": not known
	fetched
}

type diffMsg struct {
	key  string
	d    *rowDiff
	err  string
	took time.Duration // a checkout's
}

func parseDiff(text string) *rowDiff { return &rowDiff{Diff: *diff.Parse(text)} }

// diffKey: what r's diff is kept by, "": none to show.
func diffKey(r *board.Row) string {
	switch {
	case r == nil:
		return ""
	case r.Issue == nil && r.Ticket == nil && detailKey(r) != "":
		return "diff:" + detailKey(r)
	case r.Dir != "" && dirExists(r.Dir):
		return "work:" + r.Dir
	}
	return ""
}

func workDiff(r *board.Row) bool { return strings.HasPrefix(diffKey(r), "work:") }

// diffPR: the pull request whose diff r shows; nil: none, local work's
func diffPR(r *board.Row) *board.Row {
	if pr := detailRow(r); pr != nil && prRow(pr) && !workDiff(r) {
		return pr
	}
	return nil
}

// fetchDiff: the shown row's diff from GitHub, whatever its tab
func (m *model) fetchDiff() tea.Cmd {
	r := m.selected()
	key := diffKey(r)
	if key == "" {
		return nil
	}
	var f *fetched
	if d := m.diffs[key]; d != nil {
		f = &d.fetched
	}
	pr := diffPR(r)
	if pr == nil || !m.toFetch(key, f, diffFresh) {
		return nil
	}
	m.fetching[key] = true
	sh, args := m.sh, []string{pr.Repo, strconv.Itoa(pr.Number)}
	return tea.Batch(m.seedNoise(pr.Repo), m.fetchViewed(r), func() tea.Msg {
		head, _ := sh("github_pr_head_oid", args...) // its commit first: the diff is of it
		out, err := sh("github_pr_diff", args...)
		if err != nil {
			return diffMsg{key: key, err: "Could not fetch it from GitHub: " + whyOf(out, err)}
		}
		d := parseDiff(out)
		d.head = strings.TrimSpace(head)
		return diffMsg{key: key, d: d}
	})
}

func (m *model) gotDiff(msg diffMsg) {
	delete(m.fetching, msg.key)
	if msg.took > 0 {
		if m.codeNext == nil {
			m.codeNext = map[string]time.Time{}
		}
		m.codeNext[msg.key] = time.Now().Add(codeShare * msg.took)
	}
	if m.diffs == nil {
		m.diffs = map[string]*rowDiff{}
	}
	if msg.err == "" {
		m.landedMarking(msg.key, msg.d)
	}
	asked := ""
	if msg.d != nil {
		asked = msg.d.askedHead
	}
	landed(m.diffs, msg.key, msg.d, msg.err, m.now)
	m.diffs[msg.key].askedHead = asked // failed: that one's not asked again at once
	if msg.err == "" {
		m.followNotes(msg.key, msg.d)
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (m *model) codeView(r *board.Row) diff.View {
	key := detailKey(r)
	view := diff.View{Noise: m.prNoise(r), Specs: m.prSpecs(r), HideNoise: m.noiseHidden.on(key), Focus: m.full()}
	if view.Noise != nil || view.Specs != nil || diffPR(r) != nil {
		view.Viewed = m.viewedState(key)
	}
	return m.searchView(view)
}

func onFile(t thread) bool { return t.Line <= 0 && !t.Outdated }

// threadBar: who it's with, as a note and GitHub's comments may be on one
// diff: magenta, the agent; cyan, GitHub. Dimmed once sent, or resolved
func threadBar(t thread) lipgloss.Style {
	switch {
	case t.Resolved && !t.Draft || t.noteSent:
		return theme.Dim
	case t.note > 0 || t.toAgent:
		return theme.Magenta
	}
	return theme.Cyan
}

func threadRank(t thread) int {
	switch {
	case t.Draft, t.note > 0 && !t.noteSent:
		return 2
	case t.noteSent, t.Resolved:
		return 1
	}
	return 3
}

func threadWithCodeStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	where := threadWhere(t)
	if t.Outdated {
		where += " · outdated"
	}
	out := []string{theme.Dim.Render(ui.CutLeft(where, width))}
	code := hunkLines(t)
	marks := make([]lipgloss.Style, len(code))
	for i := range marks {
		marks[i] = threadBar(t)
	}
	out = append(out, ui.DiffLines(code, t.Path, width, theme.Plain(), true, marks)...)
	inline, stops := threadInlineStops(t, width, now, seen)
	return append(out, inline...), shifted(stops, len(out))
}

func threadWhere(t thread) string {
	switch {
	case t.Start > 0 && t.Start < t.Line:
		return fmt.Sprintf("%s:%d-%d", t.Path, t.Start, t.Line)
	case t.Line > 0:
		return fmt.Sprintf("%s:%d", t.Path, t.Line)
	}
	return t.Path
}

func allDimmed(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ui.Dimmed(l)
	}
	return out
}

// sending: my draft written here, not yet taken by GitHub (no id yet), or
// edited here. Shown at once.
func sending(t thread) bool {
	return t.Draft && t.Mine && t.Comment == "" && t.ID == "" || t.Sending
}

func threadInlineStops(t thread, width int, now, seen time.Time) ([]string, []stop) {
	bar, state := threadBar(t), theme.Accent.Render(glyphs.GitHub+" open")
	switch {
	case t.Draft:
		state = theme.Accent.Render(glyphs.GitHub + " draft")
	case t.Resolved: // resolved ones fold, unless unfolded
		state = theme.Dim.Render(glyphs.GitHub + " resolved")
	}
	card := max(width-2, 6)
	inner := card - 4
	lead := bar.Render("▎") + " "
	across, side := "─", "│"
	if sending(t) {
		across, side = "┄", "┆"
	}
	row := func(l string) string {
		return lead + theme.Dim.Render(side) + " " + ui.Pad(ui.Cut(l, inner), inner) + " " + theme.Dim.Render(side)
	}
	top, bottom := lead+theme.Dim.Render("╭"+strings.Repeat(across, card-2)+"╮"), lead+theme.Dim.Render("╰"+strings.Repeat(across, card-2)+"╯")
	if t.Resolved && !t.unfolded {
		said := ""
		if n := t.Replies + 1; n > 1 {
			said = fmt.Sprintf(" · %d comments", n)
		}
		return []string{top, row(theme.Dim.Render(glyphs.GitHub + " resolved · " + t.Author + said + begins(t.Body))), bottom}, []stop{threadStop(t, 0, 1, 2, 3, 1)}
	}
	rule := lead + theme.Dim.Render("├"+strings.Repeat(across, card-2)+"┤")
	out := []string{top}
	talk, more := threadTalk(t, hunkLines(t), inner, now, seen)
	var stops []stop
	for i, s := range talk {
		from := len(out)
		lines := s.lines
		if i == 0 && t.note > 0 {
			head := theme.Accent.Render(gAgents + " not sent")
			if t.noteSent {
				lines, head = allDimmed(lines), theme.Dim.Render(gAgents+" sent")
			}
			out = append(out, row(head), rule)
		} else if i == 0 && sending(t) { // mine, just now: its state alone, all dimmed while GitHub answers
			out = append(out, row(theme.Dim.Render(glyphs.Sending+" sending…")), rule)
			lines = allDimmed(lines)
		} else if i == 0 {
			out = append(out, row(ackedHead(headReactions(state+theme.Dim.Render(" · ")+authorName(t.Author, false)+theme.Dim.Render(since(t.At, now)), t.Reactions)+newSince(t.At, seen, t.Mine), t.Acked && !t.Draft, inner)), rule)
		} else {
			out = append(out, rule, row(s.head), rule)
			from++
		}
		for _, l := range lines {
			out = append(out, row(l))
		}
		stops = append(stops, threadStop(t, i, from, len(out), 3, 1))
	}
	if more != "" {
		out = append(out, rule, row(more))
	}
	out = append(out, bottom)
	return out, stops
}

// threadNote: t as the diff places it; a note whose code's gone: on the whole
// file, shown as it was
func threadNote(t thread) diff.Note {
	return diff.Note{Path: t.Path, Side: t.Side, Start: t.Start, Line: t.Line, Outdated: t.Outdated, BarOnly: t.markOnly,
		OnFile: onFile(t) || t.note > 0 && t.Outdated, Bar: threadBar(t), Rank: threadRank(t)}
}

func diffNotes(threads []thread) []diff.Note {
	notes := make([]diff.Note, len(threads))
	for i, t := range threads {
		notes[i] = threadNote(t)
	}
	return notes
}

// diffTabHunks: d drawn, its threads in it. Those whose lines it doesn't show
// (outdated) are the Activity tab's alone.
func diffTabHunks(d *rowDiff, threads []thread, width int, now, seen time.Time, view diff.View) ([]string, []stop, diff.Marks) {
	var drawn [][]stop // each note's, as it's drawn
	notes := diffNotes(threads)
	for i, t := range threads {
		draw := threadInlineStops
		if t.Outdated { // only a note's is drawn
			draw = threadWithCodeStops
		}
		notes[i].Draw = func(width int) []string {
			lines, stops := draw(t, width, now, seen)
			drawn = append(drawn, stops)
			return lines
		}
	}
	out, placed, marks := d.Draw(notes, width, view)
	var stops []stop
	group := 0
	for i, p := range placed {
		for k := range drawn[i] {
			drawn[i][k].left += p.Left
			drawn[i][k].right += p.Right
		}
		stops = append(stops, grouped(shifted(drawn[i], p.At), &group)...)
	}
	if len(d.Files) == 0 {
		return out, stops, marks
	}
	if d.Left > 0 || d.Capped() {
		note := "The rest left out: too long to show here"
		if d.Left > 0 {
			note = fmt.Sprintf("%d more files left out", d.Left)
		}
		out = append(out, "", theme.Dim.Render(note+" (t: nvim there, o: on GitHub)"))
	}
	return out, stops, marks
}
