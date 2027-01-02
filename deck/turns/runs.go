package turns

import (
	"deck/theme"
	"deck/transcript"
	"deck/ui"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// RunID: of the run starting at that entry of the whole transcript
func RunID(at int) string { return "run" + strconv.Itoa(at) }

// Runs: those folded to a line: tools in a row, a command's output; where each
// ends, by where it starts
func Runs(entries []transcript.Entry) map[int]int {
	tool := func(e transcript.Entry) bool { return e.Kind == transcript.Tool || e.Kind == transcript.Result }
	runs := map[int]int{}
	for i := 0; i < len(entries); {
		end := i + 1
		switch {
		case tool(entries[i]):
			for end < len(entries) && tool(entries[end]) {
				end++
			}
			runs[i] = end
		case entries[i].Kind == transcript.Output:
			runs[i] = end
		}
		i = end
	}
	return runs
}

// runLine: lead, rest: what's before it, its first line's or its others';
// name: how much of text is a tool's name, bold.
type runLine struct {
	lead, rest string
	text       string
	style      lipgloss.Style
	name       int
}

func runLines(entries []transcript.Entry) []runLine {
	var out []runLine
	for at, e := range entries {
		switch e.Kind {
		case transcript.Tool:
			rest := toolRest(toolTied(entries, at))
			c, what := callOf(e)
			for i, l := range untabbed(what) {
				if i == 0 {
					out = append(out, runLine{toolLead(toolTied(entries, at)), rest, e.Name + " " + l, theme.Dim, len(e.Name)})
				} else {
					out = append(out, runLine{rest, rest, l, theme.Dim, 0})
				}
			}
			for _, l := range c.lines() {
				style := theme.Red
				if strings.HasPrefix(l, "+") {
					style = theme.Green
				}
				out = append(out, runLine{rest, rest + "  ", l, style, 0})
			}
		case transcript.Result:
			style := theme.Dim
			if e.Error {
				style = theme.Red
			}
			lead, rest := resultLead(entries, at)
			for _, l := range foldLines(e.Text, 0, true) {
				out = append(out, runLine{lead, rest, l, style, 0})
				lead = rest
			}
			gap := resultGap(entries, at)
			out = append(out, runLine{lead: gap, rest: gap})
		case transcript.Output:
			for _, l := range foldLines(e.Text, 0, true) {
				out = append(out, runLine{"  ", "  ", l, theme.Dim, 0})
			}
			out = append(out, runLine{})
		}
	}
	return out
}

// WholeRun: a run unfolded, nothing of it cut
func WholeRun(entries []transcript.Entry, width int) []string {
	var out []string
	for _, l := range runLines(entries) {
		if l.text == "" && l.lead == "" {
			out = append(out, "")
			continue
		}
		style := l.style
		if l.name > 0 {
			style = theme.Plain()
		}
		for i, part := range ui.Wrap(l.text, max(width-max(ui.Width(l.lead), ui.Width(l.rest)), 1), style) {
			lead := l.rest
			if i == 0 {
				lead = l.lead
				if l.name > 0 {
					if name, rest, ok := strings.Cut(part, " "); ok && len(name) == l.name {
						part = theme.Bold.Render(name) + theme.Dim.Render(" "+rest)
					}
				}
			} else if l.name > 0 {
				part = theme.Dim.Render(part)
			}
			out = append(out, lead+part)
		}
	}
	return out
}

// RunText: a run's text, whole, to search in
func RunText(entries []transcript.Entry) string {
	var lines []string
	for _, l := range runLines(entries) {
		lines = append(lines, strings.TrimSpace(l.text))
	}
	return strings.Join(lines, "\n")
}
