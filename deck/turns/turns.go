// Package turns: an agent's transcript drawn, a card a turn, as Claude Code
// shows it, roughly: the prompt, what it said, its tools folded to a line or
// whole.
package turns

import (
	"cmp"
	"deck/glyphs"
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// View: Open: tools unfolded; Whole: the run unfolded, by RunID; Marked:
// lines carry fold marks; First: how many entries came before these.
type View struct {
	Open   bool
	Whole  string
	Marked bool
	First  int
	Asked  time.Time // the last prompt, gone from the entries maybe
	Midway bool      // the last turn waits for me, not over
}

// Draw: a card a turn, the last one apart: last, its lines; lastCard, its card
func Draw(entries []transcript.Entry, width int, view View) (cards, last, lastCard []string) {
	turns, took := turnsIn(entries, max(width-4, 1), view), turnsTook(entries, view.Asked)
	took = took[len(took)-len(turns):] // what came before the first prompt may have no card
	if view.Midway && len(took) > 0 {
		took[len(took)-1] = ""
	}
	for i, turn := range turns {
		if i == len(turns)-1 {
			last = slices.Clone(turn) // ui.CardBox pads them in place
		}
		card := ui.CardBox(turn, width)
		if label := ui.Fitting(took[i], width-5); label != "" && ui.Width(label) <= width-5 {
			card[len(card)-1] = ui.CardFoot(theme.Dim.Render(label), width)
		}
		if i == len(turns)-1 {
			return cards, last, card
		}
		cards = append(cards, card...)
	}
	return cards, nil, nil
}

// turnsTook: how long each turn took, and its tokens, to the last thing that
// came of it. "": nothing did, or not known. asked: when the last one's prompt
// was taken, gone from entries maybe. Its wait for what it ran in the
// background, its answer given, left out
func turnsTook(entries []transcript.Entry, asked time.Time) []string {
	var out []string
	var from, to time.Time
	var idle time.Duration
	tokens := 0
	end := func() {
		label := ""
		if !from.IsZero() && to.After(from) {
			label = Took(to.Sub(from)-idle, tokens)
		}
		out = append(out, label)
	}
	for i, e := range entries {
		switch e.Kind {
		case transcript.Prompt:
			if i > 0 {
				end()
			}
			from, to, tokens, idle = e.At, time.Time{}, 0, 0
		case transcript.Text, transcript.Tool, transcript.Result, transcript.Interrupted:
			if !to.IsZero() && e.Woken.After(to) {
				idle += e.Woken.Sub(to)
			}
			to, tokens = e.At, e.Tokens
		}
	}
	if len(entries) > 0 {
		if from.IsZero() {
			from = asked
		}
		end()
	}
	return out
}

// turnsIn: each turn's lines. What came before a prompt gets a card of its
// own.
func turnsIn(entries []transcript.Entry, width int, view View) [][]string {
	d := &drawing{entries: entries, width: width, view: view, runEnds: map[int]int{}}
	if view.Marked || view.Whole != "" {
		d.runs = Runs(entries)
	}
	for i := 0; i < len(entries); i++ {
		if i == 0 || entries[i].Kind == transcript.Prompt {
			d.starts = append(d.starts, len(d.out))
		}
		d.endRun(i)
		start := len(d.out)
		if end := d.run(i); end > i { // told as one
			d.calls = append(d.calls, span{start, len(d.out)})
			i = end - 1
			continue
		}
		d.entry(i)
		d.sort(entries[i].Kind, span{start, len(d.out)})
	}
	d.tone()
	d.mark()
	return d.turns()
}

// span: lines [from, to)
type span struct{ from, to int }

// drawing: the entries' lines, out, as they're drawn: where each turn starts;
// the last prompt's answers (kept), the tools since (calls), every turn's
// answers (said), the rest faint
type drawing struct {
	entries           []transcript.Entry
	width             int
	view              View
	out               []string
	starts            []int
	kept, calls, said []span
	// the runs: where each ends, by its first entry (nil: not asked for);
	// those begun, with the line they start at, and the line they end at
	runs    map[int]int
	begun   [][2]int
	runEnds map[int]int
}

func (d *drawing) hang(first, rest string, lines []string) {
	for i, l := range lines {
		lead := rest
		if i == 0 {
			lead = first
		}
		d.out = append(d.out, lead+l)
	}
}

// endRun: the last run begun over by entry i: its lines end here
func (d *drawing) endRun(i int) {
	if n := len(d.begun); n > 0 && i >= d.runs[d.begun[n-1][0]] {
		if _, ended := d.runEnds[d.begun[n-1][0]]; !ended {
			d.runEnds[d.begun[n-1][0]] = len(d.out)
		}
	}
}

// run: the entries from i on told together: a run unfolded, or tools in a row
// on one line, as Claude Code folds them; returns the one after (i: none)
func (d *drawing) run(i int) int {
	if end, ok := d.runs[i]; ok {
		d.begun = append(d.begun, [2]int{i, len(d.out)})
		if RunID(d.view.First+i) == d.view.Whole {
			d.out = append(d.out, WholeRun(d.entries[i:end], d.width)...)
			return end
		}
	}
	if d.entries[i].Kind != transcript.Tool || d.view.Open {
		return i
	}
	end := i
	for end < len(d.entries) && (d.entries[end].Kind == transcript.Tool || d.entries[end].Kind == transcript.Result) {
		end++
	}
	line, failed := toolsSummary(d.entries[i:end])
	if line == "" {
		return i
	}
	if failed > 0 {
		failed := theme.Red.Render(fmt.Sprintf(", %d failed", failed)) + hintTools()
		line = ui.Cut(line, max(d.width-2-ui.Width(failed), 1)) + failed
	}
	d.out = append(d.out, theme.Green.Render(glyphs.Bullet+" ")+ui.Cut(line, max(d.width-2, 1)), "")
	return end
}

func (d *drawing) entry(i int) {
	e, width := d.entries[i], d.width
	switch e.Kind {
	case transcript.Prompt:
		said := ui.WrapCopied(e.Text, width-2, theme.Bold)
		if transcript.Cancelled(d.entries, i) {
			said = cancelledAfter(said, width-2, theme.Bold)
		}
		d.hang(theme.Bold.Render(glyphs.Prompt+" "), "  ", said)
		d.out = append(d.out, ui.CardRule)
	case transcript.Text:
		d.hang(theme.Plain().Render(glyphs.Bullet+" "), "  ", ui.MarkdownCopied(e.Text, width-2, theme.Plain()))
		d.out = append(d.out, "")
	case transcript.Output:
		for _, l := range foldLines(e.Text, outputLines, d.view.Open) {
			d.out = append(d.out, ui.WrapCopied("  "+l, width, theme.Dim)...)
		}
		d.out = append(d.out, "")
	case transcript.Tool:
		tied := toolTied(d.entries, i)
		if d.view.Open {
			d.out = append(d.out, openTool(e, tied, width)...)
			break
		}
		head := toolLead(tied) + theme.Bold.Render(e.Name)
		if e.Text != "" {
			head += " " + ui.CutCopied(e.Text, max(width-ui.Width(head)-1, 1), theme.Dim)
		}
		d.out = append(d.out, head)
	case transcript.Result:
		d.result(i)
	case transcript.Compacted:
		d.out = append(d.out, theme.Dim.Render("— the context got compacted here —"), "")
	}
}

// result: its first line; tools unfolded, its first ones, a failure whole
func (d *drawing) result(i int) {
	e, room := d.entries[i], max(d.width-3, 1)
	style := theme.Dim
	if e.Error {
		style = theme.Red
	}
	lead, rest := resultLead(d.entries, i)
	if d.view.Open {
		var lines []string
		for _, l := range foldLines(e.Text, resultLines, e.Error) {
			if e.Error {
				lines = append(lines, ui.WrapCopied(l, room, style)...)
			} else {
				lines = append(lines, ui.CutCopied(l, room, style))
			}
		}
		d.hang(lead, rest, lines)
	} else {
		first, _, _ := strings.Cut(strings.ReplaceAll(e.Text, "\t", "  "), "\n")
		d.out = append(d.out, lead+ui.CutCopied(cmp.Or(first, "(nothing)"), room, style))
		if e.Lines > 1 {
			d.out = append(d.out, rest+theme.Dim.Render(fmt.Sprintf("… +%d lines", e.Lines-1))+hintTools())
		}
	}
	d.out = append(d.out, resultGap(d.entries, i))
}

func (d *drawing) sort(kind transcript.Kind, at span) {
	switch kind {
	case transcript.Prompt:
		d.said, d.kept, d.calls = append(d.said, at), []span{at}, nil
	case transcript.Text:
		d.said, d.kept = append(d.said, at), append(d.kept, at)
	case transcript.Output:
		d.kept = append(d.kept, at)
	case transcript.Tool:
		d.calls = append(d.calls, at)
	}
}

// tone: the last turn stands out from the past ones, what's said from the
// rest
func (d *drawing) tone() {
	as := make([]func(string) string, len(d.out))
	for i := range as {
		as[i] = faint
	}
	set := func(spans []span, to func(string) string) {
		for _, s := range spans {
			for i := s.from; i < s.to; i++ {
				as[i] = to
			}
		}
	}
	set(d.said, func(s string) string { return toned(s, theme.Past) })
	set(d.calls, softened)
	set(d.kept, func(s string) string { return s })
	for i, l := range d.out {
		if l != "" && l != ui.CardRule {
			d.out[i] = as[i](l)
		}
	}
}

// mark: the runs' lines, for the search
func (d *drawing) mark() {
	if !d.view.Marked {
		return
	}
	for _, r := range d.begun {
		end, ok := d.runEnds[r[0]]
		if !ok {
			end = len(d.out)
		}
		for i := r[1]; i < end; i++ {
			if d.out[i] != "" {
				d.out[i] = ui.MarkFold(RunID(d.view.First+r[0]), d.out[i])
			}
		}
	}
}

// turns: a prompt not answered yet has no rule under it
func (d *drawing) turns() [][]string {
	var turns [][]string
	for k, from := range d.starts {
		to := len(d.out)
		if k+1 < len(d.starts) {
			to = d.starts[k+1]
		}
		turn := ui.TrimBlank(d.out[from:to:to])
		if len(turn) > 0 && turn[len(turn)-1] == ui.CardRule {
			turn = turn[:len(turn)-1]
		}
		for j := 0; j+1 < len(turn); j++ {
			if turn[j] == ui.CardRule && turn[j+1] == "" {
				turn = append(turn[:j+1:j+1], ui.TrimBlank(turn[j+1:])...)
				break
			}
		}
		if len(turn) > 0 {
			turns = append(turns, turn)
		}
	}
	return turns
}

// Took: a turn's foot: how long it took, its tokens (0: not known)
func Took(d time.Duration, tokens int) string {
	label := spelled(d)
	if tokens > 0 {
		count := ui.TokenCount(int64(tokens))
		if tokens >= 1000 && tokens < 999_500 { // a decimal: seen to grow
			count = fmt.Sprintf("%.1fk", float64(tokens)/1000)
		}
		label += " · " + count + " tokens"
	}
	return label
}

// spelled: as Claude Code tells its turns: "42s", "1m 5s", "1h 2m 5s".
func spelled(d time.Duration) string {
	return strings.NewReplacer("h", "h ", "m", "m ").Replace(d.Truncate(time.Second).String())
}

// cancelled: told after a prompt whose turn was stopped, on its card.
const cancelled = " · " + cancelledAlone

// cancelledAlone: no room after the prompt: on a line of its own.
const cancelledAlone = "cancelled"

// cancelledAfter: cancelled, dimmed after the last word, or under it when no
// room.
func cancelledAfter(lines []string, width int, style lipgloss.Style) []string {
	n := len(lines) - 1
	last := strings.TrimRight(ansi.Strip(lines[n]), " ")
	if ui.Width(last)+ui.Width(cancelled) > width {
		return append(lines[:n+1:n+1], ui.MarkCopy(ui.CopyEnd, "")+theme.Dim.Render(ui.Cut(cancelledAlone, width)))
	}
	mark := ""
	if end := strings.Index(lines[n], ui.CopyMarkEnd); strings.HasPrefix(lines[n], ui.CopyMark) {
		mark = lines[n][:end+len(ui.CopyMarkEnd)]
	}
	return append(lines[:n:n], mark+style.Render(last)+ui.MarkCopy(ui.CopyEnd, "")+theme.Dim.Render(cancelled))
}

// faint: a styled line, faint again after each reset.
func faint(s string) string {
	return "\x1b[2m" + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0;2m") + "\x1b[0m"
}

// softened: soft throughout, its colors kept; faint without a theme.
func softened(s string) string {
	if colorOn(theme.Soft) == "" {
		return faint(s)
	}
	dot := ""
	for _, lead := range []string{glyphs.Bullet + " ", glyphs.BulletTie + " ", glyphs.LinkLast + " ", glyphs.LinkTee + " ", ui.ToolBar} {
		if rest, ok := strings.CutPrefix(s, theme.Green.Render(lead)); ok {
			dot, s = theme.Green.Faint(true).Render(lead), rest
			break
		}
	}
	return dot + toned(strings.ReplaceAll(s, "\x1b[2m", ""), theme.Soft)
}

// colorOn: what sets style's color; "" for none, no theme.
func colorOn(style lipgloss.Style) string {
	if style.GetFaint() {
		return ""
	}
	on, _, _ := strings.Cut(style.Render("x"), "x")
	return on
}

// toned: style's color where the line has none of its own, dimmed parts
// still dimmed; faint without a theme.
func toned(s string, style lipgloss.Style) string {
	on := colorOn(style)
	if on == "" {
		return faint(s)
	}
	return on + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on) + "\x1b[0m"
}
